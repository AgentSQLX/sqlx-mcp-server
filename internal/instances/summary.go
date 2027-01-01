package instances

import (
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/AgentSQLX/sqlx-mcp-server/internal/dsn"
)

// connectionSummary is what a card says about where an instance connects: the
// host, the port, the database and the user. It is read from the DSN and has
// no password and no parameter; it is also all that the HTTP views take from
// it, whoever configured the instance.
type connectionSummary struct {
	Host, Port, Database, User string
}

// SummarizeDSN reads the summary of raw, a DSN that dsn.Parse accepted as cfg.
// A part that the DSN does not say is filled in only when the connection is
// certain to use it; otherwise it is left empty. The connection itself is not
// changed by any of this.
func SummarizeDSN(cfg *dsn.Config, raw string) connectionSummary {
	s := connectionSummary{Host: cfg.Host, Port: cfg.Port, Database: cfg.Database}
	if cfg.Driver == dsn.DriverSQLite {
		return s
	}
	u, err := url.Parse(raw)
	if err != nil {
		return s
	}
	s.User = u.User.Username()
	if cfg.SQLDriver == string(dsn.DriverPostgres) {
		return postgresSummary(s, cfg.Driver, u.Query())
	}
	if cfg.Driver == dsn.DriverMSSQL {
		s.Database = sqlServerDatabase(u)
	}
	if s.Port == "" {
		s.Port = defaultPort(cfg.Driver, u)
	}
	return s
}

// lib/pq accepts target fields in the query as well as the URL. It sorts
// options before parsing them, so a conflicting query value isn't necessarily
// the winner. Omit ambiguous fields rather than duplicating the driver's sort.
// Don't call pq.NewConfig here: it also reads local user and service settings.
func postgresSummary(s connectionSummary, driver dsn.Driver, query url.Values) connectionSummary {
	opts := make(url.Values)
	for key, values := range query {
		key = strings.TrimSpace(key)
		if key == "database" {
			key = "dbname"
		}
		switch key {
		case "host", "hostaddr", "port", "dbname", "user", "service":
			opts[key] = append(opts[key], values...)
		}
	}
	field := func(key, current string) string {
		v := opts.Get(key)
		if len(opts[key]) > 1 || (v != "" && current != "" && current != v) {
			return ""
		}
		if v == "" {
			return current
		}
		return v
	}
	s.Database = field("dbname", s.Database)
	s.User = field("user", s.User)
	s.Host = field("host", s.Host)
	if s.Host == "" || opts.Has("hostaddr") || os.Getenv("PGHOSTADDR") != "" {
		s.Host, s.Port = "", ""
		return s
	}
	s.Port = field("port", s.Port)
	if s.Port != "" {
		if _, err := strconv.ParseUint(s.Port, 10, 16); err != nil {
			s.Port = ""
		}
	} else if !opts.Has("port") && driver != dsn.DriverCockroach &&
		!opts.Has("service") && os.Getenv("PGSERVICE") == "" && os.Getenv("PGPORT") == "" {
		s.Port = "5432"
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
	case dsn.DriverMSSQL:
		// With an instance name in the path, the port is looked up by the SQL
		// Server Browser and is not 1433.
		if u.Path == "" || u.Path == "/" {
			return "1433"
		}
	}
	// ClickHouse does not add a port to a host supplied without one.
	return ""
}
