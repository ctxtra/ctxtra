package cli

import (
	"github.com/ctxtra/ctxtra/internal/resolve"
	"github.com/ctxtra/ctxtra/internal/tui"
)

// aboutData is the app's About part of the snapshot.
func (b tuiBackend) aboutData(*resolve.Env) tui.AboutData { return tui.AboutData{} }
