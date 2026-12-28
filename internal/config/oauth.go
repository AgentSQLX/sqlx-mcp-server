package config

import (
	"errors"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strings"
)

// OAuthOrigins returns the origins under which this server is its own OAuth
// issuer, the canonical one first, or none when OAuth is off. They never come
// from a request or a proxy header. A wildcard bind may have many public
// names, so it needs an explicit OAUTH_ISSUER.
//
// Clients compare the address they were given with the issuer as text. On
// loopback both usual names of this machine are therefore listed: whoever
// configures localhost must not fail because the server listens on 127.0.0.1.
func (c *AppConfig) OAuthOrigins(listener net.Addr) []string {
	origin := c.OAuthIssuer
	if origin == "" {
		if a, ok := listener.(*net.TCPAddr); ok && a.IP.IsLoopback() {
			// Drops the default port, as clients do in the Host header.
			origin, _ = parseOAuthIssuer("http://" + a.String())
		}
	}
	if origin == "" || origin == "off" {
		return nil
	}
	origins := []string{origin}
	if u, err := url.Parse(origin); err == nil && isLoopbackName(u.Hostname()) {
		for _, name := range []string{"localhost", "127.0.0.1"} {
			alias := u.Scheme + "://" + name
			if port := u.Port(); port != "" {
				alias += ":" + port
			}
			if !slices.Contains(origins, alias) {
				origins = append(origins, alias)
			}
		}
	}
	return origins
}

func isLoopbackName(host string) bool {
	addr, _ := netip.ParseAddr(host)
	return host == "localhost" || addr.IsLoopback()
}

func parseOAuthIssuer(raw string) (string, error) {
	if raw == "" || raw == "off" {
		return raw, nil
	}
	invalid := errors.New("OAUTH_ISSUER must be an HTTPS origin, a loopback HTTP origin, or off")
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || !validAllowedHost(u.Host) || u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || strings.Contains(raw, "#") || (u.EscapedPath() != "" && u.EscapedPath() != "/") {
		return "", invalid
	}
	host := strings.ToLower(u.Hostname())
	if u.Scheme != "https" && (u.Scheme != "http" || !isLoopbackName(host)) {
		return "", invalid
	}
	port := u.Port()
	if (u.Scheme == "https" && port == "443") || (u.Scheme == "http" && port == "80") {
		port = ""
	}
	if port != "" {
		host = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return u.Scheme + "://" + host, nil
}

// allowIssuer adds the issuer's host to the Host header values the MCP routes
// accept. OAuth works only when a proxy forwards the public Host, and on a
// loopback listener that Host must be listed. On other addresses an empty list
// means that no Host is checked, so it stays empty.
func allowIssuer(hosts []string, issuer, listen string) []string {
	u, err := url.Parse(issuer)
	if err != nil || u.Host == "" || isLoopbackName(u.Hostname()) || slices.Contains(hosts, u.Host) {
		return hosts
	}
	name, _, _ := net.SplitHostPort(listen)
	if len(hosts) == 0 && !isLoopbackName(strings.ToLower(name)) {
		return hosts
	}
	return append(hosts, u.Host)
}
