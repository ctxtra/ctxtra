package cli

import (
	"github.com/ctxtra/ctxtra/internal/resolve"
	"github.com/ctxtra/ctxtra/internal/tui"
)

// startData is the app's Start part of the snapshot.
func (b tuiBackend) startData(*resolve.Env) tui.StartData { return tui.StartData{} }
