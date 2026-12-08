package cli

import (
	"bytes"
	"context"
	"strings"

	"github.com/ctxtra/ctxtra/internal/agent"
	"github.com/ctxtra/ctxtra/internal/agent/registry"
	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/setup"
	"github.com/ctxtra/ctxtra/internal/tui"
)

// agentsData is the agents found on this machine, with their setup as
// doctor's report found it, for Agents.
func agentsData(rep *doctorReport) tui.AgentsData {
	var d tui.AgentsData
	if bin := running(); bin != "" {
		d.Binary = tui.NewLine(paths.Tilde(bin))
	}
	for _, h := range rep.hooks {
		a, ok := registry.Get(h.Agent)
		if !ok || !a.Detect() {
			continue
		}
		ag := tui.Agent{Name: tui.NewLine(h.Agent), ID: h.Agent}
		if h.mcp {
			switch {
			case !h.known:
				ag.MCP = tui.NewLine("—")
			case h.mcpOK:
				ag.MCP, ag.MCPOK = tui.NewLine("✓"), true
			default:
				ag.MCP = tui.NewLine("!")
			}
		}
		// A plugin that only the user enables matters once setup has nothing
		// to repair.
		off := ""
		if h.known && !h.repairable() {
			off = pluginOff(a)
		}
		switch {
		case !h.known && rep.setupsErr != nil:
			ag.State, ag.Note = tui.AgentUnknown, tui.NewLine("setup.json can't be read: see Doctor")
		case !h.known:
			ag.State = tui.AgentNotSetUp
			if rep.readable && !rep.records.Seen(h.Agent) {
				ag.New, ag.Note = true, tui.NewLine("found since the last setup")
			}
		case off != "":
			ag.State, ag.Note = tui.AgentPluginOff, tui.NewLine("enable ctxtra's plugin: run "+off)
		case len(h.notices) > 0:
			// Setup repairs what its checks find.
			ag.State, ag.Note = tui.AgentBroken, tui.NewLine(h.notices[0])
		default:
			ag.State = tui.AgentSetUp
			// Set up, but the agent doesn't run the hooks yet: Codex asks
			// to trust them.
			if r, ok := a.(agent.Retrust); ok && !h.OK {
				ag.Note = tui.NewLine(r.TrustNote())
			}
		}
		d.Agents = append(d.Agents, ag)
	}
	return d
}

// pluginOff is the command that enables ctxtra's plugin in a, when a has one
// that only the user enables and it is off; "" otherwise.
func pluginOff(a agent.Agent) string {
	p, ok := a.(interface{ PluginOff() (bool, string) })
	if !ok {
		return ""
	}
	if off, cmd := p.PluginOff(); off {
		return cmd
	}
	return ""
}

// SetupAgent sets up the agent name with the code of ctxtra setup --agent
// NAME.
func (b tuiBackend) SetupAgent(_ context.Context, name string) (tui.Text, error) {
	var out bytes.Buffer
	code := setupHooks(IO{In: strings.NewReader(""), Out: &out, Err: &out}, setup.Options{Agents: []string{name}})
	return commandResult(out.String(), code)
}
