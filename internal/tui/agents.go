package tui

import (
	"context"
	"fmt"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/ctxtra/ctxtra/internal/tui/theme"
)

// AgentsBackend sets up agents, for Settings.
type AgentsBackend interface {
	// SetupAgent sets up the agent name, or repairs its setup, as ctxtra
	// setup --agent NAME does, and returns what setup says.
	SetupAgent(ctx context.Context, name string) (Text, error)
}

// AgentsData is the agents found on this machine, for Settings.
type AgentsData struct {
	Agents []Agent
}

// AgentState is an agent's setup.
type AgentState int

const (
	AgentNotSetUp AgentState = iota
	AgentSetUp
	// AgentBroken is set up, but its setup can't work as it is.
	AgentBroken
	// AgentUnknown: the record of setups can't be read.
	AgentUnknown
	// AgentPluginOff is set up, but the agent doesn't enable ctxtra's
	// plugin: only the user enables it, in the agent. Setup doesn't help.
	AgentPluginOff
)

// Agent is an agent found on this machine.
type Agent struct {
	Name Line
	// ID is the agent's name as the backend takes it.
	ID    string
	State AgentState
	// MCP is the state of ctxtra's MCP entry in the agent; empty for an
	// agent without one.
	MCP   Line
	MCPOK bool
	// Note is a note for the user, such as that Codex asks to trust the
	// hooks once.
	Note Line
	// New is set for an agent found since the last setup.
	New bool
	// Repair is set when setup repairs what the note says is wrong.
	Repair bool
}

// note is a's note, with the key that repairs its setup.
func (a Agent) note() string {
	n := a.Note.String()
	if a.Repair && n != "" {
		n += "; press enter to set it up again"
	}
	return n
}

// agentsAttention are the agents found since the last setup that aren't
// set up, for Settings' count.
func agentsAttention(s *Snapshot) []Item {
	var out []Item
	for _, a := range s.Agents.Agents {
		if a.New && a.State == AgentNotSetUp {
			out = append(out, Item{Screen: Settings, Title: NewLine("Set up " + a.Name.String())})
		}
	}
	return out
}

var keySetup = key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "set up"))

// agentsPart is the Agents section of Settings: the agents on this machine
// and their setup. Settings keeps the selection.
type agentsPart struct {
	app  *app
	data AgentsData
	// busy is the agent being set up, "" for none.
	busy string
	// errs are the errors of the last setup of each agent, until the next.
	errs map[string]error
	// outs are what the last setup of each agent said when it worked, such
	// as that Codex asks to review the changed hooks.
	outs map[string]Text
}

func newAgentsPart(a *app) *agentsPart {
	return &agentsPart{app: a, errs: map[string]error{}, outs: map[string]Text{}}
}

// setupDoneMsg is the result of setting up an agent.
type setupDoneMsg struct {
	id  string
	out Text
	err error
}

func (s *agentsPart) keys(i int) []key.Binding {
	if s.data.Agents[i].State == AgentPluginOff {
		return []key.Binding{keyMove}
	}
	return []key.Binding{keyMove, keySetup}
}

// summary says how many of the agents are set up.
func (s *agentsPart) summary() string {
	set := 0
	for _, a := range s.data.Agents {
		if a.State == AgentSetUp || a.State == AgentBroken || a.State == AgentPluginOff {
			set++
		}
	}
	return fmt.Sprintf("%d of %d found here set up", set, len(s.data.Agents))
}

// done takes the result of a setup.
func (s *agentsPart) done(msg setupDoneMsg) tea.Cmd {
	s.busy = ""
	if msg.err != nil {
		s.errs[msg.id] = msg.err
	} else {
		s.outs[msg.id] = msg.out
	}
	return reload
}

// setUp sets up agent i, unless a setup runs.
func (s *agentsPart) setUp(i int) tea.Cmd {
	a := s.data.Agents[i]
	if s.busy != "" || a.State == AgentPluginOff {
		return nil
	}
	s.busy = a.ID
	delete(s.errs, a.ID)
	delete(s.outs, a.ID)
	b, ctx := s.app.backend, s.app.ctx
	return s.app.write("setting up "+a.Name.String(), func() tea.Msg {
		out, err := b.SetupAgent(ctx, a.ID)
		return setupDoneMsg{a.ID, out, err}
	})
}

// table is the agents' table, with agent sel marked; sel below 0 marks
// none.
func (s *agentsPart) table(p theme.Palette, w, sel int) []string {
	if len(s.data.Agents) == 0 {
		return []string{theme.Row(w, p.Bg, theme.Paint("  ctxtra finds no agents on this machine.", p.Dim, p.Bg, false))}
	}
	var cells [][]theme.Cell
	for _, a := range s.data.Agents {
		icon, ic, state, sc := "✓", p.Ok, "set up", p.Ok
		switch a.State {
		case AgentNotSetUp:
			icon, ic, state, sc = "○", p.Dim, "not set up", p.Sub
			if a.New {
				icon, ic, sc = "▣", p.Detail, p.Detail
			}
		case AgentBroken:
			icon, ic, state, sc = "✕", p.Err, "needs setup", p.Err
		case AgentUnknown:
			icon, ic, state, sc = "?", p.Warn, "unknown", p.Warn
		case AgentPluginOff:
			icon, ic, state, sc = "!", p.Warn, "plugin off", p.Warn
		}
		mc := p.Ok
		if !a.MCPOK {
			mc = p.Dim
		}
		note, nc := a.note(), p.Dim
		if a.New && a.State == AgentNotSetUp {
			nc = p.Detail
		}
		switch err := s.errs[a.ID]; {
		case s.busy == a.ID:
			note, nc = "setting up…", p.Sub
		case err != nil:
			note, nc = NewLine(err.Error()).String(), p.Err
		}
		cells = append(cells, []theme.Cell{{S: icon, C: ic, Bold: true}, {S: a.Name.String()}, {S: state, C: sc}, {S: a.MCP.String(), C: mc}, {S: note, C: nc}})
	}
	return p.Table(w, []string{"", "AGENT", "SETUP", "MCP", "NOTE"}, []int{3, 16, 13, 6, 0}, cells, sel)
}

// about is agent i's note or error in full, as a row cuts it, and what its
// last setup said.
func (s *agentsPart) about(p theme.Palette, w, i int) []string {
	bg := p.Bg
	var out []string
	a := s.data.Agents[i]
	text, c := a.note(), p.Sub
	if err := s.errs[a.ID]; err != nil {
		text, c = NewLine(err.Error()).String(), p.Err
	}
	if text != "" {
		for _, l := range theme.Wrap(a.Name.String()+": "+text, w-4) {
			out = append(out, theme.Row(w, bg, theme.Space(2, bg), theme.Paint(l, c, bg, false)))
		}
	}
	if res := s.outs[a.ID].Lines(); len(res) > 0 {
		out = append(out, theme.Row(w, bg, theme.Space(2, bg), theme.Paint("Setup said:", p.Dim, bg, true)))
		for _, r := range res {
			for _, l := range theme.Wrap(r, w-4) {
				out = append(out, theme.Row(w, bg, theme.Space(2, bg), theme.Paint(l, p.Sub, bg, false)))
			}
		}
	}
	return out
}
