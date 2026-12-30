package instances

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"

	"github.com/AgentSQLX/sqlx-mcp-server/internal/config"
	"github.com/AgentSQLX/sqlx-mcp-server/internal/dsn"
)

// summaryCases are DSNs and what a card may say about each: where it connects,
// which database and which user, never how. A port that the DSN does not write
// is shown only when the driver is certain to use that port.
var summaryCases = []struct {
	name, dsn, host, port, database, user string
}{
	{"postgres IPv6 default port", "postgres://alice:password-secret@[::1]/sales?sslpassword=query-secret", "::1", "5432", "sales", "alice"},
	{"postgresql scheme", "postgresql://alice:password-secret@db/sales", "db", "5432", "sales", "alice"},
	{"postgres query fields", "postgres://db?port=6432&dbname=sales&user=alice&password=password-secret&sslpassword=query-secret", "db", "6432", "sales", "alice"},
	{"postgres decoded keys", "greenplum://db?%20port%09=6543&database=sales&user=a%2Bb", "db", "6543", "sales", "a+b"},
	{"postgres matching fields", "postgres://alice@db:6432/sales?host=db&port=6432&dbname=sales&user=alice", "db", "6432", "sales", "alice"},
	{"postgres conflicting fields", "postgres://alice:password-secret@old.example:5432/old?host=new.example&port=6432&dbname=new&user=bob", "", "", "", ""},
	{"postgres conflicting port", "postgres://alice@db:5432/sales?port=6432", "db", "", "sales", "alice"},
	{"postgres ambiguous ports", "postgres://alice@db/sales?port=6432&port=6543", "db", "", "sales", "alice"},
	{"postgres invalid port", "postgres://alice@db/sales?port=query-secret", "db", "", "sales", "alice"},
	{"postgres separate network target", "postgres://alice@db/sales?hostaddr=192.0.2.7", "", "", "sales", "alice"},
	{"postgres service port unknown", "postgres://alice@db/sales?service=reports", "db", "", "sales", "alice"},
	{"cockroach query port", "cockroach://alice@crdb/defaultdb?port=26257", "crdb", "26257", "defaultdb", "alice"},
	{"mysql explicit port", "mysql://alice:password-secret@db:3307/sales?token=query-secret", "db", "3307", "sales", "alice"},
	{"mysql IPv6 explicit port", "mysql://alice:password-secret@[2001:db8::1]:3307/sales", "2001:db8::1", "3307", "sales", "alice"},
	{"mysql default port", "mysql://alice:password-secret@db/sales", "db", "3306", "sales", "alice"},
	{"mariadb default port", "mariadb://alice:password-secret@db/sales", "db", "3306", "sales", "alice"},
	{"percona default port", "percona://alice:password-secret@db/sales", "db", "3306", "sales", "alice"},
	{"oceanbase default port", "oceanbase://alice:password-secret@db/sales", "db", "3306", "sales", "alice"},
	{"tidb default port", "tidb://alice:password-secret@db/sales", "db", "4000", "sales", "alice"},
	{"doris default port", "doris://alice:password-secret@db/sales", "db", "9030", "sales", "alice"},
	{"starrocks default port", "starrocks://alice:password-secret@db/sales", "db", "9030", "sales", "alice"},
	{"greenplum default port", "greenplum://alice:password-secret@db/sales", "db", "5432", "sales", "alice"},
	{"opengauss default port", "opengauss://alice:password-secret@db/sales", "db", "5432", "sales", "alice"},
	{"mogdb default port", "mogdb://alice:password-secret@db/sales", "db", "5432", "sales", "alice"},
	// The Postgres driver connects to its own default, not to 26257, so no
	// port is better than a wrong one.
	{"cockroach without port", "cockroach://alice:password-secret@crdb/defaultdb?sslmode=require", "crdb", "", "defaultdb", "alice"},
	{"cockroach explicit port", "cockroach://alice:password-secret@crdb:26257/defaultdb", "crdb", "26257", "defaultdb", "alice"},
	// The ClickHouse driver adds no port to a host that has none.
	{"clickhouse without port", "clickhouse://alice:password-secret@ch/analytics", "ch", "", "analytics", "alice"},
	{"clickhouse explicit port", "clickhouse://alice:password-secret@ch:8123/analytics?protocol=http", "ch", "8123", "analytics", "alice"},
	{"sqlserver default port", "sqlserver://alice:password-secret@db?database=sales&token=query-secret", "db", "1433", "sales", "alice"},
	{"sqlserver empty instance path", "sqlserver://alice:password-secret@db/?database=sales", "db", "1433", "sales", "alice"},
	// A named instance is found through the SQL Server Browser: its port is
	// not 1433, and not known here.
	{"sqlserver named instance", "sqlserver://alice:password-secret@db/Reports?DataBase=sales&token=query-secret", "db", "", "sales", "alice"},
	{"sqlserver instance with port", "sqlserver://alice:password-secret@db:1444/Reports?database=sales", "db", "1444", "sales", "alice"},
	// The driver refuses a database named twice; the card does not pick one.
	{"sqlserver database twice in different case", "sqlserver://alice:password-secret@db?database=sales&DataBase=archive", "db", "1433", "", "alice"},
	{"sqlserver database twice", "sqlserver://alice:password-secret@db?database=sales&database=archive", "db", "1433", "", "alice"},
	{"sqlite file", "sqlite:///data/sales.db?token=query-secret", "", "", "/data/sales.db", ""},
	{"sqlite memory", "sqlite://:memory:", "", "", ":memory:", ""},
	{"malformed port is not shown at all", "postgres://alice:password-secret@db:invalid/sales", "", "", "", ""},
}

func clearSummaryEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{"PGPORT", "PGSERVICE", "PGHOSTADDR"} {
		t.Setenv(key, "")
	}
}

func TestSummaryDoesNotPublishPostgresEnvironment(t *testing.T) {
	clearSummaryEnv(t)
	t.Setenv("PGPORT", "6432")
	t.Setenv("PGUSER", "local-user")
	t.Setenv("PGDATABASE", "local-db")
	v := newInstanceView(record{DSN: "postgres://db"})
	if v.Host != "db" || v.Port != "" || v.User != "" || v.Database != "" {
		t.Error("do not assume port 5432 or copy defaults from the server environment")
	}
	if got := newInstanceView(record{DSN: "postgres://db:5444"}).Port; got != "5444" {
		t.Errorf("explicit port = %q; want 5444", got)
	}
}

func TestInstanceSummaryOmitsConnectionSecrets(t *testing.T) {
	clearSummaryEnv(t)
	for _, tt := range summaryCases {
		t.Run(tt.name, func(t *testing.T) {
			// For MySQL and its relatives the port on a card is the one in the
			// connection string that the driver is given, written or not.
			if cfg, err := dsn.Parse(tt.dsn); err == nil && cfg.SQLDriver == "mysql" {
				if want := "@tcp(" + net.JoinHostPort(tt.host, tt.port) + ")"; !strings.Contains(cfg.ConnStr, want) {
					t.Fatalf("the driver connects with %q, which has no %q", cfg.ConnStr, want)
				}
			}
			// The answer must not depend on the order of a map: ask it often.
			for range 25 {
				v := newInstanceView(record{DSN: tt.dsn})
				if v.Host != tt.host || v.Port != tt.port || v.Database != tt.database || v.User != tt.user {
					t.Fatalf("summary = host %q port %q database %q user %q; want %q %q %q %q", v.Host, v.Port, v.Database, v.User, tt.host, tt.port, tt.database, tt.user)
				}
				body, err := json.Marshal(v)
				if err != nil {
					t.Fatal(err)
				}
				for _, forbidden := range []string{"password-secret", "query-secret", "sslpassword", "DataBase", "token", "dsn"} {
					if strings.Contains(string(body), forbidden) {
						t.Fatalf("summary leaked %q: %s", forbidden, body)
					}
				}
			}
		})
	}
}

// summaryOf is what a card reads from an instance.
type summaryOf struct{ Driver, Dialect, Host, Port, Database, User string }

func summarize(v instanceView) summaryOf {
	return summaryOf{v.Driver, v.Dialect, v.Host, v.Port, v.Database, v.User}
}

// decodeView reads an instance from a response; a list gives the one with id.
func decodeView(t *testing.T, label, body, id string) instanceView {
	t.Helper()
	var list listResponse
	if err := json.Unmarshal([]byte(body), &list); err == nil && list.Instances != nil {
		for _, v := range list.Instances {
			if v.ID == id {
				return v
			}
		}
		t.Fatalf("%s: no instance %q in %s", label, id, body)
	}
	var v instanceView
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		t.Fatalf("%s: %v: %s", label, err, body)
	}
	return v
}

// Whatever route a card is drawn from, and whoever configured the instance, it
// says the same thing, and it says nothing a password or a parameter is in.
func TestInstanceSummaryIsTheSameOnEveryRoute(t *testing.T) {
	clearSummaryEnv(t)
	m, _ := openTestManager(t)
	var external []config.DatabaseConfig
	type pair struct {
		managed, external string
		want              summaryOf
	}
	ids := map[string]pair{}
	for n, tt := range summaryCases {
		cfg, err := dsn.Parse(tt.dsn)
		if err != nil {
			continue // malformed URLs are rejected on create
		}
		p := pair{
			managed: fmt.Sprintf("managed-%d", n), external: fmt.Sprintf("external-%d", n),
			want: summaryOf{string(cfg.Driver), cfg.Driver.DisplayName(), tt.host, tt.port, tt.database, tt.user},
		}
		ids[tt.name] = p
		payload, err := json.Marshal(createRequest{ID: p.managed, Name: tt.name, DSN: tt.dsn})
		if err != nil {
			t.Fatal(err)
		}
		code, body := call(t, m, http.MethodPost, "/api/instances", string(payload))
		if code != http.StatusCreated {
			t.Fatalf("%s: create = %d %s", tt.name, code, body)
		}
		if got := summarize(decodeView(t, tt.name+" create", body, p.managed)); got != p.want {
			t.Errorf("%s: create says %+v, want %+v", tt.name, got, p.want)
		}
		for _, secret := range []string{"password-secret", "query-secret"} {
			checkNoSecret(t, tt.name+" create", body, secret)
		}
		external = append(external, config.DatabaseConfig{ID: p.external, Name: tt.name, DSN: tt.dsn})
	}
	m.SetExternal(external)

	code, list := call(t, m, http.MethodGet, "/api/instances", "")
	if code != http.StatusOK {
		t.Fatalf("list = %d %s", code, list)
	}
	for _, secret := range []string{"password-secret", "query-secret", "sslpassword", "DataBase", "token"} {
		checkNoSecret(t, "list", list, secret)
	}

	for _, tt := range summaryCases {
		p, ok := ids[tt.name]
		if !ok {
			continue
		}
		want := p.want
		fromList := summarize(decodeView(t, tt.name+" list", list, p.managed))
		if fromList != want {
			t.Errorf("%s: list says %+v, want %+v", tt.name, fromList, want)
		}

		code, body := call(t, m, http.MethodGet, "/api/instances/"+p.managed, "")
		if code != http.StatusOK {
			t.Fatalf("%s: get = %d %s", tt.name, code, body)
		}
		if got := summarize(decodeView(t, tt.name+" get", body, p.managed)); got != want {
			t.Errorf("%s: item says %+v, want %+v", tt.name, got, want)
		}

		code, body = call(t, m, http.MethodPatch, "/api/instances/"+p.managed, `{"memo":"changed"}`)
		if code != http.StatusOK {
			t.Fatalf("%s: patch = %d %s", tt.name, code, body)
		}
		if got := summarize(decodeView(t, tt.name+" patch", body, p.managed)); got != want {
			t.Errorf("%s: patch says %+v, want %+v", tt.name, got, want)
		}

		if got := summarize(decodeView(t, tt.name+" external list", list, p.external)); got != want {
			t.Errorf("%s: external list says %+v, want %+v", tt.name, got, want)
		}
		code, body = call(t, m, http.MethodGet, "/api/instances/"+p.external, "")
		if code != http.StatusOK {
			t.Fatalf("%s: external get = %d %s", tt.name, code, body)
		}
		if got := summarize(decodeView(t, tt.name+" external get", body, p.external)); got != want {
			t.Errorf("%s: external item says %+v, want %+v", tt.name, got, want)
		}
		for _, secret := range []string{"password-secret", "query-secret"} {
			checkNoSecret(t, tt.name+" external get", body, secret)
		}
	}
}
