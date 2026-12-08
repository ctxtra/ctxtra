package cli

import (
	"github.com/ctxtra/ctxtra/internal/resolve"
	"github.com/ctxtra/ctxtra/internal/tui"
)

// profilesData is the app's Profiles part of the snapshot.
func (b tuiBackend) profilesData(*resolve.Env) tui.ProfilesData { return tui.ProfilesData{} }
