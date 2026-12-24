package instances

import (
	"net/url"
	"strings"

	"github.com/longkeyy/sqlx-mcp-server/internal/dsn"
)

// connectionSummary is what a card says about where an instance connects: the
// host, the port, the database and the user. It is read from the DSN and has
// no password and no parameter; it is also all that the HTTP views take from
// it, whoever configured the instance.
type connectionSummary struct {
	Host, Port, Database, User string
}

// summarizeDSN reads the summary of raw, a DSN that dsn.Parse accepted as cfg.
// A part that the DSN does not say is filled in only when the connection is
// certain to use it; otherwise it is left empty. The connection itself is not
// changed by any of this.
func summarizeDSN(cfg *dsn.Config, raw string) connectionSummary {
	s := connectionSummary{Host: cfg.Host, Port: cfg.Port, Database: cfg.Database}
	if cfg.Driver == dsn.DriverSQLite {
		return s
	}
	u, err := url.Parse(raw)
	if err != nil {
		return s
	}
	s.User = u.User.Username()
	if cfg.Driver == dsn.DriverMSSQL {
		s.Database = sqlServerDatabase(u)
	}
	if s.Port == "" {
		s.Port = defaultPort(cfg.Driver, u)
	}
	return s
}

// sqlServerDatabase is the database that a SQL Server DSN names. The driver
// reads the "database" parameter in any case and refuses a DSN that gives it
// twice, so a card that finds two has nothing to say rather than a guess that
// changes from one request to the next.
func sqlServerDatabase(u *url.URL) string {
	var found []string
	for key, values := range u.Query() {
		if strings.EqualFold(key, "database") {
			found = append(found, values...)
		}
	}
	if len(found) != 1 {
		return ""
	}
	return found[0]
}

// defaultPort is the port that the driver for a DSN connects to when the DSN
// writes none, or "" when that is not certain.
func defaultPort(driver dsn.Driver, u *url.URL) string {
	switch driver {
	case dsn.DriverMySQL, dsn.DriverMariaDB, dsn.DriverPercona, dsn.DriverOceanBase:
		return "3306"
	case dsn.DriverTiDB:
		return "4000"
	case dsn.DriverDoris, dsn.DriverStarRocks:
		return "9030"
	case dsn.DriverPostgres, dsn.DriverGreenplum, dsn.DriverOpenGauss, dsn.DriverMogDB:
		return "5432"
	case dsn.DriverMSSQL:
		// With an instance name in the path, the port is looked up by the SQL
		// Server Browser and is not 1433.
		if u.Path == "" || u.Path == "/" {
			return "1433"
		}
	}
	// CockroachDB is reached through the Postgres driver, which knows nothing
	// of 26257, and the ClickHouse driver adds no port to a host without one:
	// whatever default a person expects there, the connection does not use it.
	return ""
}
