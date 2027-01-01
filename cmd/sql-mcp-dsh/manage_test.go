package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type wireReply struct {
	OK         bool           `json:"ok"`
	PrivateDSN string         `json:"privateDSN"`
	Error      string         `json:"error"`
	Result     map[string]any `json:"result"`
}

func sendManagement(t *testing.T, request managementRequest, wantOK bool) wireReply {
	t.Helper()
	body, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	manage(bytes.NewReader(body), &out)
	var reply wireReply
	if err := json.Unmarshal(out.Bytes(), &reply); err != nil || bytes.Count(out.Bytes(), []byte("\n")) != 1 {
		t.Fatalf("expected a single JSON response: %v", err)
	}
	if reply.OK != wantOK || reply.OK != (reply.Result != nil) || reply.OK == (reply.Error != "") {
		t.Fatalf("unexpected %s response: %s", request.Action, out.String())
	}
	if !(reply.OK && request.Action == "inspect") && reply.PrivateDSN != "" {
		t.Fatal("private DSN returned outside a successful inspection")
	}
	public, _ := json.Marshal(reply.Result)
	if bytes.Contains(public, []byte("SECRET")) || strings.Contains(reply.Error, "SECRET") {
		t.Fatal("public result exposed credentials or raw driver error")
	}
	return reply
}

func TestManageInspect(t *testing.T) {
	const old = "postgres://alice:SECRET@db:5432/app?sslmode=require&token=SECRET-TOKEN"
	const edit = "postgres://alice@db:5432/other?sslmode=require"
	reply := sendManagement(t, managementRequest{Action: "inspect", DSN: edit, Previous: old}, true)
	if reply.PrivateDSN != strings.Replace(old, "/app", "/other", 1) {
		t.Fatal("stored credentials were not merged")
	}
	for key, want := range map[string]any{
		"driver": "postgres", "user": "alice", "host": "db", "port": "5432",
		"database": "other", "dsn": edit, "has_secret": true,
	} {
		if reply.Result[key] != want {
			t.Errorf("%s: got %v, want %v", key, reply.Result[key], want)
		}
	}
	for _, d := range []string{
		"postgres://bob@db:5432/app?sslmode=require",
		"postgres://alice@other:5432/app?sslmode=require",
		"postgres://alice@db:5433/app?sslmode=require",
		"mysql://alice@db:5432/app?sslmode=require",
		edit + "&host=other",
		edit + "&user=bob",
		"postgres://alice:SECRET@db:5432/app?password=SECRET",
	} {
		sendManagement(t, managementRequest{Action: "inspect", DSN: d, Previous: old}, false)
	}
	const replacement = "postgres://alice:SECRET-NEW@new:5432/app"
	reply = sendManagement(t, managementRequest{Action: "inspect", DSN: replacement, Previous: old}, true)
	if reply.PrivateDSN != replacement {
		t.Fatal("carried an old credential to a new host")
	}
	reply = sendManagement(t, managementRequest{Action: "inspect", DSN: "mysql://alice:SECRET@host/db#fragment"}, true)
	if reply.Result["hidden"] == nil || reply.Result["dsn"] != "" {
		t.Fatal("unsafe connection was shown")
	}
}

func TestManageSQLServerTarget(t *testing.T) {
	const old = "sqlserver://sa:SECRET@db:1433/REPORTS?database=first"
	req := managementRequest{Action: "inspect", Previous: old, DSN: "sqlserver://sa@db:1433/REPORTS?database=second"}
	reply := sendManagement(t, req, true)
	if reply.PrivateDSN != strings.Replace(old, "first", "second", 1) || reply.Result["database"] != "second" {
		t.Fatal("database edit must preserve credentials")
	}
	req.DSN = "sqlserver://sa@db:1433/OTHER?database=first"
	sendManagement(t, req, false)
}

func TestManageInvalid(t *testing.T) {
	for _, raw := range []string{"bad SECRET", "{}{}", `{"action":"inspect","dsn":"sqlite://:memory:"}{}`} {
		var out bytes.Buffer
		manage(strings.NewReader(raw), &out)
		var reply wireReply
		if err := json.Unmarshal(out.Bytes(), &reply); err != nil || reply.OK || reply.Error == "" || strings.Contains(out.String(), "SECRET") {
			t.Fatal("expected a fixed JSON error")
		}
	}
	for _, action := range []string{"query", "execute", "SECRET"} {
		sendManagement(t, managementRequest{Action: action, DSN: "sqlite://:memory:"}, false)
	}
	for _, d := range []string{"sqlite://relative-SECRET", "postgres:///db", "invalid://SECRET", "clickhouse://host/?debug=true"} {
		sendManagement(t, managementRequest{Action: "inspect", DSN: d}, false)
	}
}

func TestManageSQLite(t *testing.T) {
	sendManagement(t, managementRequest{Action: "test", DSN: "sqlite://:memory:"}, true)
	path := filepath.Join(t.TempDir(), "test.db")
	raw := "sqlite://" + (&url.URL{Path: filepath.ToSlash(path)}).EscapedPath() + "?mode=rwc&token=SECRET"
	// Inspect never connects. Both live actions must override mode=rwc.
	sendManagement(t, managementRequest{Action: "inspect", DSN: raw}, true)
	sendManagement(t, managementRequest{Action: "test", DSN: raw}, false)
	sendManagement(t, managementRequest{Action: "list_objects", DSN: raw}, false)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("management created a missing SQLite file")
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for i := 0; i < 8; i++ {
		if _, err := db.Exec(fmt.Sprintf("CREATE TABLE orders_p%d(id integer)", i)); err != nil {
			t.Fatal(err)
		}
	}
	sendManagement(t, managementRequest{Action: "test", DSN: raw}, true)
	list := func(args map[string]any) map[string]any {
		return sendManagement(t, managementRequest{Action: "list_objects", DSN: raw, Arguments: args}, true).Result
	}
	group := list(nil)["objects"].([]any)[0].(map[string]any)
	if group["kind"] != "table_group" || group["member_count"] != float64(8) {
		t.Fatal(group)
	}
	args := map[string]any{"group_id": group["group_id"], "page_size": 4}
	first := list(args)
	if first["has_more"] != true || first["next_cursor"] == "" || len(first["objects"].([]any)) != 4 {
		t.Fatal(first)
	}
	args["cursor"] = first["next_cursor"]
	second := list(args)
	if second["has_more"] != false || second["objects"].([]any)[0].(map[string]any)["name"] != "orders_p4" {
		t.Fatal(second)
	}
	req := managementRequest{Action: "describe_object", DSN: raw, Arguments: map[string]any{"object_type": "table", "object_name": "orders_p4"}}
	desc := sendManagement(t, req, true).Result
	if desc["columns"].([]any)[0].(map[string]any)["name"] != "id" {
		t.Fatal(desc)
	}
	req.Arguments["object_name"] = "SECRET"
	sendManagement(t, req, false)
}
