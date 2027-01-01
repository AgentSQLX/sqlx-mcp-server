package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/url"
	"strings"
	"time"

	"github.com/mark3labs/mcp-go/mcp"

	"github.com/AgentSQLX/sqlx-mcp-server/internal/config"
	"github.com/AgentSQLX/sqlx-mcp-server/internal/dsn"
	"github.com/AgentSQLX/sqlx-mcp-server/internal/instances"
	"github.com/AgentSQLX/sqlx-mcp-server/internal/routing"
)

type managementRequest struct {
	Action    string         `json:"action"`
	ReadOnly  bool           `json:"readOnly"`
	DSN       string         `json:"dsn"`
	Previous  string         `json:"previous"`
	Arguments map[string]any `json:"arguments"`
}

// The host keeps PrivateDSN in the credential store. Only Result is suitable
// for display. Never include a driver's error or any request text in Error.
type managementReply struct {
	OK         bool   `json:"ok"`
	Result     any    `json:"result,omitempty"`
	Error      string `json:"error,omitempty"`
	PrivateDSN string `json:"privateDSN,omitempty"`
}

type connectionView struct {
	DSN       string     `json:"dsn"`
	HasSecret bool       `json:"has_secret"`
	Hidden    string     `json:"hidden,omitempty"`
	Driver    dsn.Driver `json:"driver"`
	Host      string     `json:"host"`
	Port      string     `json:"port"`
	Database  string     `json:"database"`
	User      string     `json:"user"`
}

// This command reads one private host request until EOF and exits. It does
// not participate in MCP and must not intercept the host's timeout signal.
func manage(in io.Reader, out io.Writer) {
	const limit = 128 << 10
	data, err := io.ReadAll(io.LimitReader(in, limit+1))
	var req managementRequest
	reply := managementReply{Error: "Invalid database management request."}
	if err == nil && len(data) <= limit && json.Unmarshal(data, &req) == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		reply = req.run(ctx)
	}
	_ = json.NewEncoder(out).Encode(reply)
}

// Drivers can override the host or identity in the query string, and SQL
// Server puts its instance in the path. Compare those as well as the authority
// before letting a blank password retain any stored credential.
func sameTarget(old, next string) bool {
	a, err := url.Parse(old)
	if err != nil {
		return false
	}
	b, err := url.Parse(next)
	if err != nil || a.Scheme != b.Scheme || a.Host != b.Host || a.User.Username() != b.User.Username() {
		return false
	}
	before, after := a.Query(), b.Query()
	if a.Scheme == "sqlserver" {
		if a.Path != b.Path {
			return false
		}
		// SQL Server names the database in the query instead of the path.
		before.Del("database")
		after.Del("database")
	}
	// Compare non-secret driver options conservatively, including unfamiliar
	// ones. A change may redirect connections or alter authentication.
	return before.Encode() == after.Encode()
}

func (req managementRequest) run(ctx context.Context) managementReply {
	switch req.Action {
	case "inspect", "test", "list_objects", "describe_object":
	default:
		return managementReply{Error: "Unsupported database management action."}
	}
	raw := strings.TrimSpace(req.DSN)
	invalid := managementReply{Error: "Check the database URL, host and credentials. SQLite requires an absolute path or :memory:."}
	if raw == "" || len(raw) > 8192 || strings.ContainsRune(raw, 0) {
		return invalid
	}
	if req.Previous != "" && !strings.HasPrefix(raw, "sqlite://") {
		old, saved, oldErr := dsn.Redact(req.Previous)
		next, provided, err := dsn.Redact(raw)
		if err != nil {
			return invalid
		}
		previous := req.Previous
		if oldErr != nil || saved && !sameTarget(old, next) {
			if !provided {
				return managementReply{Error: "Re-enter credentials after changing the connection target or options."}
			}
			// A replacement starts fresh. In particular, never carry an old
			// token to a new address when only a new password was supplied.
			previous = next
		}
		raw, err = dsn.KeepSecrets(previous, raw)
		if err != nil || len(raw) > 8192 {
			return invalid
		}
	}
	// Metadata never needs a writable SQLite handle. A connection test checks
	// the selected mode without issuing any write statements.
	conn, err := connection(raw, req.Action != "test" || req.ReadOnly)
	if err != nil {
		return invalid
	}
	cfg, err := dsn.Parse(conn)
	if err != nil || cfg.Driver != dsn.DriverSQLite && cfg.Host == "" {
		return invalid
	}
	switch req.Action {
	case "inspect":
		summary := instances.SummarizeDSN(cfg, raw)
		view := connectionView{Driver: cfg.Driver, Host: summary.Host, Port: summary.Port, Database: summary.Database, User: summary.User}
		view.DSN, view.HasSecret, err = dsn.Redact(raw)
		if err != nil {
			view = connectionView{Driver: cfg.Driver, HasSecret: true, Hidden: "Enter the complete URL to replace this connection."}
		} else if cfg.Driver == dsn.DriverSQLite {
			// SQLite takes no credentials and connection() discards all options.
			view.DSN, _, _ = strings.Cut(raw, "?")
		}
		return managementReply{OK: true, Result: view, PrivateDSN: raw}
	case "test":
		failed := managementReply{Error: "Could not connect. Check the database address, credentials and permissions."}
		db, err := sql.Open(cfg.SQLDriver, cfg.ConnStr)
		if err != nil {
			return failed
		}
		defer db.Close()
		query := "SELECT 1"
		if cfg.Driver == dsn.DriverSQLite {
			// A ping alone can succeed for a file that isn't a SQLite database.
			query = "SELECT count(*) FROM sqlite_master"
		}
		var n int
		if err := db.QueryRowContext(ctx, query).Scan(&n); err != nil {
			return failed
		}
		return managementReply{OK: true, Result: struct{}{}}
	default:
		return req.metadata(ctx, conn)
	}
}

func (req managementRequest) metadata(ctx context.Context, conn string) managementReply {
	failed := managementReply{Error: "Could not read metadata. Check the connection, permissions and selection."}
	db := config.DatabaseConfig{ID: "dsh", DSN: conn, MaxOpenConns: 1, MaxIdleConns: 1}
	router, err := routing.New(catalog{db.ID: db})
	if err != nil {
		return failed
	}
	defer router.Close()
	result, err := router.CallMetadata(ctx, db.ID, req.Action, req.Arguments)
	if err != nil || result == nil || result.IsError || len(result.Content) != 1 {
		return failed
	}
	text, ok := result.Content[0].(mcp.TextContent)
	if !ok || !json.Valid([]byte(text.Text)) {
		return failed
	}
	return managementReply{OK: true, Result: json.RawMessage(text.Text)}
}
