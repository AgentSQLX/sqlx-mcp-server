package tokens

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"sync"
	"testing"
	"time"
)

const testIssuer = "https://db.example"

func oauthStore(t *testing.T, dir string) *Manager {
	t.Helper()
	m, err := Open(dir, "", WithInstanceIDs(instanceList("app", "sales")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close() })
	m.EnableOAuth(testIssuer)
	return m
}

func approved(t *testing.T, m *Manager, resource string) (OAuthGrant, OAuthTokens) {
	t.Helper()
	g, err := m.ApproveOAuth(t.Context(), OAuthGrant{ClientID: "client", ClientName: "Test", Resource: resource, Instances: []string{"app"}, Device: true}, time.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	pair, err := m.ExchangeOAuth(t.Context(), g.ID, true)
	if err != nil || pair.AccessToken == "" || pair.RefreshToken == "" {
		t.Fatal("exchange", err)
	}
	if _, err = m.ExchangeOAuth(t.Context(), g.ID, true); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("duplicate exchange", err)
	}
	return g, pair
}

func TestOAuthGrantIsHeaderOnlyAndResourceBound(t *testing.T) {
	dir := t.TempDir()
	m := oauthStore(t, dir)
	ctx := t.Context()
	if err := m.Authorize("", "app", "query"); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("OAuth must never be anonymous")
	}
	_, static := mustCreateToken(t, m, "old", true)
	g, pair := approved(t, m, testIssuer+"/db/app/mcp")
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	m = oauthStore(t, dir)
	if _, status, _ := m.secret(ctx, g.ID); status != 404 {
		t.Fatal("recoverable grant")
	}
	if list, err := m.list(ctx); err != nil || len(list) != 1 {
		t.Fatal("grant appeared in key list", err)
	}
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	check := func(path, key string, want int) {
		t.Helper()
		r := httptest.NewRequest("POST", testIssuer+path, nil)
		if key != "" {
			r.Header.Set("Authorization", "Bearer "+key)
		}
		w := httptest.NewRecorder()
		m.Middleware(next).ServeHTTP(w, r)
		if w.Code != want {
			t.Errorf("status %d; want %d", w.Code, want)
		}
	}
	access := pair.AccessToken
	check("/db/app/mcp", access, 204)
	// A URL credential next to a valid grant is refused, not ignored.
	mixed := httptest.NewRequest("POST", testIssuer+"/db/app/mcp?token="+url.QueryEscape(static), nil)
	mixed.Header.Set("Authorization", "Bearer "+access)
	refused := httptest.NewRecorder()
	m.Middleware(next).ServeHTTP(refused, mixed)
	if refused.Code != 401 {
		t.Errorf("mixed credentials: status %d", refused.Code)
	}
	check("/mcp", access, 401)
	check("/db/sales/mcp", access, 401)
	check("/db/app/sse", access, 401)
	check("/db/app/mcp?token="+url.QueryEscape(access), "", 401)
	check("/db/app/mcp", pair.RefreshToken, 401)
	check("/mcp", static, 204)
	check("/db/app/mcp?token="+url.QueryEscape(static), "", 204)
	w := httptest.NewRecorder()
	m.PathMiddleware(next).ServeHTTP(w, httptest.NewRequest("GET", testIssuer+"/t/"+access+"/db/app/mcp", nil))
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
	if err := m.Authorize(access, "app", "query"); err != nil {
		t.Fatal(err)
	}
	if err := m.Authorize(access, "app", "execute"); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	if err := m.Authorize(access, "sales", "query"); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	if scopes, err := m.Scope(access); err != nil || !scopes.Allows("app") || scopes.Allows("sales") {
		t.Fatal("bad scope", err)
	}
	if err := m.ForgetInstance(ctx, "app"); err != nil {
		t.Fatal(err)
	}
	check("/db/app/mcp", access, 401)
	if _, err := m.RefreshOAuth(ctx, pair.RefreshToken, g.ClientID, g.Resource, false); !errors.Is(err, ErrUnauthorized) {
		t.Fatal(err)
	}
}

func TestOAuthRotationRevocationAndExpiry(t *testing.T) {
	dir := t.TempDir()
	m := oauthStore(t, dir)
	ctx := t.Context()
	g, pair := approved(t, m, testIssuer+"/mcp")
	if _, err := m.RefreshOAuth(ctx, pair.RefreshToken, "other", g.Resource, false); !errors.Is(err, ErrUnauthorized) {
		t.Fatal(err)
	}
	if _, err := m.RefreshOAuth(ctx, pair.RefreshToken, g.ClientID, testIssuer+"/db/app/mcp", false); !errors.Is(err, ErrUnauthorized) {
		t.Fatal(err)
	}
	if _, err := m.RefreshOAuth(ctx, pair.RefreshToken, g.ClientID, g.Resource, true); !errors.Is(err, ErrForbidden) {
		t.Fatal("write was never granted", err)
	}
	next, err := m.RefreshOAuth(ctx, pair.RefreshToken, g.ClientID, g.Resource, false)
	if err != nil || next.RefreshToken == pair.RefreshToken || next.AccessToken == pair.AccessToken {
		t.Fatal("rotation", err)
	}
	if err := m.Authorize(pair.AccessToken, "app", "query"); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("old access", err)
	}
	if err := m.Authorize(next.AccessToken, "app", "query"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.RefreshOAuth(ctx, pair.RefreshToken, g.ClientID, g.Resource, false); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("refresh replay", err)
	}
	if err := m.Authorize(next.AccessToken, "app", "query"); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("replay must revoke family", err)
	}
	g, pair = approved(t, m, testIssuer+"/mcp")
	grants, err := m.OAuthGrants(ctx)
	if err != nil || len(grants) != 1 || grants[0].ID != g.ID || !slices.Equal(grants[0].Instances, []string{"app"}) {
		t.Fatal("grants", err)
	}
	if _, err = m.store.db.Exec(`UPDATE oauth_grants SET access_until=0 WHERE id=?`, g.ID); err != nil {
		t.Fatal(err)
	}
	if err := m.Authorize(pair.AccessToken, "app", "query"); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("expired access", err)
	}
	if ok, err := m.RevokeOAuth(ctx, g.ID); err != nil || !ok {
		t.Fatal("revoke", err)
	}
	if ok, err := m.RevokeOAuth(ctx, g.ID); err != nil || ok {
		t.Fatal("repeat revoke", err)
	}
	if _, err := m.RefreshOAuth(ctx, pair.RefreshToken, g.ClientID, g.Resource, false); !errors.Is(err, ErrUnauthorized) {
		t.Fatal(err)
	}
	m.Close()
	reopened, err := Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if err := reopened.Authorize("", "app", "query"); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("bootstrap reopened")
	}
}

func TestOAuthGrantValidationAndConcurrentExchange(t *testing.T) {
	m := oauthStore(t, t.TempDir())
	ctx := t.Context()
	g := OAuthGrant{ClientID: "client", Resource: testIssuer + "/mcp", AllowExecute: true}
	for _, ids := range [][]string{nil, {"missing"}} {
		g.Instances = ids
		if _, err := m.ApproveOAuth(ctx, g, time.Now().Add(time.Minute)); err == nil {
			t.Fatal("unexpected grant")
		}
	}
	g.Instances = []string{"sales", "app"}
	g, err := m.ApproveOAuth(ctx, g, time.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if err := m.ForgetInstance(ctx, "sales"); err != nil {
		t.Fatal(err)
	}
	c := make(chan OAuthTokens, 4)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			p, err := m.ExchangeOAuth(ctx, g.ID, false)
			if err == nil {
				c <- p
			} else if !errors.Is(err, ErrUnauthorized) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	close(c)
	if len(c) != 1 {
		t.Fatalf("%d successful exchanges", len(c))
	}
	p := <-c
	if p.RefreshToken != "" || m.Authorize(p.AccessToken, "app", "execute") != nil || !errors.Is(m.Authorize(p.AccessToken, "sales", "query"), ErrForbidden) {
		t.Fatal("one-time approval lost scope")
	}
}

func TestOAuthRegistrationStorage(t *testing.T) {
	m := oauthStore(t, t.TempDir())
	ctx := context.Background()
	if err := m.SaveOAuthClient(ctx, "client", []byte(`{"name":"one"}`)); err != nil {
		t.Fatal(err)
	}
	if data, err := m.OAuthClient(ctx, "client"); err != nil || string(data) != `{"name":"one"}` {
		t.Fatal(err)
	}
	if _, err := m.OAuthClient(ctx, "unknown"); !errors.Is(err, ErrUnauthorized) {
		t.Fatal(err)
	}
}

// Anyone who reaches the server can register. Filling the table must push out
// old registrations, not keep new clients from signing in.
func TestOAuthRegistrationsMakeRoom(t *testing.T) {
	m := oauthStore(t, t.TempDir())
	ctx := t.Context()
	if _, err := m.store.db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<?)
		INSERT INTO oauth_clients(id,issuer,metadata,expires) SELECT 'old-'||i, ?, x'7b7d', ?+i FROM n`, maxClients, testIssuer, time.Now().Add(time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"new-1", "new-2"} {
		if err := m.SaveOAuthClient(ctx, id, []byte("{}")); err != nil {
			t.Fatal(id, err)
		}
	}
	var count int
	if err := m.store.db.QueryRow(`SELECT count(*) FROM oauth_clients`).Scan(&count); err != nil || count != maxClients {
		t.Fatal(count, err)
	}
	for id, kept := range map[string]bool{"old-1": false, "old-2": false, "old-3": true, "new-1": true, "new-2": true} {
		if _, err := m.OAuthClient(ctx, id); (err == nil) != kept {
			t.Errorf("%s: %v", id, err)
		}
	}
}

// Some clients keep their ID for good and never register again, so a
// registration that an administrator approved outlasts the others.
func TestOAuthApprovedRegistrationStays(t *testing.T) {
	m := oauthStore(t, t.TempDir())
	ctx := t.Context()
	for _, id := range []string{"client", "stranger"} {
		if err := m.SaveOAuthClient(ctx, id, []byte("{}")); err != nil {
			t.Fatal(err)
		}
	}
	approved(t, m, testIssuer+"/mcp") // of the client "client"
	later := int64(200 * 24 * time.Hour / time.Second)
	if _, err := m.store.db.Exec(`UPDATE oauth_clients SET expires=expires-?`, later); err != nil {
		t.Fatal(err)
	}
	m.EnableOAuth("https://renamed.example")
	if _, err := m.OAuthClient(ctx, "client"); err != nil {
		t.Fatal("approved client, months later and under a new name of the server:", err)
	}
	if _, err := m.OAuthClient(ctx, "stranger"); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("unapproved registration:", err)
	}
}

// An approval that its client has not collected yet is listed too, so that the
// administrator who has second thoughts can take it back.
func TestOAuthUncollectedApprovalCanBeRevoked(t *testing.T) {
	m := oauthStore(t, t.TempDir())
	ctx := t.Context()
	g, err := m.ApproveOAuth(ctx, OAuthGrant{ClientID: "client", Resource: testIssuer + "/mcp", Device: true, Instances: []string{"app"}}, time.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	list, err := m.OAuthGrants(ctx)
	if err != nil || len(list) != 1 || list[0].ID != g.ID || !list[0].Pending {
		t.Fatal("uncollected approval:", list, err)
	}
	if ok, err := m.RevokeOAuth(ctx, g.ID); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if _, err := m.ExchangeOAuth(ctx, g.ID, true); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("revoked before it was collected:", err)
	}
	_, pair := approved(t, m, testIssuer+"/mcp")
	if list, err = m.OAuthGrants(ctx); err != nil || len(list) != 1 || list[0].Pending || pair.AccessToken == "" {
		t.Fatal("collected approval:", list, err)
	}
}
