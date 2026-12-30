package server

import (
	"context"
	"os"
	"strings"
	"testing"

	_ "github.com/go-sql-driver/mysql"
	_ "github.com/lib/pq"

	"github.com/AgentSQLX/sqlx-mcp-server/internal/dsn"
)

// Each database quotes and comments in its own way. Text that one of them
// takes for a string is code to another.
func TestReadQueryFollowsTheDialect(t *testing.T) {
	const (
		lite  = dsn.DriverSQLite
		pg    = dsn.DriverPostgres
		my    = dsn.DriverMySQL
		ms    = dsn.DriverMSSQL
		click = dsn.DriverClickHouse
	)
	for _, c := range []struct {
		driver dsn.Driver
		ok     bool
		sql    string
	}{
		{lite, true, `SELECT 1 AS [a'b], 2 AS ` + "`c\"d`" + ` FROM t;`},
		{lite, true, `SELECT '--', '/*', ';', 'it''s', "delete" FROM t -- drop`},
		{lite, false, `SELECT 1 AS [a'b]; DELETE FROM t; --'`},
		{lite, false, "SELECT 1 AS `a'b`; DELETE FROM t; --'"},
		{lite, false, `SELECT 1 /* /* */; DELETE FROM t`},
		{lite, false, `SELECT [a]]; DELETE FROM t; --]`},
		{lite, false, `SELECT 1 FROM t WHERE x = 'open`},
		{lite, false, `SELECT * FROM t WHERE (PRAGMA query_only = 0)`},
		{lite, true, `SELECT * FROM pragma_table_info('t')`},

		{pg, true, `SELECT $$it's; delete$$, $tag$ ; $tag$, E'a\'; b' FROM t`},
		{pg, true, `SELECT a$b$, ARRAY['x;'] FROM t /* outer /* inner */ ; */`},
		{pg, true, `SELECT 'C:\' AS path`},
		{pg, false, `SELECT $$'$$; DELETE FROM t; --'`},
		{pg, false, `SELECT E'a\''; DELETE FROM t; --'`},
		{pg, false, `SELECT [1]; DELETE FROM t`},
		{pg, false, `SELECT * INTO copy_of_t FROM t`},

		{my, true, "SELECT 'it\\'s; delete', \"a;b\", `c;d` FROM t # ; drop"},
		{my, true, "SELECT /*+ MAX_EXECUTION_TIME(1000) */ 1 -- ;"},
		{my, false, "SELECT 1 --'\n; DELETE FROM t"},
		{my, false, "SELECT 1--'x'; DELETE FROM t"},
		{my, false, "SELECT 1 /*! ; DELETE FROM t */"},
		{my, false, "SELECT 1 /*M! , SLEEP(1) */"},
		{my, false, "SELECT 'a\\'; DELETE FROM t; -- '"},
		{my, false, "SELECT * FROM t INTO OUTFILE '/tmp/x'"},

		{ms, true, `SELECT [a]];delete] FROM t /* /* */ ; */`},
		{ms, false, `SELECT 1 AS [a'b] DELETE FROM t --'`},
		{ms, false, `SELECT * INTO copy_of_t FROM t`},
		{ms, false, `SELECT 1 EXECUTE ('x')`},
		{ms, false, `SELECT 1 SHUTDOWN`},
		{ms, false, `SELECT 1 COMMIT`},

		// A backslash is no escape inside a name, DEL ends nothing but does
		// start a comment, and ANSI_QUOTES turns "..." into a name.
		{my, false, "SELECT 'x' AS `a\\`, '\\'' INTO OUTFILE '/tmp/x' -- `"},
		{my, false, "SELECT 'x' AS \"a\\\", '\\'' INTO OUTFILE '/tmp/x' -- \""},
		{my, false, "SELECT 1 AS `a\\`; COMMIT; DELETE FROM t; SELECT '\\'' -- `"},
		{my, false, "SELECT 'x' AS \"a\\\", '\\'' FROM t WHERE (SELECT 1) DELETE -- \""},
		{my, false, "SELECT 1 --\x7f'\n; COMMIT; DELETE FROM t; -- '"},
		{my, false, "SELECT 'outfile is refused wherever it stands'"},
		{my, true, "SELECT commit, execute FROM builds"},
		{pg, true, "SELECT commit, execute FROM builds"},
		{dsn.DriverDoris, false, "SELECT 'a;b'"},
		{dsn.DriverDoris, true, "SELECT 'ab';"},

		// TiDB, Doris, StarRocks and OceanBase comment in their own ways, so
		// there the whole text is judged, not a reading of it.
		{dsn.DriverTiDB, false, "WITH a AS (SELECT 1) /*T! DELETE FROM t */"},
		{dsn.DriverTiDB, false, "/*T! SET GLOBAL x = 1 # */ SELECT 1"},
		{dsn.DriverStarRocks, false, "WITH a AS (SELECT 1) -- x\r DELETE FROM t"},
		{dsn.DriverDoris, false, "WITH a AS (SELECT 1) --'\n DELETE FROM t WHERE (SELECT 1) -- '"},
		{dsn.DriverDoris, false, "WITH a AS (SELECT 1) /* /* */ ' */ DELETE FROM t WHERE 1 -- '"},
		{dsn.DriverDoris, false, "/* /* */ SELECT 1 */ SET GLOBAL x = 1"},
		{dsn.DriverOceanBase, false, "-- x\r SET GLOBAL x = 1 -- \n SELECT 1"},
		{dsn.DriverTiDB, false, "WITH a AS (SELECT 1.0DELETE FROM t"},
		{dsn.DriverTiDB, true, "-- who signed up\n/* this week */ SELECT last_update, 'a' FROM t -- newest"},
		{click, false, "/* /* */ SELECT 1 */ SYSTEM SHUTDOWN"},
		{click, true, "--users\nSELECT 'delete' FROM t"},

		{ms, false, `SELECT 1 ROLLBACK DISABLE TRIGGER ALL ON t`},
		{ms, false, `SELECT 1.0ROLLBACK SELECT 1.0DELETE FROM t`},
		{ms, false, `SELECT 1eDELETE FROM t`},
		{ms, false, `SELECT 0x1UPDATE t`},
		{ms, true, `SELECT col1, t2.x FROM t2 OPTION (RECOMPILE, USE HINT('DISABLE_PARAMETER_SNIFFING'))`},
		{ms, false, "SELECT 1 --\r DELETE FROM t"},
		{ms, false, `SELECT 1 SAVE TRANSACTION s`},
		{ms, false, `SELECT 1 SET IMPLICIT_TRANSACTIONS ON`},
		{ms, false, `SELECT 1 USE other`},

		{click, true, "SELECT 'a\\'b;', `c;d` FROM t"},
		{click, false, "SELECT 1; DROP TABLE t"},
	} {
		if err := validateReadQuery(c.sql, c.driver, ""); (err == nil) != c.ok {
			t.Errorf("%s %q: allowed=%v (%v), want %v", c.driver, c.sql, err == nil, err, c.ok)
		}
	}
}

// In a double-byte character set the last byte of a character can swallow the
// quote or backslash after it, which moves where a string ends.
func TestReadQueryFollowsTheCharacterSet(t *testing.T) {
	const stmt = "SELECT '\u4e2d', ' DELETE FROM t -- '"
	for charset, ok := range map[string]bool{"": true, "utf8mb4": true, "gbk": false, "big5": false} {
		if err := validateReadQuery(stmt, dsn.DriverMariaDB, charset); (err == nil) != ok {
			t.Errorf("charset %q: %v", charset, err)
		}
	}
	for url, want := range map[string]string{
		"user:pw@tcp(h:1)/db": "", "user:pw@tcp(h:1)/db?charset=GBK": "gbk",
		"user:pw@tcp(h:1)/db?charset=utf8mb4,utf8": "utf8mb4", "user:pw@tcp(h:1)/db?collation=big5_chinese_ci": "big5",
	} {
		if got := charsetOf(url); got != want {
			t.Errorf("%s: %q, want %q", url, got, want)
		}
	}
}

// The database holds a query to reading too: what the text check cannot see,
// such as a function with side effects, must fail there.
func assertDatabaseRefusesWrites(t *testing.T, app *AppServer, writes ...string) {
	t.Helper()
	ctx := context.Background()
	count := func() (n int) {
		t.Helper()
		if err := app.db.QueryRowContext(ctx, `SELECT count(*) FROM ro_check`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, stmt := range writes {
		rows, release, err := app.openReadRows(ctx, stmt)
		if err == nil {
			for rows.Next() {
			}
			err = rows.Err()
			release()
		}
		if err == nil || count() != 2 {
			t.Errorf("%q: error %v, %d rows left", stmt, err, count())
		}
	}
	// Reading works, and writing with execute still does afterwards.
	result, err := app.queryToolHandler(ctx, newToolRequest(map[string]interface{}{"sql": "SELECT n FROM ro_check ORDER BY n"}))
	if err != nil {
		t.Fatal(err)
	}
	var reply queryResponse
	decodeToolJSON(t, result, &reply)
	if reply.RowCount != 2 {
		t.Fatal("rows:", reply.RowCount)
	}
	for range 3 { // every pooled connection, not only a fresh one
		if _, err := app.executeToolHandler(ctx, newToolRequest(map[string]interface{}{"sql": "UPDATE ro_check SET n = n"})); err != nil {
			t.Fatal("execute after query:", err)
		}
	}
}

func seedReadOnlyCheck(t *testing.T, url string) *AppServer {
	t.Helper()
	app, err := newAppServer(testDatabaseConfig("ro", "ro", url))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.close)
	for _, stmt := range []string{`DROP TABLE IF EXISTS ro_check`, `CREATE TABLE ro_check (n int)`, `INSERT INTO ro_check VALUES (1), (2)`} {
		if _, err := app.db.ExecContext(context.Background(), stmt); err != nil {
			t.Fatal(err)
		}
	}
	return app
}

func TestSQLiteQueryCannotWrite(t *testing.T) {
	app := seedReadOnlyCheck(t, sqliteFileDSN(t, "read-only"))
	ctx := context.Background()
	for _, stmt := range []string{
		`SELECT 1 AS [a'b]; DELETE FROM ro_check; --'`,
		"SELECT 1 AS `a'b`; DELETE FROM ro_check; --'",
	} {
		if _, err := app.queryToolHandler(ctx, newToolRequest(map[string]interface{}{"sql": stmt})); err == nil {
			t.Error("accepted:", stmt)
		}
	}
	assertDatabaseRefusesWrites(t, app, `DELETE FROM ro_check`, `DROP TABLE ro_check`, `SELECT 1; DELETE FROM ro_check`)
}

// Run with a disposable database: SQLX_TEST_PG_DSN=postgres://...
func TestPostgresQueryCannotWrite(t *testing.T) {
	url := os.Getenv("SQLX_TEST_PG_DSN")
	if url == "" {
		t.Skip("SQLX_TEST_PG_DSN is not set")
	}
	app := seedReadOnlyCheck(t, url)
	if _, err := app.db.ExecContext(context.Background(), `CREATE OR REPLACE FUNCTION ro_wipe() RETURNS int LANGUAGE sql AS 'DELETE FROM ro_check; SELECT 1'`); err != nil {
		t.Fatal(err)
	}
	assertDatabaseRefusesWrites(t, app,
		`DELETE FROM ro_check`,
		`SELECT ro_wipe()`,
		`WITH gone AS (DELETE FROM ro_check RETURNING *) SELECT * FROM gone`,
		`SELECT 1; DELETE FROM ro_check`,
		`SELECT 1; COMMIT; DELETE FROM ro_check`,
	)
	for _, stmt := range []string{`SHOW server_version`, `EXPLAIN SELECT * FROM ro_check;`, `SELECT 1::bigint, 2::int2, true, now(), gen_random_uuid(), 'x'::bytea, 1.5::numeric, NULL`} {
		if _, err := app.queryToolHandler(context.Background(), newToolRequest(map[string]interface{}{"sql": stmt})); err != nil {
			t.Error(stmt, err)
		}
	}
}

// Run with a disposable database: SQLX_TEST_MYSQL_DSN=mariadb://...
func TestMySQLQueryCannotWrite(t *testing.T) {
	url := os.Getenv("SQLX_TEST_MYSQL_DSN")
	if url == "" {
		t.Skip("SQLX_TEST_MYSQL_DSN is not set")
	}
	app := seedReadOnlyCheck(t, url)
	ctx := context.Background()
	for _, stmt := range []string{`DROP FUNCTION IF EXISTS ro_wipe`, `CREATE FUNCTION ro_wipe() RETURNS int DETERMINISTIC MODIFIES SQL DATA BEGIN DELETE FROM ro_check; RETURN 1; END`} {
		if _, err := app.db.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	assertDatabaseRefusesWrites(t, app, `DELETE FROM ro_check`, `SELECT ro_wipe()`, `SELECT 1; DELETE FROM ro_check`)
	sep := "?"
	if strings.Contains(url, "?") {
		sep = "&"
	}
	many := seedReadOnlyCheck(t, url+sep+"multiStatements=true")
	// Past the text check, the server still has to refuse a second statement.
	assertDatabaseRefusesWrites(t, many, `SELECT 1; COMMIT; DELETE FROM ro_check`, `SELECT ';'; DELETE FROM ro_check`)
	for _, stmt := range []string{"SELECT 1 AS `a\\`; COMMIT; DELETE FROM ro_check; SELECT '\\'' -- `", "SELECT 1 --\x7f'\n; COMMIT; DELETE FROM ro_check; -- '"} {
		if _, err := many.queryToolHandler(ctx, newToolRequest(map[string]interface{}{"sql": stmt})); err == nil {
			t.Error("accepted:", stmt)
		}
	}
	// A semicolon in a string is still no second statement.
	if _, err := many.queryToolHandler(ctx, newToolRequest(map[string]interface{}{"sql": `SELECT GROUP_CONCAT(n SEPARATOR ';') FROM ro_check`})); err != nil {
		t.Error(err)
	}
	for _, stmt := range []string{`SHOW TABLES`, `DESCRIBE ro_check`, `EXPLAIN SELECT * FROM ro_check;`, `SELECT 1, 'x', now(), 1.5, NULL`} {
		if _, err := app.queryToolHandler(ctx, newToolRequest(map[string]interface{}{"sql": stmt})); err != nil {
			t.Error(stmt, err)
		}
	}
}
