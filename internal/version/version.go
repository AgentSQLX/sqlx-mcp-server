// Package version names the release a binary was built from.
package version

import (
	"runtime/debug"
	"strings"
)

// release is set by release builds, with
// -ldflags "-X github.com/AgentSQLX/sqlx-mcp-server/internal/version.release=v1.2.3".
var release string

// String returns the release, such as v1.2.3. A binary built in another way
// answers with the version that Go recorded for the module, or "dev".
func String() string {
	if release != "" {
		return release
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}

// Number is String without the leading "v", as MCP servers report it.
func Number() string { return strings.TrimPrefix(String(), "v") }
