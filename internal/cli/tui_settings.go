package cli

import (
	"github.com/ctxtra/ctxtra/internal/resolve"
	"github.com/ctxtra/ctxtra/internal/tui"
)

// settingsData is the app's Settings part of the snapshot.
func (b tuiBackend) settingsData(*resolve.Env) tui.SettingsData { return tui.SettingsData{} }
