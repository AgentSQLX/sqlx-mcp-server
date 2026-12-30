package oauth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AgentSQLX/sqlx-mcp-server/internal/tokens"
	"github.com/mark3labs/mcp-go/client/transport"
)

const origin = "https://db.example"
const callback = "http://127.0.0.1:42001/callback"
const resource = origin + "/mcp"
const verifier = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"

type fixture struct {
	*Server
	mux *http.ServeMux
	t   *testing.T
}

func newFixture(t *testing.T, origins ...string) *fixture {
	t.Helper()
	if origins == nil {
		origins = []string{origin}
	}
	m, err := tokens.Open(t.TempDir(), "", tokens.WithInstanceIDs(func(_ context.Context) ([]string, error) { return []string{"app", "other"}, nil }))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close() })
	s := New(origins, m)
	mux := http.NewServeMux()
	s.Register(mux, mux)
	return &fixture{Server: s, mux: mux, t: t}
}
func (f *fixture) request(path string, body any, want int) *httptest.ResponseRecorder {
	f.t.Helper()
	method, typ, data := "POST", "application/json", ""
	switch b := body.(type) {
	case nil:
		method = "GET"
	case url.Values:
		typ = "application/x-www-form-urlencoded"
		data = b.Encode()
	case string:
		data = b
	default:
		raw, _ := json.Marshal(b)
		data = string(raw)
	}
	r := httptest.NewRequest(method, origin+path, strings.NewReader(data))
	r.Header.Set("Content-Type", typ)
	r.Header.Set("Origin", origin)
	w := httptest.NewRecorder()
	f.mux.ServeHTTP(w, r)
	if w.Code != want {
		f.t.Fatalf("%s %s: got %d want %d", method, r.URL.Path, w.Code, want)
	}
	return w
}
func (f *fixture) call(path string, body any, want int) map[string]any {
	f.t.Helper()
	w := f.request(path, body, want)
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		f.t.Fatal(err)
	}
	return m
}
func (f *fixture) client() string {
	return f.call("/register", map[string]any{"client_name": "CLI", "redirect_uris": []string{callback}, "token_endpoint_auth_method": "none", "grant_types": []string{"authorization_code", "refresh_token", deviceGrant}}, 201)["client_id"].(string)
}
func authQuery(id string) url.Values {
	return url.Values{"client_id": {id}, "redirect_uri": {callback}, "response_type": {"code"}, "resource": {resource}, "code_challenge": {transport.GenerateCodeChallenge(verifier)}, "code_challenge_method": {"S256"}, "state": {"random-state"}, "scope": {"mcp:read offline_access"}}
}
func (f *fixture) start(q url.Values) string {
	w := f.request("/authorize?"+q.Encode(), nil, 302)
	u, err := url.Parse(w.Header().Get("Location"))
	if err != nil || u.Path != "/oauth/consent" || u.Query().Get("request") == "" {
		f.t.Fatal("bad consent URL")
	}
	return u.Query().Get("request")
}
func (f *fixture) decide(id string, approve bool) map[string]any {
	return f.call("/api/oauth/decision", map[string]any{"request_id": id, "approve": approve, "instances": []string{"app"}}, 200)
}
func TestRegistrationAndDiscovery(t *testing.T) {
	f := newFixture(t)
	doc := f.call("/.well-known/oauth-authorization-server", nil, 200)
	if doc["issuer"] != origin || doc["registration_endpoint"] != origin+"/register" || doc["device_authorization_endpoint"] != origin+"/device_authorization" {
		t.Fatal(doc)
	}
	for _, path := range []string{"/mcp", "/db/app/mcp"} {
		doc := f.call("/.well-known/oauth-protected-resource"+path, nil, 200)
		if doc["resource"] != origin+path {
			t.Fatal(doc)
		}
		r := httptest.NewRequest("GET", origin+path, nil)
		if !strings.Contains(f.Challenge(r, true), `resource_metadata="`+origin+"/.well-known/oauth-protected-resource"+path+`"`) {
			t.Fatal("missing challenge")
		}
	}
	for _, uri := range []string{"https://outside.test/callback", "http://127.0.0.1.evil:40/", "http://user@localhost:123/cb", "http://localhost:65536/", "http://localhost:8080/cb#x", "http://localhost:1/cb?a=b", "http://localhost:1/..", "http://localhost:0/", "http://localhost:2/hello%0A"} {
		f.call("/register", map[string]any{"redirect_uris": []string{uri}}, 400)
	}
	device := f.call("/register", map[string]any{"grant_types": []string{deviceGrant}, "token_endpoint_auth_method": "none"}, 201)
	if list, ok := device["redirect_uris"].([]any); !ok || len(list) != 0 {
		t.Fatal("a device client needs no callback, and clients parse the list")
	}
	f.call("/register", map[string]any{"grant_types": []string{"password"}}, 400)
	f.call("/register", map[string]any{"token_endpoint_auth_method": "client_secret_basic", "redirect_uris": []string{callback}}, 400)
	f.call("/register", `{`, 400)
	f.call("/register", `{"redirect_uris":["`+callback+`"]} {}`, 400)
	id := f.client()
	if id == "" {
		t.Fatal("missing client")
	}
	for k, v := range map[string]string{"client_id": "other", "redirect_uri": "http://127.0.0.1:42001/different", "response_type": "token", "code_challenge_method": "plain", "code_challenge": "a", "resource": "https://other.example/mcp", "scope": "admin"} {
		q := authQuery(id)
		q.Set(k, v)
		f.request("/authorize?"+q.Encode(), nil, 400)
	}
	q := authQuery(id)
	q.Add("client_id", id)
	f.request("/authorize?"+q.Encode(), nil, 400)
}

// A native client learns its port only when it starts to listen (RFC 8252), and
// some offer a hosted callback as well, which never receives a code from here.
func TestNativeCallbacks(t *testing.T) {
	f := newFixture(t)
	reg := f.call("/register", map[string]any{"redirect_uris": []string{"https://editor.example/redirect", "http://127.0.0.1/", "http://localhost:33418/cb"}, "grant_types": []string{codeGrant, refreshGrant}}, 201)
	if got, _ := json.Marshal(reg["redirect_uris"]); string(got) != `["http://127.0.0.1/","http://localhost:33418/cb"]` {
		t.Fatalf("registered callbacks: %s", got)
	}
	q := authQuery(reg["client_id"].(string))
	for uri, ok := range map[string]bool{
		"http://127.0.0.1:50123/":         true,
		"http://localhost:50123/cb":       true,
		"http://127.0.0.1/":               false, // no port to answer on
		"http://127.0.0.1:50123/other":    false,
		"http://localhost:50123/":         false, // registered under the other name only
		"https://editor.example/redirect": false,
	} {
		q.Set("redirect_uri", uri)
		if !ok {
			f.request("/authorize?"+q.Encode(), nil, 400)
			continue
		}
		if got := f.decide(f.start(q), true)["redirect_uri"].(string); !strings.HasPrefix(got, uri+"?") {
			t.Errorf("code sent to %s, want %s", got, uri)
		}
	}
}

// Clients compare the issuer and the resource with the address they were given.
func TestLoopbackNames(t *testing.T) {
	const ip, name = "http://127.0.0.1:8088", "http://localhost:8088"
	f := newFixture(t, ip, name)
	send := func(method, target string, body url.Values) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, target, strings.NewReader(body.Encode()))
		if body != nil {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		w := httptest.NewRecorder()
		f.mux.ServeHTTP(w, r)
		return w
	}
	for _, base := range []string{ip, name} {
		for path, want := range map[string]string{
			"/.well-known/oauth-protected-resource/mcp": `"resource":"` + base + `/mcp"`,
			"/.well-known/oauth-authorization-server":   `"issuer":"` + base + `"`,
		} {
			if w := send("GET", base+path, nil); w.Code != 200 || !strings.Contains(w.Body.String(), want) {
				t.Errorf("%s%s: %d %s", base, path, w.Code, w.Body)
			}
		}
		if got := f.Challenge(httptest.NewRequest("POST", base+"/mcp", nil), false); !strings.Contains(got, `"`+base+`/.well-known/`) {
			t.Errorf("challenge at %s: %s", base, got)
		}
	}
	r := httptest.NewRequest("POST", name+"/register", strings.NewReader(`{"redirect_uris":["`+callback+`"],"grant_types":["authorization_code","refresh_token"]}`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	f.mux.ServeHTTP(w, r)
	var client struct {
		ID string `json:"client_id"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &client); w.Code != 201 || err != nil {
		t.Fatal(w.Code, err)
	}
	q := authQuery(client.ID)
	q.Set("resource", name+"/mcp")
	if w := send("GET", ip+"/authorize?"+q.Encode(), nil); w.Code != 400 {
		t.Fatal("a resource belongs to the issuer it was discovered at", w.Code)
	}
	w = send("GET", name+"/authorize?"+q.Encode(), nil)
	_, rid, _ := strings.Cut(w.Header().Get("Location"), "request=")
	// The administrator may well have the other address open.
	r = httptest.NewRequest("POST", ip+"/api/oauth/decision", strings.NewReader(`{"request_id":"`+rid+`","approve":true,"instances":["app"]}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", ip)
	w = httptest.NewRecorder()
	f.mux.ServeHTTP(w, r)
	var reply struct {
		Redirect string `json:"redirect_uri"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &reply); w.Code != 200 || err != nil {
		t.Fatal(w.Code, err)
	}
	u, _ := url.Parse(reply.Redirect)
	if u.Query().Get("iss") != name {
		t.Fatal("the client must get back the issuer it started with")
	}
	form := url.Values{"client_id": {client.ID}, "grant_type": {codeGrant}, "resource": {name + "/mcp"}, "code": {u.Query().Get("code")}, "code_verifier": {verifier}, "redirect_uri": {callback}}
	if w := send("POST", name+"/token", form); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	if w := send("GET", "http://rebound.example:8088/.well-known/oauth-authorization-server", nil); w.Code != 403 || !strings.Contains(w.Body.String(), ip) {
		t.Fatal("another Host must be refused and told the address", w.Code, w.Body)
	}
}

// Some clients repeat the granted scope when they refresh (RFC 6749, section 6).
func TestRefreshScope(t *testing.T) {
	f := newFixture(t)
	id := f.client()
	q := authQuery(id)
	q.Set("scope", "mcp:read mcp:write offline_access")
	u, _ := url.Parse(f.decide(f.start(q), true)["redirect_uri"].(string))
	pair := f.call("/token", url.Values{"client_id": {id}, "grant_type": {codeGrant}, "resource": {resource}, "code": {u.Query().Get("code")}, "code_verifier": {verifier}, "redirect_uri": {callback}}, 200)
	for _, step := range []struct {
		scope  string
		status int
	}{
		{"mcp:read mcp:write", 400}, // asked for at first, never approved
		{"admin", 400},
		{"mcp:read offline_access", 200},
		{"mcp:read", 200},
		{"", 200},
	} {
		form := url.Values{"client_id": {id}, "grant_type": {refreshGrant}, "resource": {resource}, "refresh_token": {pair["refresh_token"].(string)}}
		if step.scope != "" {
			form.Set("scope", step.scope)
		}
		reply := f.call("/token", form, step.status)
		if step.status != 200 {
			if reply["error"] != "invalid_scope" {
				t.Fatal(step.scope, reply)
			}
			continue // refused before the refresh token was spent
		}
		if pair = reply; pair["scope"] != "mcp:read offline_access" {
			t.Fatal("the reply names what was granted", pair["scope"])
		}
	}
}

// A client that names no scope gets what it registered, else what the challenge
// announces. offline_access counts only with the refresh grant.
func TestDefaultScope(t *testing.T) {
	f := newFixture(t)
	q := authQuery(f.client())
	q.Del("scope")
	p := f.call("/api/oauth/pending", map[string]string{"request_id": f.start(q)}, 200)
	if p["offline"] != true || p["allow_execute"] != false {
		t.Fatal(p)
	}
	register := func(metadata map[string]any) {
		metadata["redirect_uris"] = []string{callback}
		q.Set("client_id", f.call("/register", metadata, 201)["client_id"].(string))
	}
	register(map[string]any{"scope": "mcp:read", "grant_types": []string{codeGrant, refreshGrant}})
	if p := f.call("/api/oauth/pending", map[string]string{"request_id": f.start(q)}, 200); p["offline"] != true || p["allow_execute"] != false {
		t.Fatal("registered for reading:", p)
	}
	// Without the refresh grant there is no refresh token, and a scope that was
	// copied from the challenge is no error.
	for _, metadata := range []map[string]any{{}, {"scope": "mcp:read"}} {
		register(metadata)
		for _, scope := range []string{"", defaultScope} {
			q.Set("scope", scope)
			if p := f.call("/api/oauth/pending", map[string]string{"request_id": f.start(q)}, 200); p["offline"] != false || p["lifetime"] != float64(3600) {
				t.Fatal("no refresh token for a client that cannot use one:", p)
			}
		}
	}
}

// Without OAuth, a client still tries to register, and shows the reply.
func TestOffExplainsItselfAndCanRevoke(t *testing.T) {
	f := newFixture(t)
	g, err := f.store.ApproveOAuth(t.Context(), tokens.OAuthGrant{ClientID: "c", Resource: resource, Instances: []string{"app"}}, time.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.ExchangeOAuth(t.Context(), g.ID, true); err != nil {
		t.Fatal(err)
	}
	f.Server = New(nil, f.store)
	f.mux = http.NewServeMux()
	f.Register(f.mux, f.mux)
	if got := f.call("/register", map[string]any{}, 404)["error_description"]; !strings.Contains(got.(string), "OAUTH_ISSUER") {
		t.Fatal(got)
	}
	if f.Challenge(httptest.NewRequest("GET", resource, nil), false) != "" {
		t.Fatal("nothing to discover")
	}
	list := f.call("/api/oauth/grants", nil, 200)
	if list["enabled"] != false || len(list["grants"].([]any)) != 1 {
		t.Fatal(list)
	}
	// Browsers send Origin with a DELETE. Like the keys, a grant can be revoked
	// from whatever address the administrator uses.
	r := httptest.NewRequest("DELETE", "http://10.0.0.5:8088/api/oauth/grants/"+g.ID, nil)
	r.Header.Set("Origin", "http://10.0.0.5:8088")
	w := httptest.NewRecorder()
	f.mux.ServeHTTP(w, r)
	if w.Code != 204 {
		t.Fatal(w.Code)
	}
}

func TestAuthorizationCodeAndRefresh(t *testing.T) {
	f := newFixture(t)
	id := f.client()
	q := authQuery(id)
	rid := f.start(q)
	p := f.call("/api/oauth/pending", map[string]string{"request_id": rid}, 200)
	if p["client_name"] != "CLI" || p["request_id"] != rid || p["allow_execute"] != false || p["offline"] != true || p["lifetime"] != float64(30*24*3600) {
		t.Fatal(p)
	}
	for _, input := range []string{`{"instances":[]}`, `{"instances":["other"],"allow_execute":true}`, `{"instances":["gone"]}`} {
		f.call("/api/oauth/decision", `{"request_id":"`+rid+`","approve":true,`+input[1:], 400)
	}
	redirect := f.decide(rid, true)["redirect_uri"].(string)
	u, _ := url.Parse(redirect)
	if u.Query().Get("state") != "random-state" || u.Query().Get("iss") != origin || !strings.HasPrefix(redirect, callback+"?") {
		t.Fatal("callback")
	}
	f.call("/api/oauth/decision", map[string]any{"request_id": rid, "approve": true}, 400)
	form := url.Values{"client_id": {id}, "grant_type": {"authorization_code"}, "resource": {resource}, "code": {u.Query().Get("code")}, "code_verifier": {verifier}, "redirect_uri": {callback}}
	for k, v := range map[string]string{"client_id": f.client(), "redirect_uri": "http://localhost:123/callback", "code_verifier": strings.Repeat("a", 44), "resource": origin + "/db/app/mcp"} {
		wrong, _ := url.ParseQuery(form.Encode())
		wrong.Set(k, v)
		f.call("/token", wrong, 400)
	}
	pair := f.call("/token", form, 200)
	if pair["token_type"] != "Bearer" || pair["refresh_token"] == nil || pair["access_token"] == nil {
		t.Fatal("no pair")
	}
	f.call("/token", form, 400)
	refresh := url.Values{"client_id": {id}, "grant_type": {"refresh_token"}, "resource": {resource}, "refresh_token": {pair["refresh_token"].(string)}}
	if f.call("/token", refresh, 200)["access_token"] == pair["access_token"] {
		t.Fatal("not rotated")
	}
	f.call("/token", refresh, 400)
	rid = f.start(q)
	denied := f.decide(rid, false)
	if !strings.Contains(denied["redirect_uri"].(string), "error=access_denied") {
		t.Fatal("missing rejection")
	}
}
func TestDeviceAuthorization(t *testing.T) {
	f := newFixture(t)
	id := f.client()
	now := time.Now()
	f.now = func() time.Time { return now }
	target := origin + "/db/app/mcp"
	for _, result := range []string{"deny", "approve", "expire"} {
		req := url.Values{"client_id": {id}, "scope": {"mcp:read mcp:write offline_access"}, "resource": {target}}
		codes := f.call("/device_authorization", req, 200)
		user := codes["user_code"].(string)
		if len(user) != 9 || codes["verification_uri"] != origin+"/device" {
			t.Fatal("device instructions")
		}
		form := url.Values{"client_id": {id}, "resource": {target}, "grant_type": {deviceGrant}, "device_code": {codes["device_code"].(string)}}
		poll := func(want string) {
			t.Helper()
			if got := f.call("/token", form, 400)["error"]; got != want {
				t.Fatalf("poll: %s, want %s", got, want)
			}
		}
		poll("authorization_pending")
		poll("slow_down")
		now = now.Add(10 * time.Second)
		poll("authorization_pending")
		p := f.call("/api/oauth/pending", map[string]string{"user_code": strings.ToLower(strings.ReplaceAll(user, "-", ""))}, 200)
		rid := p["request_id"].(string)
		if p["instance"] != "app" || p["allow_execute"] != true || p["user_code"] != user {
			t.Fatal("bad device scope")
		}
		f.call("/api/oauth/pending", map[string]string{"request_id": rid}, 400)
		f.call("/api/oauth/decision", map[string]any{"request_id": rid, "approve": true, "instances": []string{"other"}}, 400)
		if result == "expire" {
			now = now.Add(11 * time.Minute)
			poll("expired_token")
			continue
		}
		f.decide(rid, result == "approve")
		now = now.Add(10 * time.Second)
		if result == "deny" {
			poll("access_denied")
			continue
		}
		pair := f.call("/token", form, 200)
		if pair["scope"] != "mcp:read offline_access" {
			t.Fatal("write must be explicitly approved")
		}
		poll("expired_token")
	}
}
func TestGrantLifecycleAndLimits(t *testing.T) {
	f := newFixture(t)
	f.request("/.well-known/oauth-protected-resource", nil, 200)
	f.request("/.well-known/oauth-protected-resource/sse", nil, 404)
	f.request("/api/oauth/grants", map[string]string{}, 405)
	if f.Challenge(httptest.NewRequest("GET", origin+"/sse", nil), false) != "" {
		t.Fatal("unexpected SSE challenge")
	}
	id := f.client()
	q := authQuery(id)
	q.Set("scope", "mcp:read mcp:write")
	rid := f.start(q)
	d := map[string]any{"request_id": rid, "instances": []string{"app"}, "approve": true, "allow_execute": true}
	resp := f.call("/api/oauth/decision", d, 200)
	location, _ := url.Parse(resp["redirect_uri"].(string))
	form := url.Values{"grant_type": {codeGrant}, "client_id": {id}, "redirect_uri": {callback}, "code": {location.Query().Get("code")}, "code_verifier": {verifier}, "resource": {resource}}
	pair := f.call("/token", form, 200)
	if pair["refresh_token"] != nil || pair["scope"] != "mcp:read mcp:write" {
		t.Fatal("unexpected token scope")
	}
	grants := f.call("/api/oauth/grants", nil, 200)["grants"].([]any)
	if len(grants) != 1 {
		t.Fatal("grant count")
	}
	body, _ := json.Marshal(grants)
	if strings.Contains(string(body), pair["access_token"].(string)) {
		t.Fatal("bearer in list")
	}
	path := "/api/oauth/grants/" + grants[0].(map[string]any)["id"].(string)
	f.request(path, nil, 405)
	for _, status := range []int{204, 404} {
		r := httptest.NewRequest("DELETE", origin+path, nil)
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		f.mux.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatal(w.Code)
		}
	}
	for range 12 {
		f.request("/api/oauth/pending", map[string]string{"user_code": "UNKNOWN"}, 400)
	}
	f.request("/api/oauth/pending", map[string]string{"user_code": "UNKNOWN"}, 429)
	f.request("/api/oauth/decision", map[string]string{"request_id": rid}, 400)
	f.request("/api/oauth/pending", map[string]string{"request_id": rid, "user_code": "x"}, 400)
	f.request("/api/oauth/pending", map[string]string{"ignored": "x"}, 400)
	f.request("/register", strings.Repeat("x", 20000), 400)
}

// Requests that nobody answers make room for new ones. An approved one waits
// for its client. The table is larger than one address can fill in the time a
// request waits, at the rate it is allowed.
func TestPendingRequestsMakeRoom(t *testing.T) {
	f := newFixture(t)
	now := time.Now()
	f.now = func() time.Time { return now }
	if oneAddress := (60 + 30) * int(consentTTL/time.Minute); maxPending <= oneAddress {
		t.Fatalf("one address can fill the table: %d requests, room for %d", oneAddress, maxPending)
	}
	id := f.client()
	form := url.Values{"client_id": {id}, "resource": {resource}}
	codes := f.call("/device_authorization", form, 200)
	approved := f.call("/api/oauth/pending", map[string]any{"user_code": codes["user_code"]}, 200)["request_id"].(string)
	f.decide(approved, true)
	now = now.Add(time.Second)
	first := f.start(authQuery(id))
	for i := range maxPending {
		a := &interaction{review: review{RequestID: strconv.Itoa(i), ExpiresAt: now.Add(consentTTL + time.Duration(i))}}
		if !f.save(a) {
			t.Fatal("a full table refused a new request")
		}
	}
	if len(f.pending) != maxPending {
		t.Fatal(len(f.pending), "requests are waiting")
	}
	f.call("/api/oauth/pending", map[string]string{"request_id": first}, 400)
	f.call("/api/oauth/pending", map[string]string{"request_id": strconv.Itoa(maxPending - 1)}, 200)
	form = url.Values{"client_id": {id}, "resource": {resource}, "grant_type": {deviceGrant}, "device_code": {codes["device_code"].(string)}}
	f.call("/token", form, 200)
}

// Behind a proxy every client has the proxy's address. A stranger there must
// not stop the others from renewing, and a full limiter must not either.
func TestLimitsSpareOtherClients(t *testing.T) {
	f := newFixture(t)
	now := time.Now()
	f.now = func() time.Time { return now }
	id := f.client()
	u, _ := url.Parse(f.decide(f.start(authQuery(id)), true)["redirect_uri"].(string))
	pair := f.call("/token", url.Values{"client_id": {id}, "grant_type": {codeGrant}, "resource": {resource}, "code": {u.Query().Get("code")}, "code_verifier": {verifier}, "redirect_uri": {callback}}, 200)
	for range 1000 {
		f.request("/token", url.Values{"grant_type": {refreshGrant}}, 400)
	}
	f.call("/token", url.Values{"client_id": {id}, "grant_type": {refreshGrant}, "resource": {resource}, "refresh_token": {pair["refresh_token"].(string)}}, 200)
	clear(f.limits)
	for i := range maxLimits {
		f.limits[strconv.Itoa(i)] = window{until: now.Add(time.Minute), count: 1}
	}
	f.client() // an address that the limiter has not seen
	if len(f.limits) > maxLimits {
		t.Fatal("the limiter grew to", len(f.limits))
	}
}

// An approval just before the end still reaches the device at its next poll.
func TestLateDeviceApproval(t *testing.T) {
	f := newFixture(t)
	now := time.Now()
	f.now = func() time.Time { return now }
	id := f.client()
	codes := f.call("/device_authorization", url.Values{"client_id": {id}, "resource": {resource}}, 200)
	now = now.Add(consentTTL - 2*time.Second)
	f.decide(f.call("/api/oauth/pending", map[string]any{"user_code": codes["user_code"]}, 200)["request_id"].(string), true)
	now = now.Add(pollInterval)
	f.call("/token", url.Values{"client_id": {id}, "resource": {resource}, "grant_type": {deviceGrant}, "device_code": {codes["device_code"].(string)}}, 200)
}

func TestNoScopeOrClientEscalation(t *testing.T) {
	f := newFixture(t)
	id := f.call("/register", map[string]any{"scope": "mcp:read", "redirect_uris": []string{callback}}, 201)["client_id"].(string)
	f.request("/device_authorization", url.Values{"client_id": {id}, "resource": {resource}}, 400)
	q := authQuery(id)
	q.Set("scope", "mcp:read mcp:write") // more than it registered
	f.request("/authorize?"+q.Encode(), nil, 400)
	for _, form := range []url.Values{{"resource": {resource}}, {"client_id": {id}, "resource": {resource}, "grant_type": {"password"}}, {"resource": {resource}, "client_id": {id}, "grant_type": {refreshGrant}}, {"resource": {resource}, "client_id": {id}, "grant_type": {codeGrant}}, {"resource": {resource}, "client_id": {id}, "client_secret": {"unsupported"}}} {
		f.request("/token", form, 400)
	}
	for _, body := range []string{`{"redirect_uris":[],"grant_types":["refresh_token"]}`, `{"redirect_uris":["` + callback + `"],"grant_types":["unsupported"]}`} {
		f.request("/register", body, 400)
	}
}

func TestProtocolGuards(t *testing.T) {
	f := newFixture(t)
	for _, r := range []*http.Request{httptest.NewRequest("POST", "https://other.test/register", nil), httptest.NewRequest("POST", origin+"/api/oauth/decision", nil)} {
		r.Header.Set("Origin", "https://other.test")
		w := httptest.NewRecorder()
		f.mux.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatal(w.Code)
		}
	}
	f.request("/token", nil, 405)
	f.request("/register", url.Values{}, 415)
	f.request("/token", url.Values{"grant_type": {"other"}}, 400)
	f.request("/device_authorization", url.Values{"client_id": {"bad"}}, 400)
	f.request("/token", url.Values{"grant_type": {"authorization_code", "other"}}, 400)
	f.request("/api/oauth/pending", map[string]string{"user_code": "invalid"}, 400)
	id := f.client()
	q := authQuery(id)
	rid := f.start(q)
	var wg sync.WaitGroup
	results := make(chan int, 2)
	for range 2 {
		wg.Go(func() {
			r := httptest.NewRequest("POST", origin+"/api/oauth/decision", strings.NewReader(`{"request_id":"`+rid+`","approve":false}`))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Origin", origin)
			w := httptest.NewRecorder()
			f.mux.ServeHTTP(w, r)
			results <- w.Code
		})
	}
	wg.Wait()
	if <-results+<-results != 600 {
		t.Fatal("decision not single-use")
	}
}
