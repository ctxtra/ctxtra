package tui

// MCPBackend is what MCP servers asks the backend for and does through it.
type MCPBackend interface{}

// MCPData is MCP servers' part of the snapshot.
type MCPData struct{}

// newMCP is MCP servers: approval and sign-in of each server.
func newMCP(*app) Screen { return placeholder{"MCP servers"} }

// mcpAttention is what needs the user on MCP servers.
func mcpAttention(*Snapshot) []Item { return nil }
