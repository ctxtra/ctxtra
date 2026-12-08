package cli

import (
	"github.com/ctxtra/ctxtra/internal/resolve"
	"github.com/ctxtra/ctxtra/internal/tui"
)

// sourcesData is the app's Sources part of the snapshot.
func (b tuiBackend) sourcesData(*resolve.Env) tui.SourcesData { return tui.SourcesData{} }
