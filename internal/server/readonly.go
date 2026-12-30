package server

// The query tool only reads. Two things see to that. The text of a statement
// is checked first, read by the quoting rules of the database it goes to. Then
// the database is asked to hold the statement to reading as well, where it has
// a way to. Neither replaces a database account with no more rights than
// needed.
//
// How MySQL reads a text depends on settings of the server and on the
// character set, so what must not happen there does not rest on the reading:
// writing files is refused wherever the word stands, and a semicolon inside a
// statement is only accepted when the server says it is one statement.
//
// TiDB, Doris, StarRocks and OceanBase offer nothing to hold a statement to
// reading, and comment in ways of their own. There the whole text is judged.

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/AgentSQLX/sqlx-mcp-server/internal/dsn"
)

// dialect is how a database tells code from strings, names and comments.
type dialect struct {
	backslash    bool // a backslash escapes inside quotes
	ansi         bool // "name", so a backslash does not escape there
	doubleByte   bool // a byte above 0x80 takes the next one along
	backtick     bool // `name`
	nameEscapes  bool // and a backslash escapes inside it
	crEnds       bool // a carriage return ends a line comment
	brackets     bool // [name]
	bracketPairs bool // and ]] is a ] inside it
	dollar       bool // $tag$string$tag$
	eString      bool // E'string' with backslash escapes
	nested       bool // block comments nest
	hash         bool // # starts a line comment
	dashSpace    bool // -- starts a comment only before a blank
	execComment  bool // /*! ... */ is run
}

func isMySQLFamily(d dsn.Driver) bool {
	switch d {
	case dsn.DriverMySQL, dsn.DriverMariaDB, dsn.DriverPercona, dsn.DriverTiDB, dsn.DriverDoris, dsn.DriverOceanBase, dsn.DriverStarRocks:
		return true
	}
	return false
}

// charsetOf returns the character set a go-sql-driver connection string asks
// for, or "".
func charsetOf(connStr string) string {
	_, params, _ := strings.Cut(connStr[strings.LastIndex(connStr, ")/")+1:], "?")
	values, _ := url.ParseQuery(params)
	charset, _, _ := strings.Cut(values.Get("charset"), ",")
	if charset == "" {
		charset, _, _ = strings.Cut(values.Get("collation"), "_")
	}
	return strings.ToLower(charset)
}

// dialectsFor returns the usual dialect of a database first, then the ones a
// server setting can turn it into.
func dialectsFor(d dsn.Driver, charset string) []dialect {
	switch {
	case isMySQLFamily(d):
		usual := dialect{backslash: true, backtick: true, hash: true, dashSpace: true, execComment: true}
		switch charset {
		case "gbk", "gb18030", "big5", "sjis", "cp932":
			usual.doubleByte = true
		}
		ansi := usual // sql_mode=ANSI_QUOTES
		ansi.ansi = true
		noEscapes := usual // sql_mode=NO_BACKSLASH_ESCAPES
		noEscapes.backslash = false
		return []dialect{usual, ansi, noEscapes}
	case d == dsn.DriverPostgres || d == dsn.DriverCockroach || d == dsn.DriverGreenplum || d == dsn.DriverOpenGauss || d == dsn.DriverMogDB:
		return []dialect{{dollar: true, eString: true, nested: true, crEnds: true}}
	case d == dsn.DriverSQLite:
		return []dialect{{backtick: true, brackets: true}}
	case d == dsn.DriverMSSQL:
		return []dialect{{brackets: true, bracketPairs: true, nested: true, crEnds: true}}
	case d == dsn.DriverClickHouse:
		return []dialect{{backslash: true, backtick: true, nameEscapes: true, dollar: true, hash: true}}
	default:
		return []dialect{{}}
	}
}

func isNameByte(c byte) bool {
	return c == '_' || c == '$' || c >= 0x80 || '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
}

var dollarTag = regexp.MustCompile(`^\$(?:[A-Za-z_\x{80}-\x{10FFFF}][A-Za-z0-9_\x{80}-\x{10FFFF}]*)?\$`)

// sqlCode returns stmt with comments, strings and quoted names blanked, so
// that what is left is what the database reads as code.
func sqlCode(stmt string, d dialect) (string, error) {
	unterminated := errors.New("query has an unterminated string, name or comment")
	var code strings.Builder
	at := func(i int) byte {
		if i < len(stmt) {
			return stmt[i]
		}
		return 0
	}
	// quoted returns the position after the quote that closes the one at i.
	quoted := func(i int, end byte, backslash, pairs bool) int {
		for j := i + 1; j < len(stmt); j++ {
			switch {
			case backslash && stmt[j] == '\\', d.doubleByte && stmt[j] > 0x80:
				j++
			case stmt[j] != end:
			case pairs && at(j+1) == end:
				j++
			default:
				return j + 1
			}
		}
		return -1
	}
	for i := 0; i < len(stmt); {
		c, next := stmt[i], i
		if d.doubleByte && c > 0x80 && i+1 < len(stmt) {
			code.WriteString(stmt[i : i+2])
			i += 2
			continue
		}
		switch {
		case c == '-' && at(i+1) == '-' && (!d.dashSpace || at(i+2) <= ' ' || at(i+2) == 0x7f), c == '#' && d.hash:
			ends := "\n"
			if d.crEnds {
				ends = "\r\n"
			}
			if n := strings.IndexAny(stmt[i:], ends); n >= 0 {
				next = i + n
			} else {
				next = len(stmt)
			}
		case c == '/' && at(i+1) == '*':
			if d.execComment && (at(i+2) == '!' || at(i+2) == 'M' && at(i+3) == '!') {
				return "", errors.New("query must not contain executable comments")
			}
			depth, j := 1, i+2
			for depth > 0 && j < len(stmt) {
				switch {
				case stmt[j] == '*' && at(j+1) == '/':
					depth, j = depth-1, j+2
				case d.nested && stmt[j] == '/' && at(j+1) == '*':
					depth, j = depth+1, j+2
				default:
					j++
				}
			}
			if depth > 0 {
				return "", unterminated
			}
			next = j
		case c == '\'' || c == '"':
			eString := d.eString && c == '\'' && i > 0 && (stmt[i-1] == 'e' || stmt[i-1] == 'E') && (i == 1 || !isNameByte(stmt[i-2]))
			next = quoted(i, c, d.backslash && !(d.ansi && c == '"') || eString, true)
		case c == '`' && d.backtick:
			next = quoted(i, '`', d.nameEscapes, true)
		case c == '[' && d.brackets:
			next = quoted(i, ']', false, d.bracketPairs)
		case c == '$' && d.dollar && (i == 0 || !isNameByte(stmt[i-1])):
			if tag := dollarTag.FindString(stmt[i:]); tag != "" {
				n := strings.Index(stmt[i+len(tag):], tag)
				if n < 0 {
					return "", unterminated
				}
				next = i + len(tag) + n + len(tag)
			}
		}
		if next < 0 {
			return "", unterminated
		}
		if next == i { // ordinary code
			code.WriteByte(c)
			i++
			continue
		}
		code.WriteByte(' ')
		i = next
	}
	return code.String(), nil
}

var (
	readingWords = regexp.MustCompile(`^(SELECT|WITH|EXPLAIN|SHOW|DESCRIBE)\b`)
	writingWords = regexp.MustCompile(`\b(INSERT|UPDATE|DELETE|CREATE|ALTER|DROP|TRUNCATE|MERGE|CALL|EXEC|GRANT|REVOKE|REPLACE|VACUUM|ANALYZE|ATTACH|DETACH|INTO)\b`)
	// SQL Server runs statements that follow each other without a semicolon,
	// and one of them could end the transaction that is to be rolled back.
	mssqlWords  = regexp.MustCompile(`\b(EXECUTE|COMMIT|ROLLBACK|SAVE|SET|USE|SHUTDOWN|KILL|BACKUP|RESTORE|DBCC|BULK|RECONFIGURE|DENY|WRITETEXT|UPDATETEXT)\b`)
	sqliteWords = regexp.MustCompile(`\bPRAGMA\b`)
)

// innerSemicolon reports a semicolon anywhere but at the end, whatever it
// stands in.
func innerSemicolon(stmt string) bool {
	return strings.Contains(strings.TrimSuffix(strings.TrimSpace(stmt), ";"), ";")
}

var errOneStatement = errors.New("query must contain exactly one statement")

var (
	errLeading = errors.New("query only allows read-oriented statements: SELECT, WITH, EXPLAIN, SHOW, DESCRIBE")
	errWriting = errors.New("query contains a mutating or unsafe SQL keyword; use execute for write operations")
)

// afterLeadingComments returns stmt from its first word on, skipping only
// comments that every database ends at the same place. Any other leading text
// stays, so that no database can take a later word for the first one.
func afterLeadingComments(stmt string, dashNeedsBlank bool) string {
	dashes := "--"
	if dashNeedsBlank {
		dashes = "-- "
	}
	for {
		stmt = strings.TrimLeft(stmt, " \t\r\n")
		switch {
		case strings.HasPrefix(stmt, dashes), strings.HasPrefix(stmt, "#"):
			line, rest, _ := strings.Cut(stmt, "\n")
			if strings.Contains(strings.TrimSuffix(line, "\r"), "\r") {
				return stmt // some end the comment at this carriage return
			}
			stmt = rest
		case strings.HasPrefix(stmt, "/*"):
			body, rest, closed := strings.Cut(stmt[2:], "*/")
			if !closed || strings.Contains(body, "/*") || strings.HasPrefix(body, "!") || strings.HasPrefix(body, "M!") || strings.HasPrefix(body, "T!") {
				return stmt // nested in some, run by others
			}
			stmt = rest
		default:
			return stmt
		}
	}
}

// numbers matches a numeric literal. A keyword may follow one without a blank,
// as in 1.0DELETE, where a word boundary would not see it.
var numbers = regexp.MustCompile(`(^|[^A-Za-z0-9_])(?:0[xX][0-9A-Fa-f]*|[0-9]+(?:\.[0-9]*)?(?:[eE][+-]?[0-9]*)?)`)

func splitNumbers(code string) string { return numbers.ReplaceAllString(code, "${1} ") }

// useHint is SQL Server's OPTION (USE HINT (...)), which changes no database.
var useHint = regexp.MustCompile(`\bUSE\s+HINT\s*\(`)

// validateWholeText judges a statement without reading it: one statement that
// begins by reading and holds no word that writes, not even in a string or a
// comment.
func validateWholeText(stmt string) error {
	if innerSemicolon(stmt) {
		return errors.New("query must contain exactly one statement, and on this database no semicolon, not even in a string")
	}
	upper := strings.ToUpper(stmt)
	if strings.Contains(upper, "/*!") || strings.Contains(upper, "/*M!") || strings.Contains(upper, "/*T!") {
		return errors.New("query must not contain executable comments")
	}
	if !readingWords.MatchString(strings.ToUpper(afterLeadingComments(stmt, true))) {
		return errLeading
	}
	if writingWords.MatchString(splitNumbers(upper)) {
		return errWriting
	}
	return nil
}

func validateReadQuery(stmt string, d dsn.Driver, charset string) error {
	if isMySQLFamily(d) {
		if upper := strings.ToUpper(stmt); strings.Contains(upper, "OUTFILE") || strings.Contains(upper, "DUMPFILE") {
			return errors.New("query must not write files")
		}
	}
	switch d {
	case dsn.DriverTiDB, dsn.DriverDoris, dsn.DriverStarRocks, dsn.DriverOceanBase:
		return validateWholeText(stmt)
	case dsn.DriverClickHouse:
		// The server takes one statement, so its first word says what it does.
		if !readingWords.MatchString(strings.ToUpper(afterLeadingComments(stmt, false))) {
			return errLeading
		}
	}
	for n, rules := range dialectsFor(d, charset) {
		code, err := sqlCode(stmt, rules)
		if err != nil {
			if n > 0 {
				continue // under that setting the server refuses it as well
			}
			return err
		}
		code = strings.ToUpper(strings.TrimSpace(code))
		if code == "" {
			return errors.New("query must not be empty")
		}
		if _, rest, found := strings.Cut(code, ";"); found && strings.TrimSpace(rest) != "" {
			return errOneStatement
		}
		if !readingWords.MatchString(code) {
			return errLeading
		}
		code = splitNumbers(code)
		if d == dsn.DriverMSSQL {
			code = useHint.ReplaceAllString(code, "(")
		}
		if writingWords.MatchString(code) || d == dsn.DriverMSSQL && mssqlWords.MatchString(code) || d == dsn.DriverSQLite && sqliteWords.MatchString(code) {
			return errWriting
		}
	}
	return nil
}

// openReadRows runs a statement that passed validateReadQuery so that the
// database holds it to reading too. The caller reads the rows and then calls
// release.
//
//   - PostgreSQL and its relatives prepare it, which takes one statement only,
//     in a read-only transaction.
//   - MySQL, MariaDB and Percona run it in a read-only transaction, after
//     preparing it, which takes one statement only, if a semicolon stands
//     inside it.
//   - SQLite sets query_only on the connection for the time of the query.
//   - SQL Server has no read-only transaction; its transaction is rolled back.
//   - The others run it as it is.
func (a *AppServer) openReadRows(ctx context.Context, stmt string) (rows *sql.Rows, release func(), err error) {
	var undo []func()
	release = func() {
		for i := len(undo) - 1; i >= 0; i-- {
			undo[i]()
		}
		undo = nil
	}
	defer func() {
		if err != nil {
			release()
		}
	}()

	var query func(context.Context, string, ...any) (*sql.Rows, error)
	switch a.driver {
	case dsn.DriverSQLite:
		conn, err := a.db.Conn(ctx)
		if err != nil {
			return nil, release, err
		}
		undo = append(undo, func() { _ = conn.Close() })
		var before int
		if err := conn.QueryRowContext(ctx, `PRAGMA query_only`).Scan(&before); err != nil {
			return nil, release, err
		}
		if _, err := conn.ExecContext(ctx, `PRAGMA query_only = 1`); err != nil {
			return nil, release, err
		}
		undo = append(undo, func() {
			// Also after the caller gave up. A connection that cannot be
			// restored must not go back to the pool.
			if _, err := conn.ExecContext(context.WithoutCancel(ctx), fmt.Sprintf(`PRAGMA query_only = %d`, before)); err != nil {
				_ = conn.Raw(func(any) error { return driver.ErrBadConn })
			}
		})
		query = conn.QueryContext
	case dsn.DriverPostgres, dsn.DriverCockroach, dsn.DriverGreenplum, dsn.DriverOpenGauss, dsn.DriverMogDB:
		tx, err := a.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			return nil, release, err
		}
		undo = append(undo, func() { _ = tx.Rollback() })
		prepared, err := tx.PrepareContext(ctx, stmt)
		if err != nil {
			return nil, release, err
		}
		undo = append(undo, func() { _ = prepared.Close() })
		query = func(ctx context.Context, _ string, args ...any) (*sql.Rows, error) {
			return prepared.QueryContext(ctx, args...)
		}
	case dsn.DriverMySQL, dsn.DriverMariaDB, dsn.DriverPercona, dsn.DriverMSSQL:
		tx, err := a.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: a.driver != dsn.DriverMSSQL})
		if err != nil {
			return nil, release, err
		}
		undo = append(undo, func() { _ = tx.Rollback() })
		if a.driver != dsn.DriverMSSQL && innerSemicolon(stmt) {
			// With multiStatements in the connection string the server would
			// run several statements, and a COMMIT among them would end the
			// transaction.
			prepared, err := tx.PrepareContext(ctx, stmt)
			if err != nil {
				return nil, release, fmt.Errorf("%w: %v", errOneStatement, err)
			}
			_ = prepared.Close()
		}
		query = tx.QueryContext
	default:
		query = a.db.QueryContext
	}

	rows, err = query(ctx, stmt)
	if err != nil {
		return nil, release, err
	}
	undo = append(undo, func() { _ = rows.Close() })
	return rows, release, nil
}
