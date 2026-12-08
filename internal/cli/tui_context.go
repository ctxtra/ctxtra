package cli

import (
	"github.com/ctxtra/ctxtra/internal/resolve"
	"github.com/ctxtra/ctxtra/internal/tui"
)

// contextData is the app's Context part of the snapshot.
func (b tuiBackend) contextData(*resolve.Env) tui.ContextData { return tui.ContextData{} }
