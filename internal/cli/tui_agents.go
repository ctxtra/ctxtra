package cli

import (
	"bytes"
	"context"
	"errors"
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
		off := ""
		if h.known {
			off = pluginOff(a, h.notices)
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
			ag.State, ag.Note, ag.Repair = tui.AgentBroken, tui.NewLine(withoutCommand(h.notices[0])), h.repairable()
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

// pluginOff is the command that enables ctxtra's plugin in a, when the only
// thing a's checks found, notices, is that the plugin isn't enabled: only
// the user enables it. "" otherwise: setup repairs the rest first.
func pluginOff(a agent.Agent, notices []string) string {
	p, ok := a.(interface {
		PluginOff() (notice, command string)
	})
	if !ok {
		return ""
	}
	if n, cmd := p.PluginOff(); len(notices) == 1 && notices[0] == n {
		return cmd
	}
	return ""
}

// SetupAgent sets up the agent name with the code of ctxtra setup --agent
// NAME.
func (b tuiBackend) SetupAgent(_ context.Context, name string) (tui.Text, error) {
	var out bytes.Buffer
	code := setupHooks(IO{In: strings.NewReader(""), Out: &out, Err: &out}, setup.Options{Agents: []string{name}})
	text, err := commandResult(out.String(), code)
	if err != nil {
		// The row names the agent: the command's name adds nothing.
		err = errors.New(strings.TrimPrefix(err.Error(), "ctxtra setup: "))
	}
	return text, err
}
