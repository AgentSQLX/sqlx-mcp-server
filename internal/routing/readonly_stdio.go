package routing

import (
	"context"
	"slices"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"

	"github.com/AgentSQLX/sqlx-mcp-server/internal/version"
)

// ReadOnlyStdio exposes a private gateway with an optional instance selector.
// Only omission selects the configured default. HTTP and SSE still require
// explicit routing, and a misspelled ID never falls back to another database.
func (r *Router) ReadOnlyStdio(defaultID string) *mcpserver.MCPServer {
	s := mcpserver.NewMCPServer("sql-mcp-dsh", version.Number())
	hint := " Set instance to an ID from list_instances. Omit it for the default (" + defaultID + ")."
	s.AddTool(mcp.NewTool(toolListInstances, mcp.WithDescription(
		"List database IDs, names, dialects and notes. The default instance is "+defaultID+".")), r.listInstancesHandler)
	for _, tool := range unifiedTools() {
		switch tool.Name {
		case toolQuery, toolListObjects, toolDescribeObject:
		default:
			continue
		}
		tool.Description = baseDescriptions[tool.Name] + hint
		tool.InputSchema.Required = slices.DeleteFunc(tool.InputSchema.Required, func(key string) bool { return key == "instance" })
		tool.InputSchema.Properties["instance"] = map[string]any{"type": "string", "description": strings.TrimSpace(hint)}
		s.AddTool(tool, func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			if _, explicit := req.GetArguments()["instance"]; !explicit {
				return r.callInstance(ctx, defaultID, tool.Name, req.GetArguments())
			}
			return r.handleUnifiedTool(ctx, tool.Name, req)
		})
	}
	return s
}
