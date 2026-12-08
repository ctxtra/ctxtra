package cli

import (
	"github.com/ctxtra/ctxtra/internal/resolve"
	"github.com/ctxtra/ctxtra/internal/tui"
)

// agentsData is the app's Agents part of the snapshot.
func (b tuiBackend) agentsData(*resolve.Env) tui.AgentsData { return tui.AgentsData{} }
