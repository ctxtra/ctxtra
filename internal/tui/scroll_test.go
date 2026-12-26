package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/ctxtra/ctxtra/internal/tui/theme"
)

func TestScroll(t *testing.T) {
	type step struct {
		key  tea.KeyPressMsg
		want int
	}
	for _, tc := range []struct {
		name        string
		total, page int
		steps       []step
	}{
		{"top", 30, 10, []step{{kUp, 0}, {kHalfUp, 0}, {srcKey("g"), 0}, {kDown, 1}, {srcKey("j"), 2}, {srcKey("k"), 1}, {kHalfDown, 6}, {kHalfUp, 1}}},
		{"end", 30, 10, []step{{srcKey("G"), 20}, {kDown, 20}, {kHalfDown, 20}, {kUp, 19}, {kHalfDown, 20}, {kHalfUp, 15}, {srcKey("g"), 0}}},
		{"short text", 5, 10, []step{{kDown, 0}, {kHalfDown, 0}, {srcKey("G"), 0}, {kUp, 0}}},
		{"no text", 0, 10, []step{{kDown, 0}, {srcKey("G"), 0}}},
		{"one line fits", 3, 1, []step{{kHalfDown, 1}, {kHalfDown, 2}, {kHalfDown, 2}, {kHalfUp, 1}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var s scroll
			s.fit(tc.total, tc.page)
			for i, st := range tc.steps {
				if !s.move(st.key) {
					t.Fatalf("step %d: %s doesn't scroll", i, st.key)
				}
				start, end := s.fit(tc.total, tc.page)
				if start != st.want || end != min(st.want+tc.page, tc.total) {
					t.Errorf("step %d, %s: lines %d to %d, want from %d", i, st.key, start, end, st.want)
				}
			}
		})
	}
}

func TestScrollWhere(t *testing.T) {
	var s scroll
	s.fit(30, 10)
	s.move(srcKey("G"))
	s.fit(30, 10)
	if got := s.where("rows"); got != "rows 21–30 of 30" {
		t.Errorf("where: %q", got)
	}
	s.fit(10, 10)
	if got := s.where("rows"); got != "" || s.off != 0 {
		t.Errorf("text that fits: %q, line %d", got, s.off)
	}
}

// Only lines shown without a gap from the top count as seen, also when the
// text wraps anew at another width.
func TestFullScroll(t *testing.T) {
	var s fullScroll
	s.fit(80, 30, 10)
	s.move(srcKey("G"))
	s.fit(80, 30, 10)
	if s.seen {
		t.Fatal("the skipped lines count as seen")
	}
	s.rest()
	if start, _ := s.fit(80, 30, 10); start != 9 {
		t.Errorf("rest shows from line %d, want 9", start)
	}
	s.fit(60, 40, 10)
	s.rest()
	if start, _ := s.fit(60, 40, 10); start != 0 {
		t.Errorf("after a resize, rest shows from line %d, want 0", start)
	}
	for range 4 {
		if s.seen {
			t.Fatal("seen before the last line was shown")
		}
		s.rest()
		s.fit(60, 40, 10)
	}
	if !s.seen {
		t.Error("not seen after the last line was shown")
	}

	one := fullScroll{}
	for range 3 {
		one.fit(80, 3, 1)
		one.rest()
	}
	if !one.seen {
		t.Error("with room for one line, rest never reaches the end")
	}
}

// Every dialog that scrolls text takes the same keys.
func TestTextDialogKeys(t *testing.T) {
	var ls []string
	for i := range 100 {
		ls = append(ls, fmt.Sprintf("line %d", i))
	}
	text := NewText(strings.Join(ls, "\n"))
	rev := &Review{}
	offer := &SourceOffer{}
	view := &MCPApproval{}
	trust := &TrustView{}
	removal := SourceRemoval{}
	for _, l := range ls {
		rev.Other = append(rev.Other, ReviewFile{Describe: NewLine(l)})
		offer.Skills = append(offer.Skills, OfferedSkill{Name: NewLine(l)})
		view.Lines = append(view.Lines, DefLine{Text: NewLine(l)})
		trust.Remotes = append(trust.Remotes, NewLine(l))
		removal.Parts = append(removal.Parts, RemovalPart{What: NewLine(l), Entries: lines(l)})
	}
	for _, d := range []dialog{
		&notesDialog{release: &NewRelease{Notes: text}},
		&contextFileDialog{file: FilePreview{Text: text}},
		&textDialog{lines: ls},
		&offerDialog{offer: offer},
		&otherFilesDialog{rev: rev},
		&approveDialog{view: view},
		&trustDialog{view: trust},
		&removeDialog{removal: removal},
		&bindingRemoveDialog{removal: BindingRemoval{YAML: text}},
		&bindingEditDialog{lines: view.Lines},
		&reviewDialog{state: reviewShown, focus: focusPane, rev: &Review{Files: make([]ReviewFile, 1)}, diffOK: true, diff: diffOf(ls)},
	} {
		t.Run(fmt.Sprintf("%T", d), func(t *testing.T) {
			draw := func() string { return strings.Join(d.View(theme.Plain(), 80, 20), "\n") }
			top := draw()
			frames := map[string]string{}
			for _, k := range []tea.KeyPressMsg{srcKey("G"), srcKey("g"), kDown, kUp, srcKey("j"), srcKey("k"), kHalfDown, kHalfUp} {
				if _, used := d.Update(k); !used {
					t.Errorf("%s isn't used", k)
				}
				frames[k.String()] = draw()
			}
			for _, k := range []string{"g", "up", "k", "ctrl+u"} {
				if frames[k] != top {
					t.Errorf("%s doesn't come back to the top:\n%s", k, frames[k])
				}
			}
			for _, k := range []string{"G", "down", "j", "ctrl+d"} {
				if frames[k] == top {
					t.Errorf("%s doesn't scroll", k)
				}
			}
			if frames["down"] != frames["j"] || frames["down"] == frames["ctrl+d"] {
				t.Error("down and j, or down and ctrl+d, scroll by the wrong amount")
			}
			for _, k := range []tea.KeyPressMsg{{Code: tea.KeyPgDown}, {Code: tea.KeyPgUp}, {Code: tea.KeyHome}, {Code: tea.KeyEnd}, kSpace} {
				d.Update(k)
				if draw() != top {
					t.Errorf("%s scrolls", k)
				}
			}
		})
	}
}

func diffOf(ls []string) []DiffLine {
	var out []DiffLine
	for i, l := range ls {
		out = append(out, DiffLine{Kind: DiffAdded, New: i + 1, Text: NewLine(l)})
	}
	return out
}

// On the screens with a list and text, the arrows move the selection and
// the other keys scroll the text.
func TestScreenScrollKeys(t *testing.T) {
	for _, tc := range []struct {
		name string
		id   ScreenID
		at   func(Screen) (sel, off int)
	}{
		{"context", Context, func(s Screen) (int, int) { c := s.(*contextScreen); return c.sel, c.off }},
		{"bindings", Bindings, func(s Screen) (int, int) { b := s.(*bindingsScreen); return b.sel, b.off }},
		{"mcp", MCP, func(s Screen) (int, int) { c := s.(*mcpScreen); return c.sel, c.more.off }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake().withMCP()
			for i := range 40 {
				f.snap.Context.View.NotHere = append(f.snap.Context.View.NotHere, NotHere{Binding: NewLine(fmt.Sprintf("b%d", i)), Why: lines("agents: no")})
			}
			f.snap.MCP.Servers[0].Notes = NewLine(strings.Repeat("note ", 400))
			f.snap.Bindings.Bindings[0].YAML = NewText(strings.Repeat("# comment\n", 40))
			m := testModel(f, 90, 26, true)
			open(m, tc.id)
			m.render()
			last := 0
			for _, k := range []tea.KeyPressMsg{kHalfDown, srcKey("G")} {
				press(m, k)
				m.render()
				sel, off := tc.at(m.screens[tc.id])
				if sel != 0 || off <= last {
					t.Errorf("%s: row %d, line %d after %d", k, sel, off, last)
				}
				last = off
			}
			press(m, kHalfUp)
			m.render()
			if sel, off := tc.at(m.screens[tc.id]); sel != 0 || off >= last {
				t.Errorf("ctrl+u: row %d, line %d", sel, off)
			}
			press(m, srcKey("g"))
			m.render()
			if sel, off := tc.at(m.screens[tc.id]); sel != 0 || off != 0 {
				t.Errorf("g: row %d, line %d", sel, off)
			}
			press(m, kDown)
			m.render()
			if sel, _ := tc.at(m.screens[tc.id]); sel != 1 {
				t.Errorf("down selects row %d", sel)
			}
			press(m, kHalfDown, kUp)
			m.render()
			if sel, _ := tc.at(m.screens[tc.id]); sel != 0 {
				t.Errorf("up after ctrl+d selects row %d", sel)
			}
		})
	}
}
