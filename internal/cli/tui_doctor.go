package cli

import (
	"github.com/ctxtra/ctxtra/internal/resolve"
	"github.com/ctxtra/ctxtra/internal/tui"
)

// doctorData is the app's Doctor part of the snapshot.
func (b tuiBackend) doctorData(*resolve.Env) tui.DoctorData { return tui.DoctorData{} }
