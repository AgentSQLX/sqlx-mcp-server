package oauth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/AgentSQLX/sqlx-mcp-server/internal/tokens"
	"github.com/mark3labs/mcp-go/client/transport"
)

const (
	consentTTL   = 10 * time.Minute
	codeTTL      = time.Minute
	pollInterval = 5 * time.Second
	// More than one address can fill at its rate before a request expires.
	maxPending = 4096
)

// The browser sees only this projection, never the code used to poll or the
// authorization code. The user must read their device's code to look it up.
type review struct {
	RequestID    string    `json:"request_id"`
	ClientID     string    `json:"client_id"`
	ClientName   string    `json:"client_name"`
	Resource     string    `json:"resource"`
	Instance     string    `json:"instance,omitempty"`
	RedirectURI  string    `json:"redirect_uri,omitempty"`
	AllowExecute bool      `json:"allow_execute"`
	Offline      bool      `json:"offline"`
	Lifetime     int64     `json:"lifetime"` // of the grant, in seconds
	UserCode     string    `json:"user_code,omitempty"`
	ExpiresAt    time.Time `json:"expires_at"`
}

type interaction struct {
	review
	issuer             string
	state, challenge   string
	grantID            string
	denied             bool
	device             bool
	userHash, codeHash [32]byte
	interval           time.Duration
	nextPoll           time.Time
}

func hash(value string) [32]byte { return sha256.Sum256([]byte(value)) }

// target returns the MCP endpoint under issuer that raw names, and its
// instance when the endpoint is fixed to one; or "" for anything else.
func target(raw, issuer string) (string, string) {
	p, ok := strings.CutPrefix(raw, issuer)
	if !ok {
		return "", ""
	}
	if p == "/mcp" {
		return raw, ""
	}
	if match := fixedPath.FindStringSubmatch(p); match != nil {
		return raw, match[1]
	}
	return "", ""
}

func (s *Server) begin(w http.ResponseWriter, r *http.Request, p url.Values, grant, issuer string) *interaction {
	c := s.loadClient(w, r, p.Get("client_id"), grant)
	if c == nil {
		return nil
	}
	resource, id := target(p.Get("resource"), issuer)
	if resource == "" {
		fail(w, 400, "invalid_target", "The resource must be "+issuer+"/mcp or "+issuer+"/db/ID/mcp")
		return nil
	}
	// A client that names no scope asks for what it registered, else to read.
	scope := p.Get("scope")
	if scope == "" {
		if scope = c.Scope; scope == "" {
			scope = "mcp:read"
		}
		scope += " offline_access"
	}
	if !validScope(scope) {
		fail(w, 400, "invalid_scope")
		return nil
	}
	scopes := strings.Fields(scope)
	if c.Scope != "" {
		registered := strings.Fields(c.Scope)
		for _, v := range scopes {
			if v != "offline_access" && !slices.Contains(registered, v) {
				fail(w, 400, "invalid_scope")
				return nil
			}
		}
	}
	if !slices.Contains(scopes, "mcp:read") && !slices.Contains(scopes, "mcp:write") {
		fail(w, 400, "invalid_scope")
		return nil
	}
	// A refresh token needs the refresh grant. Without it the request is not an
	// error: the client gets none, and the token reply says what was granted.
	offline := slices.Contains(scopes, "offline_access") && slices.Contains(c.Grants, refreshGrant)
	now := s.now().UTC()
	a := &interaction{issuer: issuer, review: review{RequestID: rand.Text(), ClientID: c.ID, ClientName: c.Name, Resource: resource, Instance: id, AllowExecute: slices.Contains(scopes, "mcp:write"), Offline: offline, Lifetime: int64(tokens.OAuthLifetime(offline) / time.Second), ExpiresAt: now.Add(consentTTL)}}
	if grant == codeGrant {
		a.RedirectURI = p.Get("redirect_uri")
		a.challenge = p.Get("code_challenge")
		a.state = p.Get("state")
		decoded, err := base64.RawURLEncoding.Strict().DecodeString(a.challenge)
		if p.Get("response_type") != "code" || !c.mayReturnTo(a.RedirectURI) || p.Get("code_challenge_method") != "S256" || err != nil || len(decoded) != sha256.Size || len(a.state) > 1024 {
			fail(w, 400, "invalid_request")
			return nil
		}
	} else {
		a.device = true
		a.interval = pollInterval
	}
	return a
}

// Access to pending and each interaction is serialized. Never hold the lock
// while writing an HTTP response or waiting for the admin to decide.
func (s *Server) purgeLocked() {
	now := s.now()
	for key, a := range s.pending {
		if !now.Before(a.ExpiresAt) {
			delete(s.pending, key)
		}
	}
}

// save keeps a new request until it is answered or expires. Anyone can send
// one, so a full table drops the oldest that nobody has approved.
func (s *Server) save(a *interaction) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.purgeLocked()
	if len(s.pending) >= maxPending {
		oldest := ""
		for id, other := range s.pending {
			if other.grantID == "" && (oldest == "" || other.ExpiresAt.Before(s.pending[oldest].ExpiresAt)) {
				oldest = id
			}
		}
		if oldest == "" {
			return false
		}
		delete(s.pending, oldest)
	}
	if a.device {
		for _, other := range s.pending {
			if other.userHash == a.userHash {
				return false
			}
		}
	}
	s.pending[a.RequestID] = a
	return true
}

func (s *Server) authorize(w http.ResponseWriter, r *http.Request, issuer string) {
	if !s.allow(w, r, 60) {
		return
	}
	p := params(w, r)
	if p == nil {
		return
	}
	a := s.begin(w, r, p, codeGrant, issuer)
	if a == nil {
		return
	}
	if !s.save(a) {
		fail(w, 503, "temporarily_unavailable")
		return
	}
	// The first redirect is always same-origin. Only an administrator can
	// produce a response to a callback registered by the requesting client.
	http.Redirect(w, r, "/oauth/consent?request="+a.RequestID, http.StatusFound)
}

func shortCode() string {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	var b [8]byte
	rand.Read(b[:])
	for i, x := range b {
		b[i] = alphabet[x&31]
	}
	return string(b[:4]) + "-" + string(b[4:])
}
func normalizeCode(code string) string {
	code = strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(code))
	if len(code) != 8 {
		return ""
	}
	return code[:4] + "-" + code[4:]
}
func (s *Server) device(w http.ResponseWriter, r *http.Request, issuer string) {
	if !s.allow(w, r, 30) {
		return
	}
	p := params(w, r)
	if p == nil {
		return
	}
	a := s.begin(w, r, p, deviceGrant, issuer)
	if a == nil {
		return
	}
	code, user := rand.Text()+rand.Text(), shortCode()
	a.codeHash = hash(code)
	a.userHash = hash(user)
	if !s.save(a) {
		fail(w, 503, "temporarily_unavailable")
		return
	}
	respond(w, 200, map[string]any{"device_code": code, "user_code": user, "verification_uri": issuer + "/device", "expires_in": int(consentTTL / time.Second), "interval": int(pollInterval / time.Second)})
}

func (s *Server) review(w http.ResponseWriter, r *http.Request, _ string) {
	var input struct {
		RequestID string `json:"request_id"`
		UserCode  string `json:"user_code"`
	}
	if !readJSON(w, r, &input, true) {
		return
	}
	if (input.RequestID == "") == (input.UserCode == "") {
		fail(w, 400, "invalid_request")
		return
	}
	if input.UserCode != "" && !s.allow(w, r, 12) {
		return
	}
	s.mu.Lock()
	s.purgeLocked()
	a := s.pending[input.RequestID]
	user := normalizeCode(input.UserCode)
	if input.UserCode != "" {
		wanted := hash(user)
		for _, candidate := range s.pending {
			if candidate.device && candidate.userHash == wanted {
				a = candidate
				break
			}
		}
	}
	var result review
	if a != nil && a.device == (input.UserCode != "") && !a.denied && a.grantID == "" {
		result = a.review
		result.UserCode = user
	}
	s.mu.Unlock()
	if result.RequestID == "" {
		fail(w, 400, "Unknown or expired request.")
		return
	}
	respond(w, 200, result)
}

type decision struct {
	RequestID    string   `json:"request_id"`
	Approve      *bool    `json:"approve"`
	Instances    []string `json:"instances"`
	AllowExecute bool     `json:"allow_execute"`
}

func (s *Server) decide(w http.ResponseWriter, r *http.Request, _ string) {
	var d decision
	if !readJSON(w, r, &d, true) {
		return
	}
	if d.Approve == nil {
		fail(w, 400, "Missing decision.")
		return
	}
	s.mu.Lock()
	redirect, err := s.resolve(r, d)
	s.mu.Unlock()
	if err != nil {
		fail(w, 400, "Request expired or permissions invalid.")
		return
	}
	result := map[string]any{"approved": *d.Approve}
	if redirect != "" {
		result["redirect_uri"] = redirect
	}
	respond(w, 200, result)
}

func (s *Server) resolve(r *http.Request, d decision) (string, error) {
	s.purgeLocked()
	a := s.pending[d.RequestID]
	if a == nil || a.denied || a.grantID != "" {
		return "", tokens.ErrUnauthorized
	}
	reply := url.Values{"iss": {a.issuer}}
	if a.state != "" {
		reply.Set("state", a.state)
	}
	if !*d.Approve {
		a.denied = true
		reply.Set("error", "access_denied")
		if !a.device {
			delete(s.pending, d.RequestID)
		}
	} else {
		if (d.AllowExecute && !a.AllowExecute) || len(d.Instances) == 0 || (a.Instance != "" && !slices.Equal(d.Instances, []string{a.Instance})) {
			return "", tokens.ErrForbidden
		}
		// The client has a minute to collect what was approved. A device polls
		// for it, and may do so after an approval just before the end.
		until := s.now().UTC().Add(codeTTL)
		if a.device && a.ExpiresAt.After(until) {
			until = a.ExpiresAt
		}
		g, err := s.store.ApproveOAuth(r.Context(), tokens.OAuthGrant{ClientID: a.ClientID, ClientName: a.ClientName, Resource: a.Resource, Device: a.device, Instances: d.Instances, AllowExecute: d.AllowExecute}, until)
		if err != nil {
			return "", err
		}
		a.grantID = g.ID
		a.ExpiresAt = until
		if !a.device {
			code := rand.Text() + rand.Text()
			a.codeHash = hash(code)
			reply.Set("code", code)
		}
	}
	if a.device {
		return "", nil
	}
	return a.RedirectURI + "?" + reply.Encode(), nil
}

var verifierPattern = regexp.MustCompile(`^[a-zA-Z0-9._~-]{43,128}$`)

// redeem returns the approved grant ID and consumes its single-use credential.
// RFC 8628 slow_down affects this and all subsequent poll intervals.
func (s *Server) redeem(p url.Values, device bool) (string, bool, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.purgeLocked()
	key, unknown := "code", "invalid_grant"
	if device {
		key, unknown = "device_code", "expired_token"
	}
	if p.Get(key) == "" {
		return "", false, "invalid_request"
	}
	wanted := hash(p.Get(key))
	for id, a := range s.pending {
		if a.device != device || a.codeHash != wanted {
			continue
		}
		if a.ClientID != p.Get("client_id") || a.Resource != p.Get("resource") {
			return "", false, "invalid_grant"
		}
		if device {
			now := s.now()
			early := now.Before(a.nextPoll)
			if early {
				a.interval += pollInterval
			}
			a.nextPoll = now.Add(a.interval)
			if a.denied {
				delete(s.pending, id)
				return "", false, "access_denied"
			}
			if early {
				return "", false, "slow_down"
			}
			if a.grantID == "" {
				return "", false, "authorization_pending"
			}
		} else {
			verifier := p.Get("code_verifier")
			if a.grantID == "" || p.Get("redirect_uri") != a.RedirectURI || !verifierPattern.MatchString(verifier) || subtle.ConstantTimeCompare([]byte(transport.GenerateCodeChallenge(verifier)), []byte(a.challenge)) != 1 {
				return "", false, "invalid_grant"
			}
		}
		delete(s.pending, id)
		return a.grantID, a.Offline, ""
	}
	return "", false, unknown
}

// token has no rate limit: its secrets are too long to guess, and behind a
// proxy, where all clients share one address, a limit would let a stranger stop
// everyone from renewing. A device that polls too fast is told to slow down.
func (s *Server) token(w http.ResponseWriter, r *http.Request, issuer string) {
	p := params(w, r)
	if p == nil {
		return
	}
	resource, _ := target(p.Get("resource"), issuer)
	if resource == "" {
		fail(w, 400, "invalid_target")
		return
	}
	if p.Get("client_id") == "" {
		fail(w, 400, "invalid_client")
		return
	}
	var pair tokens.OAuthTokens
	var err error
	switch p.Get("grant_type") {
	case codeGrant, deviceGrant:
		id, offline, problem := s.redeem(p, p.Get("grant_type") == deviceGrant)
		if problem != "" {
			fail(w, 400, problem)
			return
		}
		pair, err = s.store.ExchangeOAuth(r.Context(), id, offline)
	case refreshGrant:
		if p.Get("refresh_token") == "" {
			fail(w, 400, "invalid_request")
			return
		}
		// A client may repeat the granted scope but not add to it. The reply
		// always names the scope of the grant.
		if !validScope(p.Get("scope")) {
			fail(w, 400, "invalid_scope")
			return
		}
		write := slices.Contains(strings.Fields(p.Get("scope")), "mcp:write")
		pair, err = s.store.RefreshOAuth(r.Context(), p.Get("refresh_token"), p.Get("client_id"), resource, write)
	default:
		fail(w, 400, "unsupported_grant_type")
		return
	}
	if errors.Is(err, tokens.ErrUnauthorized) {
		fail(w, 400, "invalid_grant")
		return
	}
	if errors.Is(err, tokens.ErrForbidden) {
		fail(w, 400, "invalid_scope")
		return
	}
	if err != nil {
		fail(w, 503, "temporarily_unavailable")
		return
	}
	respond(w, 200, pair)
}

func (s *Server) grants(w http.ResponseWriter, r *http.Request) {
	private(w)
	if r.Method != "GET" {
		w.Header().Set("Allow", "GET")
		fail(w, 405, "invalid_request")
		return
	}
	list, err := s.store.OAuthGrants(r.Context())
	if err != nil {
		fail(w, 503, "Could not list grants.")
		return
	}
	respond(w, 200, map[string]any{"enabled": s.issuer(r) != "", "grants": list})
}
func (s *Server) revoke(w http.ResponseWriter, r *http.Request) {
	private(w)
	if r.Method != "DELETE" {
		w.Header().Set("Allow", "DELETE")
		fail(w, 405, "invalid_request")
		return
	}
	ok, err := s.store.RevokeOAuth(r.Context(), r.PathValue("id"))
	if err != nil {
		fail(w, 503, "Could not revoke grant.")
		return
	}
	if !ok {
		fail(w, 404, "Grant not found.")
		return
	}
	w.WriteHeader(204)
}
