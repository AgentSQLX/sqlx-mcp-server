package server

// The query tool only reads. Two things see to that. The text of a statement
// is checked first, read by the quoting rules of the database it goes to. Then
// the database is asked to hold the statement to reading as well, where it has
// a way to. Neither replaces a database account with no more rights than
// needed.

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/longkeyy/sqlx-mcp-server/internal/dsn"
)

// dialect is how a database tells code from strings, names and comments.
type dialect struct {
	backslash    bool // a backslash escapes inside quotes
	backtick     bool // `name`
	brackets     bool // [name]
	bracketPairs bool // and ]] is a ] inside it
	dollar       bool // $tag$string$tag$
	eString      bool // E'string' with backslash escapes
	nested       bool // block comments nest
	hash         bool // # starts a line comment
	dashSpace    bool // -- starts a comment only before a blank
	execComment  bool // /*! ... */ is run
}

// dialectsFor returns the usual dialect of a database first, then the ones a
// server setting can turn it into.
func dialectsFor(d dsn.Driver) []dialect {
	switch d {
	case dsn.DriverMySQL, dsn.DriverMariaDB, dsn.DriverPercona, dsn.DriverTiDB, dsn.DriverDoris, dsn.DriverOceanBase, dsn.DriverStarRocks:
		usual := dialect{backslash: true, backtick: true, hash: true, dashSpace: true, execComment: true}
		noEscapes := usual // sql_mode=NO_BACKSLASH_ESCAPES
		noEscapes.backslash = false
		return []dialect{usual, noEscapes}
	case dsn.DriverPostgres, dsn.DriverCockroach, dsn.DriverGreenplum, dsn.DriverOpenGauss, dsn.DriverMogDB:
		return []dialect{{dollar: true, eString: true, nested: true}}
	case dsn.DriverSQLite:
		return []dialect{{backtick: true, brackets: true}}
	case dsn.DriverMSSQL:
		return []dialect{{brackets: true, bracketPairs: true, nested: true}}
	case dsn.DriverClickHouse:
		return []dialect{{backslash: true, backtick: true, dollar: true, hash: true}}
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
			case backslash && stmt[j] == '\\':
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
		switch {
		case c == '-' && at(i+1) == '-' && (!d.dashSpace || at(i+2) <= ' '), c == '#' && d.hash:
			if n := strings.IndexByte(stmt[i:], '\n'); n >= 0 {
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
			next = quoted(i, c, d.backslash || eString, true)
		case c == '`' && d.backtick:
			next = quoted(i, '`', d.backslash, true)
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
	writingWords = regexp.MustCompile(`\b(INSERT|UPDATE|DELETE|CREATE|ALTER|DROP|TRUNCATE|MERGE|CALL|EXEC|EXECUTE|GRANT|REVOKE|REPLACE|VACUUM|ANALYZE|ATTACH|DETACH|INTO|COMMIT)\b`)
	// SQL Server runs statements that follow each other without a semicolon.
	mssqlWords  = regexp.MustCompile(`\b(SHUTDOWN|KILL|BACKUP|RESTORE|DBCC|BULK|RECONFIGURE|DENY|WRITETEXT|UPDATETEXT)\b`)
	sqliteWords = regexp.MustCompile(`\bPRAGMA\b`)
)

func validateReadQuery(stmt string, d dsn.Driver) error {
	for n, rules := range dialectsFor(d) {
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
			return errors.New("query must contain exactly one statement")
		}
		if !readingWords.MatchString(code) {
			return errors.New("query only allows read-oriented statements: SELECT, WITH, EXPLAIN, SHOW, DESCRIBE")
		}
		if writingWords.MatchString(code) || d == dsn.DriverMSSQL && mssqlWords.MatchString(code) || d == dsn.DriverSQLite && sqliteWords.MatchString(code) {
			return errors.New("query contains a mutating or unsafe SQL keyword; use execute for write operations")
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
//   - MySQL, MariaDB and Percona run it in a read-only transaction.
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
