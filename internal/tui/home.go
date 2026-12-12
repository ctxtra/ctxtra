package tui

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/ctxtra/ctxtra/internal/tui/theme"
)

// newHome is Home: one list of what needs the user, from every screen. It has no data of its own.
func newHome(a *app) Screen { return &home{app: a} }

// homeAttention is what needs the user on Home.
func homeAttention(*Snapshot) []Item { return nil }

type home struct {
	app *app
	// ask is set while Home asks for a GitHub star.
	ask      bool
	starring bool
	note     note
}

func (s *home) Load(snap *Snapshot) { s.ask = snap.About.Star.Ask }

func (s *home) Status(theme.Palette) (string, string) { return "", "" }

func (s *home) Keys() []key.Binding {
	if s.ask {
		return []key.Binding{keyStar, keyLater, keyNever}
	}
	return nil
}

func (s *home) Update(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case starDoneMsg:
		if msg.from == Home {
			s.starring, s.note = false, starNote(msg)
			return reload, true
		}
	case starAnsweredMsg:
		if msg.from == Home && msg.err != nil {
			s.note = note{"Can't save the answer: " + NewLine(msg.err.Error()).String(), true}
		}
		return reload, true
	case tea.KeyPressMsg:
		s.note = note{}
		if !s.ask {
			return nil, false
		}
		b, ctx := s.app.backend, s.app.ctx
		switch {
		case key.Matches(msg, keyStar):
			if !s.starring {
				s.starring = true
				return s.app.star(Home), true
			}
			return nil, true
		case key.Matches(msg, keyLater):
			return func() tea.Msg { return starAnsweredMsg{Home, b.StarLater(ctx)} }, true
		case key.Matches(msg, keyNever):
			return func() tea.Msg { return starAnsweredMsg{Home, b.StarNever(ctx)} }, true
		}
	}
	return nil, false
}

func (s *home) View(p theme.Palette, w, h int) []string {
	bg := p.Bg
	out := []string{theme.Row(w, bg, theme.Paint("  Home isn't built yet.", p.Dim, bg, false))}
	var bottom []string
	if s.ask {
		star := theme.Paint(" star   ", p.Dim, bg, false)
		if s.starring {
			star = theme.Paint(" starring…   ", p.Sub, bg, false)
		}
		for i, l := range theme.Wrap("Is ctxtra useful to you? A star on GitHub helps others find it.", w-4) {
			lead := theme.Space(4, bg)
			if i == 0 {
				lead = theme.Paint("  ☆ ", p.Skill, bg, true)
			}
			bottom = append(bottom, theme.Row(w, bg, lead, theme.Paint(l, p.Sub, bg, false)))
		}
		bottom = append(bottom,
			theme.Row(w, bg, theme.Space(4, bg), theme.Paint("s", p.Accent, bg, true), star,
				theme.Paint("n", p.Accent, bg, true), theme.Paint(" not now   ", p.Dim, bg, false),
				theme.Paint("x", p.Accent, bg, true), theme.Paint(" don't ask again", p.Dim, bg, false)))
	}
	if s.note.text != "" {
		bottom = append(bottom, s.note.view(p, w))
	}
	out = theme.Block(out, w, h-len(bottom), bg)
	return append(out, bottom...)
}
