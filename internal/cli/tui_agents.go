package cli

import (
	"bytes"
	"context"
	"strings"

	"github.com/ctxtra/ctxtra/internal/agent"
	"github.com/ctxtra/ctxtra/internal/agent/registry"
	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/resolve"
	"github.com/ctxtra/ctxtra/internal/setup"
	"github.com/ctxtra/ctxtra/internal/state"
	"github.com/ctxtra/ctxtra/internal/tui"
)

// agentsData is the app's Agents part of the snapshot: the agents found on
// this machine, with their setup.
func (b tuiBackend) agentsData(*resolve.Env) tui.AgentsData {
	setups, readable, _ := state.LoadSetups()
	bin := running()
	// A config that can't be used is reported where it is read.
	mcp, _ := setup.LoadMCP()
	var d tui.AgentsData
	if bin != "" {
		d.Binary = tui.NewLine(paths.Tilde(bin))
	}
	for _, a := range registry.All() {
		if !a.Detect() {
			continue
		}
		known := setups.Known(a.Name(), a.ConfigPath())
		st := a.Status(bin, known)
		notices := a.Check(bin, known)
		ag := tui.Agent{Name: tui.NewLine(a.Name()), ID: a.Name()}
		if m, ok := a.(agent.MCPAgent); ok {
			host := m.MCP()
			ms := host.MCPStatus(bin, agent.MCPCheck{Known: setups.Known(setup.MCPKey(a.Name()), host.MCPPath()), Want: known, EnvPass: mcp.EnvPass})
			notices = append(notices, mcpNotices(a, bin, known, setups, mcp)...)
			switch {
			case !known:
				ag.MCP = tui.NewLine("—")
			case ms.OK:
				ag.MCP, ag.MCPOK = tui.NewLine("✓"), true
			default:
				ag.MCP = tui.NewLine("!")
			}
		}
		switch {
		case !known:
			ag.State = tui.AgentNotSetUp
			if readable && !setups.Seen(a.Name()) {
				ag.New, ag.Note = true, tui.NewLine("found since the last setup")
			}
		case len(notices) > 0:
			// Setup repairs what its checks find.
			ag.State, ag.Note = tui.AgentBroken, tui.NewLine(notices[0])
		default:
			ag.State = tui.AgentSetUp
			// Set up, but the agent doesn't run the hooks yet: Codex asks
			// to trust them.
			if r, ok := a.(agent.Retrust); ok && !st.OK {
				ag.Note = tui.NewLine(r.TrustNote())
			}
		}
		d.Agents = append(d.Agents, ag)
	}
	return d
}

// SetupAgent sets up the agent name with the code of ctxtra setup --agent
// NAME.
func (b tuiBackend) SetupAgent(_ context.Context, name string) (tui.Text, error) {
	var out bytes.Buffer
	code := setupHooks(IO{In: strings.NewReader(""), Out: &out, Err: &out}, setup.Options{Agents: []string{name}})
	return commandResult(out.String(), code)
}
