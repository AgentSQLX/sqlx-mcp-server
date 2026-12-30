// Package oauth implements the public-client OAuth endpoints used by the MCP
// gateway. Browser decisions live behind the existing management API guard.
package oauth

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/AgentSQLX/sqlx-mcp-server/internal/tokens"
	mcpserver "github.com/mark3labs/mcp-go/server"
)

const (
	codeGrant    = "authorization_code"
	refreshGrant = "refresh_token"
	deviceGrant  = "urn:ietf:params:oauth:grant-type:device_code"
	defaultScope = "mcp:read offline_access"
	maxBody      = 16 << 10
	maxLimits    = 4096
)

var (
	fixedPath       = regexp.MustCompile(`^/db/([a-z0-9][a-z0-9_-]{0,63})/mcp$`)
	callbackPattern = regexp.MustCompile(`^(http://(?:127\.0\.0\.1|localhost|\[::1\]))(?::([1-9][0-9]{0,4}))?(/[a-zA-Z0-9_./~-]*)?$`)
)

// Only outstanding interactions live in memory. A restart cancels them; client
// registrations and completed grants survive in the existing token store.
type Server struct {
	origins []string // the canonical issuer first; none while OAuth is off
	store   *tokens.Manager
	now     func() time.Time
	mu      sync.Mutex
	pending map[string]*interaction
	limits  map[string]window
}

type window struct {
	until time.Time
	count int
}

// New takes the validated origins that name this server, or none when OAuth is
// off. Each one is an issuer of its own to the clients that use it.
func New(origins []string, m *tokens.Manager) *Server {
	m.EnableOAuth(origins...)
	return &Server{origins: origins, store: m, now: time.Now, pending: make(map[string]*interaction), limits: make(map[string]window)}
}

// issuer returns the origin a request was sent to, or "" when its Host is none
// of ours. The configured list decides; no Host or proxy header adds to it.
func (s *Server) issuer(r *http.Request) string {
	for _, o := range s.origins {
		if _, host, _ := strings.Cut(o, "://"); strings.EqualFold(r.Host, host) {
			return o
		}
	}
	return ""
}

// Register mounts the public protocol separately from protected administration.
func (s *Server) Register(public, admin *http.ServeMux) {
	admin.HandleFunc("/api/oauth/grants", s.grants)
	admin.HandleFunc("/api/oauth/grants/{id}", s.revoke)
	if len(s.origins) == 0 {
		// Clients try to register without discovery too, and show the reply.
		public.HandleFunc("/register", func(w http.ResponseWriter, _ *http.Request) {
			private(w)
			fail(w, 404, "invalid_request", "OAuth is off on this server. Set OAUTH_ISSUER on the server, or use an MCP access token.")
		})
		return
	}
	public.HandleFunc("/.well-known/oauth-authorization-server", s.endpoint("GET", s.discovery))
	public.HandleFunc(mcpserver.WellKnownProtectedResourcePath, s.endpoint("GET", s.metadata))
	public.HandleFunc(mcpserver.WellKnownProtectedResourcePath+"/{path...}", s.endpoint("GET", s.metadata))
	public.HandleFunc("/register", s.endpoint("POST", s.register))
	public.HandleFunc("/authorize", s.endpoint("GET", s.authorize))
	public.HandleFunc("/device_authorization", s.endpoint("POST", s.device))
	public.HandleFunc("/token", s.endpoint("POST", s.token))
	admin.HandleFunc("/api/oauth/pending", s.endpoint("POST", s.review))
	admin.HandleFunc("/api/oauth/decision", s.endpoint("POST", s.decide))
}

func (s *Server) endpoint(method string, fn func(w http.ResponseWriter, r *http.Request, issuer string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		private(w)
		issuer := s.issuer(r)
		if issuer == "" {
			// The issuer is public; naming it is what a misconfigured client needs.
			fail(w, 403, "invalid_request", "Use the address "+s.origins[0])
			return
		}
		if method == "POST" {
			// A native client need not send Origin. A browser can approve only from
			// the configured issuer, never from an unrelated page.
			source := r.Header.Get("Origin")
			if (source != "" || strings.HasPrefix(r.URL.Path, "/api/")) && source != issuer {
				fail(w, 403, "invalid_request")
				return
			}
		}
		if r.Method != method && !(method == "GET" && r.Method == "OPTIONS" && strings.HasPrefix(r.URL.Path, mcpserver.WellKnownProtectedResourcePath)) {
			w.Header().Set("Allow", method)
			fail(w, 405, "invalid_request")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		fn(w, r, issuer)
	}
}

func private(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Pragma", "no-cache")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "frame-ancestors 'none'")
	h.Set("X-Frame-Options", "DENY")
}

func respond(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, status int, code string, description ...string) {
	reply := map[string]string{"error": code}
	if len(description) > 0 {
		reply["error_description"] = description[0]
	}
	respond(w, status, reply)
}

func (s *Server) discovery(w http.ResponseWriter, _ *http.Request, issuer string) {
	respond(w, 200, map[string]any{"issuer": issuer, "registration_endpoint": issuer + "/register", "authorization_endpoint": issuer + "/authorize", "token_endpoint": issuer + "/token", "device_authorization_endpoint": issuer + "/device_authorization", "response_types_supported": []string{"code"}, "grant_types_supported": []string{codeGrant, refreshGrant, deviceGrant}, "token_endpoint_auth_methods_supported": []string{"none"}, "code_challenge_methods_supported": []string{"S256"}, "scopes_supported": []string{"mcp:read", "mcp:write", "offline_access"}, "authorization_response_iss_parameter_supported": true})
}

func validPath(p string) bool { return p == "/mcp" || fixedPath.MatchString(p) }
func (s *Server) metadata(w http.ResponseWriter, r *http.Request, issuer string) {
	p := strings.TrimPrefix(r.URL.EscapedPath(), mcpserver.WellKnownProtectedResourcePath)
	if p == "" {
		p = "/mcp"
	}
	if !validPath(p) {
		http.NotFound(w, r)
		return
	}
	mcpserver.NewProtectedResourceMetadataHandler(mcpserver.ProtectedResourceMetadataConfig{Resource: issuer + p, AuthorizationServers: []string{issuer}, BearerMethodsSupported: []string{"header"}, ScopesSupported: []string{"mcp:read", "mcp:write", "offline_access"}}).ServeHTTP(w, r)
}

// Challenge is the WWW-Authenticate header for an MCP endpoint that OAuth
// covers, and "" for every other route.
func (s *Server) Challenge(r *http.Request, invalid bool) string {
	p := r.URL.EscapedPath()
	if len(s.origins) == 0 || !validPath(p) {
		return ""
	}
	issuer := s.issuer(r)
	if issuer == "" {
		issuer = s.origins[0]
	}
	h := `Bearer realm="sql-mcp", resource_metadata="` + issuer + mcpserver.ProtectedResourceMetadataPath(issuer+p) + `", scope="` + defaultScope + `"`
	if invalid {
		h += `, error="invalid_token"`
	}
	return h
}

// Limit both short-code guesses and requests that allocate server state. Do not
// use client-supplied forwarding headers for the caller's identity.
func (s *Server) allow(w http.ResponseWriter, r *http.Request, limit int) bool {
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	key := ip + ":" + r.URL.Path
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	win, known := s.limits[key]
	if !now.Before(win.until) {
		win = window{until: now.Add(time.Minute)}
	}
	if win.count >= limit {
		w.Header().Set("Retry-After", "60")
		fail(w, 429, "temporarily_unavailable", "Too many requests. Try again in a minute.")
		return false
	}
	// A full table forgets some entry rather than refuse every new address,
	// which would let whoever has many addresses lock everyone else out.
	if !known && len(s.limits) >= maxLimits {
		for k := range s.limits {
			delete(s.limits, k)
			break
		}
	}
	win.count++
	s.limits[key] = win
	return true
}

func readJSON(w http.ResponseWriter, r *http.Request, v any, strict bool) bool {
	mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mt != "application/json" {
		fail(w, 415, "invalid_request")
		return false
	}
	dec := json.NewDecoder(r.Body)
	if strict {
		dec.DisallowUnknownFields()
	}
	if dec.Decode(v) != nil || dec.Decode(new(any)) != io.EOF {
		fail(w, 400, "invalid_request")
		return false
	}
	return true
}

func params(w http.ResponseWriter, r *http.Request) url.Values {
	raw := r.URL.RawQuery
	if r.Method == "POST" {
		mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if mt != "application/x-www-form-urlencoded" {
			fail(w, 415, "invalid_request")
			return nil
		}
		body, err := io.ReadAll(r.Body)
		if err != nil || raw != "" {
			fail(w, 400, "invalid_request")
			return nil
		}
		raw = string(body)
	}
	p, err := url.ParseQuery(raw)
	if err != nil || len(raw) > maxBody || p.Has("client_secret") || p.Has("client_assertion") || r.Header.Get("Authorization") != "" {
		fail(w, 400, "invalid_request")
		return nil
	}
	for _, values := range p {
		if len(values) != 1 || !utf8.ValidString(values[0]) || strings.IndexFunc(values[0], unicode.IsControl) >= 0 {
			fail(w, 400, "invalid_request")
			return nil
		}
	}
	return p
}

type client struct {
	ID        string   `json:"client_id"`
	Name      string   `json:"client_name"`
	Redirects []string `json:"redirect_uris"`
	Grants    []string `json:"grant_types"`
	Responses []string `json:"response_types,omitempty"`
	Auth      string   `json:"token_endpoint_auth_method"`
	Scope     string   `json:"scope,omitempty"`
	Issued    int64    `json:"client_id_issued_at"`
}

// loopbackCallback accepts a callback on the client's own machine. It returns
// the address without the port, "" for any other callback, and the port or "".
func loopbackCallback(raw string) (address, port string) {
	m := callbackPattern.FindStringSubmatch(raw)
	if m == nil {
		return "", ""
	}
	if n, _ := strconv.Atoi(m[2]); n > 65535 || (m[3] != "" && path.Clean(m[3]) != m[3]) {
		return "", ""
	}
	return m[1] + m[3], m[2]
}

// mayReturnTo reports whether an authorization code may be sent to raw. A
// native client learns its port when it starts to listen, so any port of a
// registered loopback address will do (RFC 8252, section 7.3).
func (c *client) mayReturnTo(raw string) bool {
	address, port := loopbackCallback(raw)
	return port != "" && slices.ContainsFunc(c.Redirects, func(registered string) bool {
		allowed, _ := loopbackCallback(registered)
		return allowed == address
	})
}

func validScope(scope string) bool {
	for _, part := range strings.Fields(scope) {
		switch part {
		case "mcp:read", "mcp:write", "offline_access":
		default:
			return false
		}
	}
	return true
}

func (s *Server) register(w http.ResponseWriter, r *http.Request, _ string) {
	if !s.allow(w, r, 30) {
		return
	}
	var c client
	// Ignore unknown client metadata. Never fetch or display supplied links or logos.
	if !readJSON(w, r, &c, false) {
		return
	}
	if c.Auth == "" {
		c.Auth = "none"
	}
	if c.Grants == nil {
		c.Grants = []string{codeGrant}
	}
	if c.Auth != "none" || len(c.Name) > 128 || strings.IndexFunc(c.Name, unicode.IsControl) >= 0 || !validScope(c.Scope) || len(c.Redirects) > 16 || len(c.Grants) > 3 || (len(c.Responses) > 0 && !slices.Equal(c.Responses, []string{"code"})) {
		fail(w, 400, "invalid_client_metadata")
		return
	}
	for _, g := range c.Grants {
		if g != codeGrant && g != deviceGrant && g != refreshGrant {
			fail(w, 400, "invalid_client_metadata")
			return
		}
	}
	if !slices.Contains(c.Grants, deviceGrant) && !slices.Contains(c.Grants, codeGrant) {
		fail(w, 400, "invalid_client_metadata")
		return
	}
	// The server may drop metadata it does not accept; the reply lists what is
	// left (RFC 7591). Some editors offer a hosted callback next to loopback
	// ones, but a code never leaves the client's own machine.
	c.Redirects = slices.DeleteFunc(append([]string{}, c.Redirects...), func(uri string) bool {
		address, _ := loopbackCallback(uri)
		return address == ""
	})
	if slices.Contains(c.Grants, codeGrant) {
		if len(c.Redirects) == 0 {
			fail(w, 400, "invalid_redirect_uri", "A loopback http callback is required.")
			return
		}
		c.Responses = []string{"code"}
	}
	c.ID = rand.Text()
	c.Issued = s.now().Unix()
	if c.Name == "" {
		c.Name = "MCP client"
	}
	data, _ := json.Marshal(c)
	if err := s.store.SaveOAuthClient(r.Context(), c.ID, data); err != nil {
		fail(w, 503, "temporarily_unavailable")
		return
	}
	respond(w, 201, c)
}

func (s *Server) loadClient(w http.ResponseWriter, r *http.Request, id, grant string) *client {
	data, err := s.store.OAuthClient(r.Context(), id)
	var c client
	if errors.Is(err, tokens.ErrUnauthorized) {
		fail(w, 400, "invalid_client")
		return nil
	}
	if err != nil || json.Unmarshal(data, &c) != nil {
		fail(w, 503, "temporarily_unavailable")
		return nil
	}
	if !slices.Contains(c.Grants, grant) {
		fail(w, 400, "unauthorized_client")
		return nil
	}
	return &c
}
