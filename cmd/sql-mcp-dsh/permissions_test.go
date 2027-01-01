package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/client/transport"
	"github.com/mark3labs/mcp-go/mcp"
)

// A malformed flag cannot silently become a writable connection. Duplicate
// IDs would also make a read-only and a writable entry ambiguous.
func TestInvalidCatalogPermissions(t *testing.T) {
	const row = `{"id":"db-000000000001","dsn":"sqlite://:memory:"`
	for _, rows := range []string{
		row + `,"readOnly":"false"}`,
		row + `,"readOnly":true},` + row + `,"readOnly":false}`,
	} {
		raw := `{"default":"db-000000000001","instances":[` + rows + `]}`
		if err := serveCatalog(t.Context(), raw, strings.NewReader(""), io.Discard); err == nil {
			t.Errorf("accepted invalid permissions: %s", rows)
		}
	}
}

// Launch the TestStdio child so that JSON decoding, default selection and
// tool discovery all use the same code as a DSH session.
func startCatalog(t *testing.T, ctx context.Context, defaultID string, instances []map[string]any) *client.Client {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"default": defaultID, "instances": instances})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	env := []string{"SQLX_DSH_TEST_CHILD=1", "SQLX_DSH_CATALOG=" + string(raw), "GOCOVERDIR=" + dir}
	session, err := client.NewStdioMCPClientWithOptions(os.Args[0], env, []string{"-test.run=^TestStdio$"},
		transport.WithCommandFunc(func(_ context.Context, exe string, env, args []string) (*exec.Cmd, error) {
			cmd := exec.CommandContext(ctx, exe, args...)
			cmd.Env, cmd.Dir = env, dir
			return cmd, nil
		}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := session.Close(); err != nil {
			t.Error(err)
		}
	})
	var init mcp.InitializeRequest
	init.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	init.Params.ClientInfo = mcp.Implementation{Name: "dsh-permissions", Version: "1"}
	if _, err := session.Initialize(ctx, init); err != nil {
		t.Fatal(err)
	}
	return session
}

func TestCatalogPermissions(t *testing.T) {
	const (
		read   = "db-000000000001"
		legacy = "db-000000000002"
		write  = "db-000000000003"
		typo   = "db-000000000004"
	)
	for _, tc := range []struct {
		name      string
		defaultID string
		mixed     bool
	}{
		{"all read-only", legacy, false},
		{"read-only default", read, true},
		{"writable default", write, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Memory databases could accept writes even without a writable
			// file. A rejected CREATE therefore tests the gateway itself.
			instances := []map[string]any{
				{"id": read, "dsn": "sqlite://:memory:", "readOnly": true},
				{"id": legacy, "dsn": "sqlite://:memory:"},
			}
			want := map[string]bool{read: true, legacy: true}
			wantTools := []string{"describe_object", "list_instances", "list_objects", "query"}
			path := filepath.Join(t.TempDir(), "write.db")
			if tc.mixed {
				if err := os.WriteFile(path, nil, 0600); err != nil {
					t.Fatal(err)
				}
				raw := "sqlite://" + (&url.URL{Path: filepath.ToSlash(path)}).EscapedPath()
				instances = append(instances, map[string]any{"id": write, "dsn": raw, "readOnly": false})
				want[write] = false
				wantTools = append(wantTools, "execute")
				slices.Sort(wantTools)
			}

			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			t.Cleanup(cancel)
			session := startCatalog(t, ctx, tc.defaultID, instances)
			list, err := session.ListTools(ctx, mcp.ListToolsRequest{})
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, tool := range list.Tools {
				names = append(names, tool.Name)
			}
			slices.Sort(names)
			if !slices.Equal(names, wantTools) {
				t.Fatalf("tools = %v, want %v", names, wantTools)
			}

			call := func(name, id, sql string, denied bool) string {
				t.Helper()
				args := map[string]any{}
				if id != "" {
					args["instance"] = id
				}
				if sql != "" {
					args["sql"] = sql
				}
				var req mcp.CallToolRequest
				req.Params.Name, req.Params.Arguments = name, args
				result, err := session.CallTool(ctx, req)
				if err != nil {
					t.Fatal(err)
				}
				if result.IsError != denied {
					t.Fatalf("%s instance=%q SQL=%q: isError=%t, want %t: %v", name, id, sql, result.IsError, denied, result.Content)
				}
				return result.Content[0].(mcp.TextContent).Text
			}
			var listing struct {
				Instances []struct {
					ID       string
					ReadOnly *bool `json:"read_only"`
				}
			}
			if err := json.Unmarshal([]byte(call("list_instances", "", "", false)), &listing); err != nil {
				t.Fatal(err)
			}
			got := map[string]bool{}
			for _, row := range listing.Instances {
				if row.ReadOnly == nil {
					t.Fatalf("%s omitted read_only", row.ID)
				}
				got[row.ID] = *row.ReadOnly
			}
			if !maps.Equal(got, want) {
				t.Fatalf("permissions = %v, want %v", got, want)
			}
			for _, id := range []string{"", read, legacy} {
				call("query", id, "SELECT 1", false)
			}
			call("query", typo, "SELECT 1", true)
			if !tc.mixed {
				return
			}
			for _, id := range []string{read, legacy, typo} {
				call("execute", id, "CREATE TABLE denied(x)", true)
			}
			if tc.defaultID == read {
				call("execute", "", "CREATE TABLE denied(x)", true)
			}
			call("execute", write, "CREATE TABLE records(value INTEGER)", false)
			target := write
			if tc.defaultID == write {
				target = "" // omitted selector must use the writable default
			}
			call("execute", target, "INSERT INTO records VALUES(42)", false)
			call("query", target, "INSERT INTO records VALUES(0)", true)
			call("execute", typo, "INSERT INTO records VALUES(0)", true)

			// A separate connection must see the committed row, and nothing
			// from the rejected query or an unknown instance fallback.
			db, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			var count, value int
			if err := db.QueryRowContext(ctx, "SELECT count(*), max(value) FROM records").Scan(&count, &value); err != nil {
				t.Fatal(err)
			}
			if count != 1 || value != 42 {
				t.Fatalf("persisted count=%d value=%d", count, value)
			}
		})
	}
}
