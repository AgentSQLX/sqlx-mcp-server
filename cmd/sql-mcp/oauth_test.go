package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/client/transport"
)

// proxied reaches a running server as a proxy does that forwards the public
// Host, and leaves redirects to the caller.
type proxied struct {
	base liveServer
	host string
}

func (p proxied) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	target, err := url.Parse(string(p.base) + r.URL.RequestURI())
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	req := r.Clone(r.Context())
	req.URL, req.Host, req.RequestURI = target, p.host, ""
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	for key, values := range resp.Header {
		w.Header()[key] = values
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

// TestServeOAuthLogin signs a client in as Codex does, given nothing but the
// public address. ALLOWED_HOSTS is not set: the issuer already names the host.
func TestServeOAuthLogin(t *testing.T) {
	const issuer, callback, verifier = "https://mcp.example.com", "http://127.0.0.1:43210/callback", "a-verifier-of-at-least-forty-three-characters"
	admin := randomToken(t)
	live, _, _ := startServe(t, []string{"serve", "--listen", "127.0.0.1:0", "--data-dir", t.TempDir(), "--admin-token", admin, "--oauth-issuer", issuer},
		map[string]string{"DB_SALES_URL": sqliteDSN(t, "sales"), "DB_OTHER_URL": sqliteDSN(t, "other")})
	server := proxied{live, "mcp.example.com"}
	post := func(path string, form url.Values) *httptest.ResponseRecorder {
		t.Helper()
		return doRequest(t, server, "POST", path, strings.NewReader(form.Encode()), map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
	}
	manage := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		return doRequest(t, server, method, path, strings.NewReader(body), map[string]string{"Content-Type": "application/json", "Origin": issuer, "Authorization": "Bearer " + admin})
	}

	id := fields(t, apiCall(t, server, "POST", "/register", `{"client_name":"Codex","redirect_uris":["`+callback+`"],"grant_types":["authorization_code","refresh_token"]}`, ""))["client_id"].(string)
	query := url.Values{"response_type": {"code"}, "client_id": {id}, "redirect_uri": {callback}, "resource": {issuer + "/mcp"}, "state": {"s"},
		"scope": {"mcp:read offline_access"}, "code_challenge": {transport.GenerateCodeChallenge(verifier)}, "code_challenge_method": {"S256"}}
	consent := doRequest(t, server, "GET", "/authorize?"+query.Encode(), nil, nil)
	page, request, _ := strings.Cut(consent.Header().Get("Location"), "?request=")
	if consent.Code != 302 || page != "/oauth/consent" {
		t.Fatal(consent.Code, page)
	}
	answer := `{"request_id":"` + request + `","approve":true,"instances":["sales"]}`
	if rec := doRequest(t, server, "POST", "/api/oauth/decision", strings.NewReader(answer), map[string]string{"Content-Type": "application/json", "Origin": issuer}); rec.Code != 401 {
		t.Fatal("approval without the admin", rec.Code)
	}
	approved, err := url.Parse(fields(t, manage("POST", "/api/oauth/decision", answer))["redirect_uri"].(string))
	if err != nil {
		t.Fatal(err)
	}
	form := url.Values{"grant_type": {"authorization_code"}, "client_id": {id}, "redirect_uri": {callback}, "resource": {issuer + "/mcp"}, "code": {approved.Query().Get("code")}, "code_verifier": {verifier}}
	pair := fields(t, post("/token", form))

	client := &mcpClient{handler: server, path: "/mcp", token: pair["access_token"].(string)}
	client.initialize(t)
	if got := listedInstances(t, client); !slices.Equal(got, []string{"sales"}) {
		t.Fatalf("instances: %q", got)
	}
	if text, failed := callTool(t, client, "query", map[string]any{"instance": "sales", "sql": "SELECT 1"}); failed {
		t.Fatal(text)
	}
	for tool, instance := range map[string]string{"query": "other", "execute": "sales"} {
		if _, failed := callTool(t, client, tool, map[string]any{"instance": instance, "sql": "SELECT 1"}); !failed {
			t.Errorf("%s on %s was not approved", tool, instance)
		}
	}
	reach := func(path, token string) int {
		t.Helper()
		return doRequest(t, server, "POST", path, initializeBody(t), mcpHeaders(token)).Code
	}
	for _, path := range []string{"/db/sales/mcp", "/sse", "/api/tokens", "/t/" + client.token + "/mcp"} {
		if got := reach(path, client.token); got != 401 {
			t.Errorf("%s with a token for /mcp: %d", path, got)
		}
	}

	old := client.token
	form = url.Values{"grant_type": {"refresh_token"}, "client_id": {id}, "resource": {issuer + "/mcp"}, "refresh_token": {pair["refresh_token"].(string)}}
	client.token = fields(t, post("/token", form))["access_token"].(string)
	if got := listedInstances(t, client); !slices.Equal(got, []string{"sales"}) { // the same MCP session goes on
		t.Fatalf("instances after a refresh: %q", got)
	}
	if got := reach("/mcp", old); got != 401 {
		t.Error("a replaced access token still works", got)
	}

	grants := fields(t, manage("GET", "/api/oauth/grants", ""))["grants"].([]any)
	if len(grants) != 1 {
		t.Fatal(len(grants), "grants")
	}
	if rec := manage("DELETE", "/api/oauth/grants/"+grants[0].(map[string]any)["id"].(string), ""); rec.Code != 204 {
		t.Fatal(rec.Code)
	}
	if got := reach("/mcp", client.token); got != 401 {
		t.Error("a revoked grant still works", got)
	}
	if got := reach("/mcp", ""); got != 401 {
		t.Error("revoking the last grant opened the server", got)
	}
}

func TestServeOAuthDiscoveryAndIsolation(t *testing.T) {
	admin := randomToken(t)
	server, _, _ := startServe(t, []string{"serve", "--listen", "127.0.0.1:0", "--data-dir", t.TempDir(), "--dsn", sqliteDSN(t, "oauth-example"), "--admin-token", admin}, nil)
	base := string(server)
	for _, p := range []string{"/mcp", "/db/default/mcp"} {
		rec := doRequest(t, server, "POST", p, initializeBody(t), mcpHeaders(""))
		metadata := "/.well-known/oauth-protected-resource" + p
		if rec.Code != 401 || !strings.Contains(rec.Header().Get("WWW-Authenticate"), base+metadata) {
			t.Fatalf("missing 401 metadata for %s (%d)", p, rec.Code)
		}
		rec = apiCall(t, server, "GET", metadata, "", "")
		if rec.Code != 200 || fields(t, rec)["resource"] != base+p {
			t.Fatal("incorrect resource discovery")
		}
	}
	for _, p := range []string{"/device", "/oauth/consent"} {
		rec := apiCall(t, server, "GET", p, "", "")
		if rec.Code != 200 || rec.Header().Get("X-Frame-Options") != "DENY" || rec.Header().Get("Referrer-Policy") != "no-referrer" || !strings.Contains(rec.Header().Get("Cache-Control"), "no-store") {
			t.Errorf("insecure consent page headers for %s", p)
		}
	}
	for _, p := range []string{"/api/oauth/decision", "/api/oauth/pending", "/api/oauth/grants"} {
		if rec := apiCall(t, server, "POST", p, "{}", ""); rec.Code != 401 {
			t.Fatal("OAuth management route missing authentication")
		}
	}
	grants := apiCall(t, server, "GET", "/api/oauth/grants", "", admin)
	if grants.Code != 200 || fields(t, grants)["enabled"] != true {
		t.Fatal("OAuth grants not enabled")
	}
	for _, p := range []string{"/sse", "/db/default/sse", "/message", "/t/bad/mcp"} {
		if rec := apiCall(t, server, "POST", p, "{}", ""); rec.Code != 401 || strings.Contains(rec.Header().Get("WWW-Authenticate"), "resource_metadata") {
			t.Fatal("unexpected legacy route challenge")
		}
	}
	client := apiCall(t, server, "POST", "/register", `{"client_name":"Device","grant_types":["urn:ietf:params:oauth:grant-type:device_code"],"token_endpoint_auth_method":"none"}`, "")
	if client.Code != 201 {
		t.Fatal("device registration failed", client.Code)
	}
	id := fields(t, client)["client_id"].(string)
	res, err := http.PostForm(base+"/device_authorization", url.Values{"client_id": {id}, "resource": {base + "/mcp"}})
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var reply map[string]any
	if err := json.NewDecoder(res.Body).Decode(&reply); err != nil || reply["user_code"] == nil || reply["device_code"] == nil {
		t.Fatal("expected a device authorization challenge")
	}
}

func TestServeOAuthOff(t *testing.T) {
	server, _, _ := startServe(t, []string{"serve", "--listen", "127.0.0.1:0", "--data-dir", t.TempDir(), "--oauth-issuer", "off"}, nil)
	rec := doRequest(t, server, "POST", "/mcp", initializeBody(t), mcpHeaders(""))
	if rec.Code != 200 {
		t.Fatal("disabled OAuth changed anonymous bootstrap", rec.Code)
	}
	if rec := apiCall(t, server, "GET", "/.well-known/oauth-authorization-server", "", ""); rec.Code != 404 {
		t.Fatal("unexpected discovery", rec.Code)
	}
}
