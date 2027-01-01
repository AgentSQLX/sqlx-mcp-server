package routing

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"

	"github.com/AgentSQLX/sqlx-mcp-server/internal/version"
)

// ErrInstanceReadOnly is safe to report without exposing any driver details.
var ErrInstanceReadOnly = errors.New("execute is disabled for this read-only MCP instance")

// DSHStdio binds discovery and dispatch to one immutable catalog snapshot.
// writable contains only IDs allowed to use execute. The database may still
// deny any operation. HTTP and SSE retain their own authorization policies.
func (r *Router) DSHStdio(defaultID string, writable map[string]bool) *mcpserver.MCPServer {
	s := mcpserver.NewMCPServer("sql-mcp-dsh", version.Number())
	hint := " Set instance to an ID from list_instances. Omit it for the default (" + defaultID + ")."
	s.AddTool(mcp.NewTool(toolListInstances, mcp.WithDescription(
		"List database IDs, names, dialects, notes and MCP read_only flags. The default instance is "+defaultID+".")),
		func(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return r.listInstances(ctx, writable)
		})
	for _, tool := range unifiedTools() {
		tool.Description = baseDescriptions[tool.Name] + hint
		switch tool.Name {
		case toolQuery, toolListObjects, toolDescribeObject:
		case toolExecute:
			if len(writable) == 0 {
				continue
			}
			tool.Description += " Only available when read_only is false. Database permissions still apply."
		default:
			continue
		}
		tool.InputSchema.Required = slices.DeleteFunc(tool.InputSchema.Required, func(key string) bool { return key == "instance" })
		tool.InputSchema.Properties["instance"] = map[string]any{"type": "string", "description": strings.TrimSpace(hint)}
		s.AddTool(tool, func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			args := req.GetArguments()
			id := defaultID
			if raw, explicit := args["instance"]; explicit {
				value, ok := raw.(string)
				id = strings.TrimSpace(value)
				if !ok || id == "" {
					return toolError("invalid instance ID"), nil
				}
			}
			// Check the exact ID being forwarded, including the implicit default.
			if tool.Name == toolExecute && !writable[id] {
				return nil, ErrInstanceReadOnly
			}
			return r.callInstance(ctx, id, tool.Name, withoutInstance(args))
		})
	}
	return s
}
