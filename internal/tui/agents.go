package tui

import (
	"context"
	"fmt"
	"slices"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/ctxtra/ctxtra/internal/tui/theme"
)

// AgentsBackend is what Agents asks the backend for and does through it.
type AgentsBackend interface {
	// SetupAgent sets up the agent name, or repairs its setup, as ctxtra
	// setup --agent NAME does, and returns what setup says.
	SetupAgent(ctx context.Context, name string) (Text, error)
}

// AgentsData is Agents' part of the snapshot: the agents found on this
// machine.
type AgentsData struct {
	Agents []Agent
	// Binary is the ctxtra that setup makes the hooks run.
	Binary Line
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

// newAgents is Agents: the agents on this machine and their setup.
func newAgents(a *app) Screen {
	return &agents{app: a, errs: map[string]error{}, outs: map[string]Text{}}
}

// agentsAttention are the agents found since the last setup that aren't
// set up.
func agentsAttention(s *Snapshot) []Item {
	var out []Item
	for _, a := range s.Agents.Agents {
		if a.New && a.State == AgentNotSetUp {
			out = append(out, Item{Screen: Agents, Title: NewLine("Set up " + a.Name.String()), Detail: NewLine("found since the last setup"),
				Icon: "▣", Open: goTo(Agents, FixNone, a.ID)})
		}
	}
	return out
}

var keySetup = key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "set up"))

type agents struct {
	app  *app
	data AgentsData
	sel  int
	// busy is the agent being set up, "" for none.
	busy string
	// errs are the errors of the last setup of each agent, until the next.
	errs map[string]error
	// outs are what the last setup of each agent said when it worked, such
	// as that Codex asks to review the changed hooks.
	outs map[string]Text
}

// setupDoneMsg is the result of setting up an agent.
type setupDoneMsg struct {
	id  string
	out Text
	err error
}

func (s *agents) Load(snap *Snapshot) {
	s.data = snap.Agents
	s.sel = max(min(s.sel, len(s.data.Agents)-1), 0)
}

func (s *agents) Keys() []key.Binding {
	switch {
	case len(s.data.Agents) == 0:
		return nil
	case s.data.Agents[s.sel].State == AgentPluginOff:
		return []key.Binding{keyMove}
	}
	return []key.Binding{keyMove, keySetup}
}

func (s *agents) Status(p theme.Palette) (string, string) {
	set := 0
	for _, a := range s.data.Agents {
		if a.State == AgentSetUp || a.State == AgentBroken || a.State == AgentPluginOff {
			set++
		}
	}
	sub := fmt.Sprintf("%d of %d agents found here set up", set, len(s.data.Agents))
	right := ""
	if !s.data.Binary.Empty() {
		right = theme.Paint("hooks run "+s.data.Binary.String(), p.Dim, p.Bg, false)
	}
	return theme.Paint(sub, p.Sub, p.Bg, false), right
}

func (s *agents) Update(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case setupDoneMsg:
		s.busy = ""
		if msg.err != nil {
			s.errs[msg.id] = msg.err
		} else {
			s.outs[msg.id] = msg.out
		}
		return reload, true
	case goToMsg:
		if i := slices.IndexFunc(s.data.Agents, func(a Agent) bool { return a.ID == msg.name }); i >= 0 {
			s.sel = i
		}
		return nil, true
	case tea.KeyPressMsg:
		if len(s.data.Agents) == 0 {
			return nil, false
		}
		switch {
		case key.Matches(msg, keyDown):
			s.sel = min(s.sel+1, len(s.data.Agents)-1)
		case key.Matches(msg, keyUp):
			s.sel = max(s.sel-1, 0)
		case key.Matches(msg, keyOpen):
			if s.busy != "" || s.data.Agents[s.sel].State == AgentPluginOff {
				return nil, true
			}
			id := s.data.Agents[s.sel].ID
			s.busy = id
			delete(s.errs, id)
			delete(s.outs, id)
			b, ctx := s.app.backend, s.app.ctx
			return s.app.write("setting up "+s.data.Agents[s.sel].Name.String(), func() tea.Msg {
				out, err := b.SetupAgent(ctx, id)
				return setupDoneMsg{id, out, err}
			}), true
		default:
			return nil, false
		}
		return nil, true
	}
	return nil, false
}

func (s *agents) View(p theme.Palette, w, h int) []string {
	bg := p.Bg
	if len(s.data.Agents) == 0 {
		return theme.Block([]string{theme.Row(w, bg, theme.Paint("  ctxtra finds no agents on this machine.", p.Dim, bg, false))}, w, h, bg)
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
	out := p.Table(w, []string{"", "AGENT", "SETUP", "MCP", "NOTE"}, []int{3, 16, 13, 6, 0}, cells, s.sel)
	// The selected agent's note or error in full: a row cuts it.
	a := s.data.Agents[s.sel]
	text, c := a.note(), p.Sub
	if err := s.errs[a.ID]; err != nil {
		text, c = NewLine(err.Error()).String(), p.Err
	}
	if text != "" {
		out = append(out, theme.Space(w, bg))
		for _, l := range theme.Wrap(a.Name.String()+": "+text, w-4) {
			out = append(out, theme.Row(w, bg, theme.Space(2, bg), theme.Paint(l, c, bg, false)))
		}
	}
	if res := s.outs[a.ID].Lines(); len(res) > 0 {
		out = append(out, theme.Space(w, bg), theme.Row(w, bg, theme.Space(2, bg), theme.Paint("Setup said:", p.Dim, bg, true)))
		for _, r := range res {
			for _, l := range theme.Wrap(r, w-4) {
				out = append(out, theme.Row(w, bg, theme.Space(2, bg), theme.Paint(l, p.Sub, bg, false)))
			}
		}
	}
	return theme.Block(out, w, h, bg)
}
