package instances

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestInstanceSummaryOmitsConnectionSecrets(t *testing.T) {
	tests := []struct {
		dsn, host, port, database, user string
	}{
		{"postgres://alice:password-secret@[::1]/sales?sslpassword=query-secret", "::1", "5432", "sales", "alice"},
		{"mysql://alice:password-secret@db:3307/sales?token=query-secret", "db", "3307", "sales", "alice"},
		{"sqlserver://alice:password-secret@db/Reports?DataBase=sales&token=query-secret", "db", "1433", "sales", "alice"},
		{"sqlite:///data/sales.db?token=query-secret", "", "", "/data/sales.db", ""},
		{"sqlite://:memory:", "", "", ":memory:", ""},
		{"postgres://alice:password-secret@db:invalid/sales", "", "", "", ""},
	}
	for _, tt := range tests {
		v := newInstanceView(record{DSN: tt.dsn})
		if v.Host != tt.host || v.Port != tt.port || v.Database != tt.database || v.User != tt.user {
			t.Errorf("summary = host %q port %q database %q user %q; want %q %q %q %q", v.Host, v.Port, v.Database, v.User, tt.host, tt.port, tt.database, tt.user)
		}
		body, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		for _, forbidden := range []string{"password-secret", "query-secret", "sslpassword", "DataBase", "token", "dsn"} {
			if strings.Contains(string(body), forbidden) {
				t.Errorf("summary leaked %q: %s", forbidden, body)
			}
		}
	}
}
