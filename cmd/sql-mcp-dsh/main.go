// Command sql-mcp-dsh serves DSH database instances over MCP stdio.
// Accept only a host-provided DSN, catalog or management request. Never discover settings
// from the agent's working directory, the management store or CLI arguments.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	_ "github.com/ClickHouse/clickhouse-go/v2"
	"github.com/go-sql-driver/mysql"
	_ "github.com/lib/pq"
	"github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"
	_ "github.com/microsoft/go-mssqldb"
	_ "modernc.org/sqlite"

	"github.com/AgentSQLX/sqlx-mcp-server/internal/config"
	"github.com/AgentSQLX/sqlx-mcp-server/internal/dsn"
	"github.com/AgentSQLX/sqlx-mcp-server/internal/routing"
	"github.com/AgentSQLX/sqlx-mcp-server/internal/server"
)

func main() {
	// The shared server logs connection details and driver errors. DSH may
	// capture both streams, so allow only fixed diagnostics on stderr.
	log.SetOutput(io.Discard)
	_ = mysql.SetLogger(&mysql.NopLogger{})
	if len(os.Args) == 2 && os.Args[1] == "manage" {
		manage(os.Stdin, os.Stdout)
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	var err error
	if raw := os.Getenv("SQLX_DSH_CATALOG"); raw != "" {
		err = serveCatalog(ctx, raw, os.Stdin, os.Stdout)
	} else {
		err = serve(ctx, os.Getenv("SQLX_DSH_DSN"), os.Stdin, os.Stdout)
	}
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func connection(raw string, readOnly bool) (string, error) {
	cfg, err := dsn.Parse(raw)
	if err != nil {
		return "", errors.New("set SQLX_DSH_DSN to a valid database URL")
	}
	switch cfg.Driver {
	case dsn.DriverSQLite:
		// Rebuild from the decoded path. Never forward open flags or startup
		// pragmas from the input. Both modes require an existing file.
		if cfg.Database == ":memory:" {
			return "sqlite://:memory:", nil
		}
		path := cfg.Database
		if filepath.Separator == '\\' && strings.HasPrefix(path, "/") {
			path = strings.TrimPrefix(path, "/")
		}
		if !filepath.IsAbs(path) {
			return "", errors.New("SQLite requires an absolute path or :memory:")
		}
		mode := "rw"
		if readOnly {
			mode = "ro"
		}
		return "sqlite://" + (&url.URL{Path: filepath.ToSlash(path)}).EscapedPath() + "?mode=" + mode, nil
	case dsn.DriverClickHouse:
		// ClickHouse debug logs go directly to stdout, corrupting MCP frames.
		u, _ := url.Parse(raw) // already parsed by dsn.Parse
		if u.Query().Has("debug") {
			return "", errors.New("remove the ClickHouse debug option for MCP stdio")
		}
	}
	return raw, nil
}

func serve(ctx context.Context, raw string, in io.Reader, out io.Writer) error {
	// Legacy single-DSN connections retain their previous read-only behavior.
	conn, err := connection(raw, true)
	if err != nil {
		return err
	}
	db := config.DatabaseConfig{ID: "dsh", DSN: conn, MaxOpenConns: 1, MaxIdleConns: 1}
	apps, err := server.BuildAppServers([]config.DatabaseConfig{db})
	if err != nil {
		return errors.New("could not connect to the configured database")
	}
	defer server.CloseAppServers(apps)

	s := apps[db.ID].MCPServer()
	s.DeleteTools("execute")
	return listen(ctx, s, in, out)
}

func listen(ctx context.Context, s *mcpserver.MCPServer, in io.Reader, out io.Writer) error {
	s.Use(safeErrors)
	transport := mcpserver.NewStdioServer(s)
	transport.SetErrorLogger(log.New(io.Discard, "", 0))
	if err := transport.Listen(ctx, in, out); err != nil && !errors.Is(err, context.Canceled) {
		return errors.New("MCP stdio transport failed")
	}
	return nil
}

// Drivers can echo connection details even after startup, e.g. on reconnect.
func safeErrors(next mcpserver.ToolHandlerFunc) mcpserver.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		result, err := next(ctx, req)
		if errors.Is(err, routing.ErrInstanceReadOnly) {
			return mcp.NewToolResultError(routing.ErrInstanceReadOnly.Error()), nil
		}
		if err != nil || result == nil || result.IsError {
			return mcp.NewToolResultError("Database request failed. Check the instance ID, SQL and database permissions."), nil
		}
		return result, nil
	}
}
