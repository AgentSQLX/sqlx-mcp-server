package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AgentSQLX/sqlx-mcp-server/internal/dsn"
)

func TestConnection(t *testing.T) {
	for _, raw := range []string{"", "sqlite://relative.db", "clickhouse://localhost/default?debug=true", "mysql://user:secret@host:bad/db"} {
		if err := serve(t.Context(), raw, strings.NewReader(""), io.Discard); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("invalid input accepted or leaked: %v", err)
		}
	}
	for _, raw := range []string{"sqlite://:memory:", "mysql://localhost/db", "postgres://localhost/app", "clickhouse://localhost/default", "sqlserver://localhost?database=db"} {
		if got, err := connection(raw, true); err != nil || got != raw {
			t.Errorf("connection(%q) = %q, %v", raw, got, err)
		}
	}
}

func TestSQLiteFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secret %#.db")
	raw := "sqlite://" + (&url.URL{Path: filepath.ToSlash(path)}).EscapedPath() + "?mode=rwc&_pragma=query_only(0)"
	if err := serve(t.Context(), raw, strings.NewReader(""), io.Discard); err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("missing database error: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("missing SQLite file should not be created")
	}
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	// A valid path with escaped characters must reach the same file.
	if err := serve(t.Context(), raw, strings.NewReader(""), io.Discard); err != nil {
		t.Fatal(err)
	}
	ro, err := connection(raw, true)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := dsn.Parse(ro)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open(cfg.SQLDriver, cfg.ConnStr)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Ping(); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("CREATE TABLE denied(x)"); err == nil {
		t.Fatal("SQLite connection accepted a write")
	}
}

// Exercise the real command, including driver logging and process exit.
func TestStdio(t *testing.T) {
	if os.Getenv("SQLX_DSH_TEST_CHILD") == "1" {
		main()
		os.Exit(0)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("SQLX_DSH_DSN=sqlite://:memory:\n"), 0600); err != nil {
		t.Fatal(err)
	}
	child := func() *exec.Cmd {
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestStdio$")
		cmd.Dir = dir
		cmd.Env = []string{"SQLX_DSH_TEST_CHILD=1", "DB_URL=sqlite://:memory:", "GOCOVERDIR=" + dir}
		return cmd
	}
	if out, err := child().CombinedOutput(); err == nil || !bytes.Contains(out, []byte("SQLX_DSH_DSN")) {
		t.Fatalf("missing DSN should not read .env or DB_URL: %v %s", err, out)
	}

	var stderr bytes.Buffer
	cmd := child()
	cmd.Env = append(cmd.Env, "SQLX_DSH_DSN=sqlite://:memory:?token=secret")
	cmd.Stderr = &stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cmd.ProcessState == nil {
			cancel()
			_ = cmd.Wait()
		}
	}()
	// Keep stdin open until each response arrives. EOF cancels in-flight calls.
	decoder := json.NewDecoder(out)
	request := func(message string) string {
		t.Helper()
		if _, err := io.WriteString(in, message+"\n"); err != nil {
			t.Fatal(err)
		}
		var response json.RawMessage
		if err := decoder.Decode(&response); err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(response, []byte("secret")) {
			t.Fatal("private details in response")
		}
		return string(response)
	}
	request(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`)
	io.WriteString(in, "{\"jsonrpc\":\"2.0\",\"method\":\"notifications/initialized\"}\n")
	list := request(`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`)
	var tools struct {
		Result struct{ Tools []struct{ Name string } }
	}
	if err := json.Unmarshal([]byte(list), &tools); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range tools.Result.Tools {
		names = append(names, tool.Name)
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"describe_object", "list_objects", "query"}) {
		t.Fatal(names)
	}
	if got := request(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"query","arguments":{"sql":"SELECT 42 AS answer"}}}`); !strings.Contains(got, "answer") || !strings.Contains(got, "42") {
		t.Fatal(got)
	}
	for _, msg := range []string{
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"execute","arguments":{"sql":"CREATE TABLE t(x)"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"query","arguments":{"sql":"CREATE TABLE t(x)"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"query","arguments":{"sql":"SELECT * FROM secret"}}}`,
	} {
		if got := request(msg); !strings.Contains(got, `"isError":true`) && !strings.Contains(got, `"error":`) {
			t.Fatal(got)
		}
	}
	in.Close()
	if err := cmd.Wait(); err != nil || stderr.Len() != 0 {
		t.Fatalf("unexpected exit or diagnostics: %v %s", err, stderr.String())
	}
}
