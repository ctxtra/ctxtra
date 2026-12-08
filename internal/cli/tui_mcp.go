package cli

import (
	"github.com/ctxtra/ctxtra/internal/resolve"
	"github.com/ctxtra/ctxtra/internal/tui"
)

// mcpData is the app's MCP part of the snapshot.
func (b tuiBackend) mcpData(*resolve.Env) tui.MCPData { return tui.MCPData{} }
