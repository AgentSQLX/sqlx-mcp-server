package config

import (
	"net"
	"slices"
	"strings"
	"testing"
)

func TestOAuthOrigins(t *testing.T) {
	loop := &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 51333}
	loop6 := &net.TCPAddr{IP: net.ParseIP("::1"), Port: 51333}
	loop80 := &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 80}
	wide := &net.TCPAddr{IP: net.IPv4zero, Port: 8088}
	for _, item := range []struct {
		setting string
		bind    net.Addr
		want    []string
	}{
		// A client compares its own address with the issuer as text, so both
		// usual names of this machine are listed, with the exact port.
		{"", loop, []string{"http://127.0.0.1:51333", "http://localhost:51333"}},
		{"", loop6, []string{"http://[::1]:51333", "http://localhost:51333", "http://127.0.0.1:51333"}},
		{"", loop80, []string{"http://127.0.0.1", "http://localhost"}},
		{"http://localhost:8088", wide, []string{"http://localhost:8088", "http://127.0.0.1:8088"}},
		{"http://[::1]:8088", wide, []string{"http://[::1]:8088", "http://localhost:8088", "http://127.0.0.1:8088"}},
		// Any other bind can have many names. None is guessed.
		{"", wide, nil},
		{"", &net.UnixAddr{Name: "socket", Net: "unix"}, nil},
		{"off", loop, nil},
		{"https://DB.example:443/", wide, []string{"https://db.example"}},
		{"https://db.example:9443", loop, []string{"https://db.example:9443"}},
	} {
		c, err := ParseArgs([]string{"serve"}, map[string]string{"OAUTH_ISSUER": item.setting})
		if err != nil {
			t.Fatal(err)
		}
		if got := c.OAuthOrigins(item.bind); !slices.Equal(got, item.want) {
			t.Errorf("%q on %v: origins = %q, want %q", item.setting, item.bind, got, item.want)
		}
	}
}

func TestOAuthIssuerIsValidated(t *testing.T) {
	for _, bad := range []string{"http://external.test", "http://127.0.0.1.evil", "http://localhost:0", "https://user:password@host", "https://example.com/path", "https://example.com?token=test", "https://example.com/#fragment", "https://example.com:99999", "https://bad_host:invalid", "none", "http://127.1", "https://foo:"} {
		if _, err := ParseArgs([]string{"serve", "--oauth-issuer", bad}, nil); err == nil || strings.Contains(err.Error(), bad) {
			t.Errorf("invalid issuer must be rejected without echoing its value: %s", bad)
		}
	}
	if _, err := ParseArgs([]string{"stdio", "--dsn", "sqlite://:memory:"}, map[string]string{"OAUTH_ISSUER": "bad"}); err != nil {
		t.Fatal(err)
	}
}

// OAuth needs the public Host forwarded. On a loopback listener the MCP routes
// would then refuse every call after a login that worked.
func TestIssuerHostIsAllowed(t *testing.T) {
	const public = "https://mcp.example.com:8443"
	for _, item := range []struct {
		issuer, listen, allowed string
		want                    []string
	}{
		{public, "", "", []string{"mcp.example.com:8443"}},
		{public, "localhost:9000", "", []string{"mcp.example.com:8443"}},
		{public, "127.0.0.1:0", "other.example", []string{"other.example", "mcp.example.com:8443"}},
		{public, ":8088", "other.example", []string{"other.example", "mcp.example.com:8443"}},
		{public, "", "mcp.example.com:8443", []string{"mcp.example.com:8443"}},
		// An empty list means no check on other addresses. It must stay empty,
		// or clients that use the container's or LAN address are locked out.
		{public, ":8088", "", nil},
		{public, "0.0.0.0:8088", "", nil},
		{"http://localhost:8088", "", "", nil}, // loopback names always pass
		{"off", "", "", nil},
		{"", "", "other.example", []string{"other.example"}},
	} {
		env := map[string]string{"OAUTH_ISSUER": item.issuer, "LISTEN": item.listen, "ALLOWED_HOSTS": item.allowed}
		c, err := ParseArgs([]string{"serve"}, env)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(c.AllowedHosts, item.want) {
			t.Errorf("%v: allowed hosts %q, want %q", env, c.AllowedHosts, item.want)
		}
	}
}
