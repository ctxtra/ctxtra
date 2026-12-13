package cli

import (
	"github.com/ctxtra/ctxtra/internal/agent"
	"github.com/ctxtra/ctxtra/internal/agent/registry"
	"github.com/ctxtra/ctxtra/internal/resolve"
	"github.com/ctxtra/ctxtra/internal/tui"
)

// startData is the app's Start part of the snapshot: what the user does in
// an agent after its setup, for the agents that need a step.
func (b tuiBackend) startData(*resolve.Env) tui.StartData {
	d := tui.StartData{Notes: map[string]tui.Line{}}
	for _, a := range registry.All() {
		if n := startNote(a); n != "" {
			d.Notes[a.Name()] = tui.NewLine(n)
		}
	}
	return d
}

// startNote is the step the user takes in a after its setup, or "".
func startNote(a agent.Agent) string {
	// Codex, the one Retrust agent, asks in its /hooks review.
	if _, ok := a.(agent.Retrust); ok {
		return "trust the hook once in /hooks"
	}
	if p, ok := a.(interface {
		PluginOff() (notice, command string)
	}); ok {
		_, cmd := p.PluginOff()
		return "enable the plugin once: " + cmd
	}
	return ""
}
