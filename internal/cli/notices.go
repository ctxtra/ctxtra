package cli

import (
	"fmt"
	"io"
	"slices"

	"github.com/ctxtra/ctxtra/internal/agent"
	"github.com/ctxtra/ctxtra/internal/agent/registry"
	"github.com/ctxtra/ctxtra/internal/fsutil"
	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/setup"
	"github.com/ctxtra/ctxtra/internal/state"
	"github.com/ctxtra/ctxtra/internal/term"
)

// running is this binary, "" when it can't be compared; a variable for
// tests.
var running = setup.Running

// setupNotices tells, a line for each cause, what the user should do about the
// agents' setups (agent.Agent.Check) and about agents found since the last
// setup, once each. It writes nothing but that record in setup.json, and
// never fails the command.
func setupNotices(w io.Writer) {
	setups, ok, err := state.LoadSetups()
	if err != nil {
		fmt.Fprintf(w, "%s is unreadable: notices about new or removed setups are off until the next ctxtra setup\n",
			paths.Tilde(state.SetupsPath()))
	}
	bin := running()
	// A config that can't be used is reported where it is read.
	mcp, _ := setup.LoadMCP()
	var found []string
	var lines []string
	shared := map[string][]agent.Agent{}
	add := func(a agent.Agent, notice string) {
		cause, ok := agent.SharedCause(notice)
		if !ok {
			lines = append(lines, a.Name()+": "+notice)
			return
		}
		if shared[cause] == nil {
			lines = append(lines, cause)
		}
		if !slices.Contains(shared[cause], a) {
			shared[cause] = append(shared[cause], a)
		}
	}
	for _, a := range registry.All() {
		known := setups.Known(a.Name(), a.ConfigPath())
		for _, n := range a.Check(bin, known) {
			add(a, n)
		}
		// Only for agents that ctxtra set up: setup adds the entry with the
		// hooks.
		for _, n := range mcpNotices(a, bin, known, setups, mcp) {
			add(a, n)
		}
		if ok && !setups.Seen(a.Name()) && a.Detect() {
			lines = append(lines, fmt.Sprintf("%s: found since the last ctxtra setup; to add ctxtra to it, %s%s", a.Name(), agent.Repair(a.Name()), trustNote(a)))
			found = append(found, a.Name())
		}
	}
	for _, l := range lines {
		if agents := shared[l]; agents != nil {
			l = sharedNotice(l, agents)
		}
		term.Fprintf(w, term.Yellow, "%s\n", l)
	}
	if len(found) > 0 {
		remember(found)
	}
}

// sharedNotice is the notice about a cause that the setups of agents share,
// with one command that repairs them all.
func sharedNotice(cause string, agents []agent.Agent) string {
	var names []string
	command, trust := "run ctxtra setup", ""
	for _, a := range agents {
		names = append(names, a.Name())
		command += " --agent " + a.Name()
		if r, ok := a.(agent.Retrust); ok {
			trust = " (" + r.TrustNote() + " again)"
		}
	}
	runs := " run "
	if len(names) == 1 {
		runs = " runs "
	}
	return and(names) + runs + cause + command + trust
}

// remember adds the agents to detected in setup.json, so their notice shows
// once. It doesn't wait for a setup that runs, and gives up without a word
// when it can't write: the notice then shows again.
func remember(agents []string) {
	unlock, err := fsutil.LockTimeout(state.SetupsLock(), 0)
	if err != nil {
		return
	}
	defer unlock()
	// Read again under the lock: a setup may have written it since.
	setups, ok, err := state.LoadSetups()
	if !ok || err != nil {
		return
	}
	for _, a := range agents {
		setups.Detect(a)
	}
	_ = state.WriteSetups(setups)
}

// trustNote is what a notice adds when its command changes the hooks of
// an agent that asks to trust them.
func trustNote(a agent.Agent) string {
	if r, ok := a.(agent.Retrust); ok {
		return " (" + r.TrustNote() + ")"
	}
	return ""
}

// mcpNotices are the notices about an agent's MCP entry.
// An agent that isn't set up gets none: the notice about it says
// to run setup already.
func mcpNotices(a agent.Agent, bin string, known bool, setups state.Setups, mcp setup.MCPConfig) []string {
	m, ok := a.(agent.MCPAgent)
	if !ok {
		return nil
	}
	host := m.MCP()
	check := agent.MCPCheck{Known: setups.Known(setup.MCPKey(a.Name()), host.MCPPath()), Want: known, EnvPass: mcp.EnvPass}
	return host.CheckMCP(bin, check)
}
