package tui

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/ctxtra/ctxtra/internal/tui/theme"
)

// update is teatest's -update flag, which writes the golden frames too.
func update() bool { f := flag.Lookup("update"); return f != nil && f.Value.String() == "true" }

// golden compares frame with testdata/name.golden, or writes it with
// -update. Golden frames keep their escape sequences: cat shows them as
// the terminal would.
func golden(t *testing.T, name, frame string) {
	t.Helper()
	path := filepath.Join("testdata", name+".golden")
	if update() {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(frame), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test ./internal/tui -update)", err)
	}
	if string(want) != frame {
		t.Errorf("frame differs from %s (run go test ./internal/tui -update and check the diff):\ngot:\n%s\nwant:\n%s", path, ansi.Strip(frame), ansi.Strip(string(want)))
	}
}

// checkFrame fails unless frame is exactly w×h cells.
func checkFrame(t *testing.T, frame string, w, h int) {
	t.Helper()
	lines := strings.Split(frame, "\n")
	if len(lines) != h {
		t.Fatalf("frame has %d lines, want %d", len(lines), h)
	}
	for i, l := range lines {
		if n := ansi.StringWidth(l); n != w {
			t.Fatalf("line %d is %d cells, want %d: %q", i+1, n, w, ansi.Strip(l))
		}
	}
}

func TestHiddenScreens(t *testing.T) {
	for _, id := range []ScreenID{Profiles} {
		for _, start := range []bool{false, true} {
			order := menuOrder(start)
			if slices.Contains(order, id) || (order[0] != Sources) != start {
				t.Fatalf("menu %v includes %s or doesn't start with Sources", order, def(id).title)
			}
		}
		m := testModel(newFake(), 120, 34, true)
		m.Update(goToMsg{screen: id})
		if m.cur != Sources {
			t.Fatalf("a link opened %s", def(m.cur).title)
		}
		i := slices.IndexFunc(screens, func(d screenDef) bool { return d.id == id })
		old := screens[i].attention
		screens[i].attention = func(*Snapshot) []Item {
			return []Item{{Screen: id, Title: NewLine("hidden item")}}
		}
		m = testModel(newFake(), 120, 34, true)
		screens[i].attention = old
		if m.counts[id] != 0 {
			t.Fatalf("the menu counts an item of %s", def(id).title)
		}
	}
}

func TestGoldenFrames(t *testing.T) {
	for _, tc := range []struct {
		name         string
		w, h         int
		light, plain bool
		keys         []tea.KeyPressMsg
	}{
		{name: "menu_dark_120x34", w: 120, h: 34},
		{name: "menu_light_120x34", w: 120, h: 34, light: true},
		{name: "menu_nocolor_120x34", w: 120, h: 34, plain: true},
		{name: "menu_dark_90x26", w: 90, h: 26},
		{name: "menu_nocolor_90x26", w: 90, h: 26, plain: true},
		{name: "keys_dark_120x34", w: 120, h: 34, keys: []tea.KeyPressMsg{kHelp}},
		{name: "keys_light_90x26", w: 90, h: 26, light: true, keys: []tea.KeyPressMsg{kHelp}},
		{name: "keys_nocolor_90x26", w: 90, h: 26, plain: true, keys: []tea.KeyPressMsg{kHelp}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := testModel(newFake(), tc.w, tc.h, tc.plain)
			if tc.light {
				m.Update(tea.BackgroundColorMsg{Color: theme.Light().Bg})
			}
			press(m, tc.keys...)
			frame := m.render()
			checkFrame(t, frame, tc.w, tc.h)
			golden(t, tc.name, frame)
		})
	}
}

func TestPalette(t *testing.T) {
	m := testModel(newFake(), 120, 34, false)
	if !strings.Contains(m.render(), "48;2;26;25;24") {
		t.Error("the dark background isn't painted before the terminal answers")
	}
	m.Update(tea.BackgroundColorMsg{Color: theme.Light().Bg})
	if !strings.Contains(m.render(), "48;2;252;251;250") {
		t.Error("a light terminal doesn't get the light palette")
	}

	plain := testModel(newFake(), 120, 34, true)
	plain.Update(tea.BackgroundColorMsg{Color: theme.Light().Bg})
	frame := plain.render()
	if strings.Contains(frame, "38;") || strings.Contains(frame, "48;") {
		t.Errorf("NO_COLOR frame has color codes:\n%q", frame)
	}
	if !strings.Contains(frame, "\x1b[7m▎ Sources") {
		t.Errorf("NO_COLOR frame doesn't mark the selection in reverse video:\n%q", frame)
	}
}

func TestMenuBlink(t *testing.T) {
	m := testModel(newFake(), 90, 26, false)
	visible := m.render()
	m.Update(cursorBlinkMsg{})
	hidden := m.render()
	checkFrame(t, hidden, 90, 26)
	if strings.Contains(ansi.Strip(hidden), "▎ Sources") || !strings.Contains(ansi.Strip(hidden), "  Sources") {
		t.Fatal("the blink must hide only the menu cursor")
	}
	m.Update(cursorBlinkMsg{})
	if m.render() != visible {
		t.Fatal("the next blink must restore the original frame")
	}
	press(m, kTab)
	menu := strings.Join(m.menu(m.palette()), "\n")
	m.Update(cursorBlinkMsg{})
	if strings.Join(m.menu(m.palette()), "\n") != menu {
		t.Fatal("the menu cursor blinks while the screen has the keyboard")
	}
	press(m, kEsc, kHelp)
	dialog := m.render()
	m.Update(cursorBlinkMsg{})
	if m.render() != dialog {
		t.Fatal("the cursor blinks under a dialog")
	}
	m = testModel(newFake(), 90, 26, true)
	plain := m.render()
	m.Update(cursorBlinkMsg{})
	if m.render() != plain {
		t.Fatal("the cursor blinks with NO_COLOR")
	}
}

func TestScreenCursorBlink(t *testing.T) {
	for _, id := range []ScreenID{Sources, Bindings, Context, MCP, Browse, Settings, Doctor, Start} {
		for _, mode := range []string{"dark", "light", "plain"} {
			t.Run(def(id).title+"/"+mode, func(t *testing.T) {
				f := newFake()
				if id == Start {
					f.notUsed()
				}
				m := testModel(f, 90, 26, mode == "plain")
				if mode == "light" {
					m.light = true
				}
				if id != Start {
					open(m, id)
				}
				visible := m.render()
				if !strings.Contains(ansi.Strip(visible), "▌") {
					t.Fatal("the selected row has no cursor")
				}
				m.Update(cursorBlinkMsg{})
				hidden := m.render()
				checkFrame(t, hidden, 90, 26)
				want := ansi.Strip(visible)
				if mode != "plain" {
					want = strings.ReplaceAll(want, "▌", " ")
				}
				if ansi.Strip(hidden) != want {
					t.Fatal("the blink must hide only the focused screen's cursor")
				}
				m.Update(cursorBlinkMsg{})
				if m.render() != visible {
					t.Fatal("the next blink must restore the original frame")
				}
			})
		}
	}
}

func TestFirstScreen(t *testing.T) {
	menu := func(m *model) []string {
		var out []string
		for _, l := range strings.Split(ansi.Strip(m.render()), "\n")[3:] {
			if name := strings.TrimRight(strings.Trim(string([]rune(l)[:menuWidth]), " ▎"), " 0123456789↑"); name != "" {
				out = append(out, name)
			}
		}
		return out
	}
	t.Run("new user", func(t *testing.T) {
		m := testModel(newFake().notUsed(), 120, 34, false)
		if m.cur != Start {
			t.Errorf("opened %s, want Get started", def(m.cur).title)
		}
		want := []string{"Get started", "Sources", "Bindings", "Context", "MCP servers", "Browse", "Settings", "Doctor", "About"}
		if got := menu(m); !slices.Equal(got, want) {
			t.Errorf("menu %q, want %q", got, want)
		}
	})
	t.Run("existing user", func(t *testing.T) {
		m := testModel(newFake(), 120, 34, false)
		if m.cur != Sources {
			t.Errorf("opened %s, want Sources", def(m.cur).title)
		}
		want := []string{"Sources", "Bindings", "Context", "MCP servers", "Browse", "Settings", "Doctor", "About"}
		if got := menu(m); strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("menu %q, want %q", got, want)
		}
	})
	t.Run("reload keeps the screen", func(t *testing.T) {
		f := newFake().notUsed()
		m := testModel(f, 120, 34, false)
		press(m, kEsc, kDown)
		f.snap.NoAgentSetUp = false
		press(m, kCtrlR)
		if m.cur != Sources {
			t.Errorf("after a reload, the screen is %s, want Sources", def(m.cur).title)
		}
		if got := menu(m); got[0] != "Get started" {
			t.Errorf("menu %q after setup, want Get started first", got)
		}
	})
}

// Each screen counts its items in the menu; About shows an arrow for a
// newer release.
func TestCounts(t *testing.T) {
	menuLines := func(m *model) []string { return strings.Split(ansi.Strip(m.render()), "\n") }
	has := func(t *testing.T, lines []string, want string) {
		t.Helper()
		if !slices.ContainsFunc(lines, func(l string) bool { return strings.HasPrefix(l, want) }) {
			t.Errorf("no menu line %q:\n%s", want, strings.Join(lines, "\n"))
		}
	}
	m := testModel(newFake(), 120, 34, false)
	// Doctor's own problems: the issues that no other screen counts, and
	// the failed hook run.
	if m.counts[Doctor] != 4 || m.counts[Settings] != 1 || m.counts[MCP] != 2 || m.counts[About] != 1 {
		t.Errorf("counts %v", m.counts)
	}
	lines := menuLines(m)
	for _, want := range []string{"   Doctor        4 ", "   Settings      1 ", "   MCP servers   2 ", "   About         ↑ "} {
		has(t, lines, want)
	}

	f := newFake()
	f.snap.About.Release, f.snap.Header.Release = nil, Line{}
	f.snap.Doctor = DoctorData{}
	m = testModel(f, 120, 34, false)
	lines = menuLines(m)
	for _, want := range []string{"   Doctor          ", "   About           "} {
		has(t, lines, want)
	}
}

// New user and existing user, as Bubble Tea runs the app.
func TestFirstScreenRun(t *testing.T) {
	for _, tc := range []struct {
		f    *fake
		want string
	}{{newFake().notUsed(), "Set up 3 agents and 2 skills"}, {newFake(), "5 sources"}} {
		tm := teatest.NewTestModel(t, newModel(&app{backend: tc.f, ctx: t.Context(), now: time.Now}, true),
			teatest.WithInitialTermSize(120, 34))
		teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte(tc.want)) })
		tm.Send(kQ)
		tm.WaitFinished(t, teatest.WithFinalTimeout(5*time.Second))
	}
}

func TestTooSmall(t *testing.T) {
	m := testModel(newFake(), 80, 24, false)
	if got := m.render(); got != "make the window at least 90×26" {
		t.Errorf("at 80×24 the TUI shows %q", got)
	}
	m.Update(tea.WindowSizeMsg{Width: 90, Height: 25})
	if got := m.render(); got != "make the window at least 90×26" {
		t.Errorf("at 90×25 the TUI shows %q", got)
	}
	// Keys change nothing unseen; q still quits.
	press(m, kDown, kHelp, kTab)
	if m.cur != Sources || m.onScreen || len(m.dialogs) > 0 {
		t.Errorf("keys work while too small: screen %v, on screen %v, %d dialogs", m.cur, m.onScreen, len(m.dialogs))
	}
	if _, cmd := m.Update(kQ); cmd == nil || cmd() != tea.Quit() {
		t.Error("q doesn't quit from the menu while too small")
	}
	m.onScreen = true
	if _, cmd := m.Update(kQ); cmd != nil {
		t.Error("q quits while the screen has the keyboard and the window is too small")
	}
}

// A long folder at 90×26 loses its start; its end, the repository, the
// profiles, the version and the release stay.
func TestLongHeader(t *testing.T) {
	f := newFake()
	f.snap.Header.Folder = NewLine("~/dev/" + strings.Repeat("very-long-folder-name/", 4) + "api")
	m := testModel(f, 90, 26, false)
	frame := m.render()
	checkFrame(t, frame, 90, 26)
	header := strings.Split(ansi.Strip(frame), "\n")[1]
	for _, want := range []string{"…", "-folder-name/api  github.com/acme/api   ◆ iam"} {
		if !strings.Contains(header, want) {
			t.Errorf("header %q has no %q", header, want)
		}
	}
	// A long repository and profiles too: each field keeps a part.
	f.snap.Header.Repo = NewLine("github.com/example-organization/enterprise-platform-configuration")
	f.snap.Header.Profiles = []Line{NewLine("oncall"), NewLine("enterprise-security-reviewers")}
	m = testModel(f, 90, 26, false)
	frame = m.render()
	checkFrame(t, frame, 90, 26)
	header = strings.Split(ansi.Strip(frame), "\n")[1]
	for _, want := range []string{"name/api  …", "onfiguration   ◆ oncall, ent", "v0.7.0  ↑ 0.7.1"} {
		if !strings.Contains(header, want) {
			t.Errorf("header %q has no %q", header, want)
		}
	}
	if !strings.HasSuffix(strings.TrimRight(header, " "), "v0.7.0  ↑ 0.7.1") {
		t.Errorf("header %q, want the version and release at the right", header)
	}
}

// The terminal grows from 80×24 to 120×34: the TUI shows the screen it
// was on, as Bubble Tea runs it.
func TestResize(t *testing.T) {
	tm := teatest.NewTestModel(t, newModel(&app{backend: newFake(), ctx: t.Context(), now: func() time.Time { return now }}, true),
		teatest.WithInitialTermSize(120, 34))
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte("5 sources")) })
	tm.Send(kDown)
	tm.Send(kDown)
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte("Context")) })
	tm.Send(tea.WindowSizeMsg{Width: 80, Height: 24})
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte("make the window at least 90×26")) })
	tm.Send(tea.WindowSizeMsg{Width: 120, Height: 34})
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte("Context")) })
	tm.Send(kQ)
	m := tm.FinalModel(t, teatest.WithFinalTimeout(5*time.Second)).(*model)
	if m.cur != Context {
		t.Errorf("after the resize, the screen is %s, want Context", def(m.cur).title)
	}
}

func TestQuit(t *testing.T) {
	for _, k := range []tea.KeyPressMsg{kQ, kCtrlC} {
		t.Run(k.String(), func(t *testing.T) {
			tm := teatest.NewTestModel(t, newModel(&app{backend: newFake(), ctx: t.Context(), now: time.Now}, true),
				teatest.WithInitialTermSize(120, 34))
			teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte("5 sources")) })
			tm.Send(k)
			tm.WaitFinished(t, teatest.WithFinalTimeout(5*time.Second))
		})
	}
}

// rows is a screen with three rows and a card for the selected one, to
// check the shell's navigation; typing makes it take every key, as a text
// field does.
type rows struct {
	sel    int
	card   bool
	typing bool
}

func (*rows) Load(*Snapshot)                        {}
func (*rows) Status(theme.Palette) (string, string) { return "3 rows", "" }
func (*rows) Keys() []key.Binding                   { return []key.Binding{keyOpen} }
func (r *rows) View(p theme.Palette, w, h int) []string {
	var cells [][]theme.Cell
	for i := range 3 {
		cells = append(cells, []theme.Cell{{S: fmt.Sprintf("row %d", i+1)}})
	}
	out := p.Table(w, []string{"NAME"}, []int{0}, cells, r.sel)
	if r.card {
		out = append(out, p.Card(w, theme.Paint(fmt.Sprintf("card of row %d", r.sel+1), p.Text, p.Raised, true))...)
	}
	return theme.Block(out, w, h, p.Bg)
}

func (r *rows) Update(msg tea.Msg) (tea.Cmd, bool) {
	k, ok := msg.(tea.KeyPressMsg)
	switch {
	case !ok:
		return nil, false
	case r.typing:
		return nil, true
	case key.Matches(k, keyDown):
		r.sel = min(r.sel+1, 2)
	case key.Matches(k, keyUp):
		r.sel = max(r.sel-1, 0)
	case key.Matches(k, keyOpen):
		r.card = true
	case r.card && key.Matches(k, keyBack):
		r.card = false
	default:
		return nil, false
	}
	return nil, true
}

// withRows makes Sources the rows screen for one test.
func withRows(t *testing.T) *rows {
	r := &rows{}
	i := slices.IndexFunc(screens, func(d screenDef) bool { return d.id == Sources })
	old := screens[i].make
	screens[i].make = func(*app) Screen { return r }
	t.Cleanup(func() { screens[i].make = old })
	return r
}

// Keyboard only, at 90×26: from the menu to the second row of Sources,
// its card, and back to the menu.
func TestKeyboardOnly(t *testing.T) {
	r := withRows(t)
	m := testModel(newFake(), 90, 26, false)
	press(m, kTab, kDown, kEnter)
	if m.cur != Sources || r.sel != 1 || !r.card {
		t.Fatalf("screen %s, row %d, card %v; want Sources, row 2 and its card", def(m.cur).title, r.sel+1, r.card)
	}
	frame := m.render()
	checkFrame(t, frame, 90, 26)
	if !strings.Contains(ansi.Strip(frame), "card of row 2") {
		t.Errorf("the card isn't shown:\n%s", ansi.Strip(frame))
	}
	golden(t, "rows_card_dark_90x26", frame)
	press(m, kEsc)
	if r.card || !m.onScreen {
		t.Errorf("the first esc should close the card and keep the screen: card %v, on screen %v", r.card, m.onScreen)
	}
	press(m, kEsc)
	if m.onScreen {
		t.Error("esc doesn't return to the menu")
	}
	press(m, kJ, kK)
	if m.cur != Sources {
		t.Errorf("j and k from Sources open %s, want Sources", def(m.cur).title)
	}
	press(m, kUp)
	if m.cur != Sources {
		t.Errorf("up on the first item opens %s", def(m.cur).title)
	}
}

// While a text field has the keyboard, q is typed and only ctrl+c quits.
func TestQuitWhileTyping(t *testing.T) {
	r := withRows(t)
	m := testModel(newFake(), 120, 34, false)
	press(m, kEnter)
	r.typing = true
	if _, cmd := m.Update(kQ); cmd != nil {
		t.Error("q quits while typing")
	}
	if _, cmd := m.Update(kCtrlC); cmd == nil || cmd() != tea.Quit() {
		t.Error("ctrl+c doesn't quit while typing")
	}
}

// esc closes a dialog without its decision, and stops what it runs.
type closing struct{ closed bool }

func (*closing) Title() string                           { return "Decide" }
func (*closing) Width(int) int                           { return 40 }
func (*closing) Keys() []key.Binding                     { return nil }
func (*closing) Update(tea.Msg) (tea.Cmd, bool)          { return nil, false }
func (*closing) View(p theme.Palette, w, h int) []string { return []string{theme.Space(w, p.Panel)} }
func (c *closing) Close() tea.Cmd                        { c.closed = true; return nil }

func TestDialog(t *testing.T) {
	m := testModel(newFake(), 120, 34, false)
	d := &closing{}
	run(m, openDialog(d))
	press(m, kDown)
	if m.cur != Sources {
		t.Error("a key under a dialog moved the menu")
	}
	press(m, kEsc)
	if len(m.dialogs) != 0 || !d.closed {
		t.Errorf("esc: %d dialogs open, closed %v", len(m.dialogs), d.closed)
	}

	press(m, kHelp)
	if len(m.dialogs) != 1 || !strings.Contains(ansi.Strip(m.render()), "read ctxtra's state again") {
		t.Fatal("? doesn't show the keys")
	}
	press(m, kHelp)
	if len(m.dialogs) != 0 {
		t.Error("? doesn't close the keys")
	}
	// Two ? before a redraw open and close the keys; a late close of one
	// dialog leaves another open.
	m.Update(kHelp)
	m.Update(kHelp)
	if len(m.dialogs) != 0 {
		t.Errorf("? ? leaves %d dialogs", len(m.dialogs))
	}
	run(m, openDialog(d))
	run(m, closeDialog(&closing{}))
	if len(m.dialogs) != 1 {
		t.Error("closing another dialog closed the one on top")
	}
	run(m, closeDialog(d))
	if len(m.dialogs) != 0 {
		t.Error("closeDialog doesn't close its dialog")
	}
	press(m, kHelp)
	if _, cmd := m.Update(kCtrlR); cmd == nil || cmd() != (reloadMsg{}) {
		t.Error("ctrl+r doesn't reload under a dialog")
	}
	if _, cmd := m.Update(kQ); cmd == nil || cmd() != tea.Quit() {
		t.Error("q doesn't quit from the keys")
	}
}

func TestReload(t *testing.T) {
	f := newFake()
	m := testModel(f, 120, 34, false)
	press(m, kCtrlR)
	if f.readCount() != 2 {
		t.Errorf("%d reads after ctrl+r, want 2", f.readCount())
	}
	// ctrl+r while a read runs asks for one more read after it, not one
	// at the same time.
	if _, cmd := m.Update(kCtrlR); cmd == nil {
		t.Fatal("ctrl+r does nothing")
	} else if _, load := m.Update(cmd()); load == nil {
		t.Fatal("ctrl+r reads nothing")
	} else {
		for range 3 {
			if _, c := m.Update(reloadMsg{}); c != nil {
				t.Fatal("ctrl+r reads while a read runs")
			}
		}
		_, again := m.Update(load())
		if again == nil {
			t.Fatal("no read after the one that ran")
		}
		if _, c := m.Update(again()); c != nil {
			t.Error("more than one read after the one that ran")
		}
	}
	if f.readCount() != 4 {
		t.Errorf("%d reads, want 4", f.readCount())
	}
	f.err = errors.New("state.json: permission denied\x1b[2J")
	press(m, kCtrlR)
	frame := m.render()
	checkFrame(t, frame, 120, 34)
	if s := ansi.Strip(frame); !strings.Contains(s, `Can't read ctxtra's state: state.json: permission denied\u001b[2J`) || !strings.Contains(s, "5 sources") {
		t.Errorf("a failed reload isn't shown over the last state:\n%s", s)
	}
}

// The header doesn't show the snapshot's age.
func TestNoAge(t *testing.T) {
	m := testModel(newFake(), 120, 34, false)
	m.app.now = func() time.Time { return now.Add(5*time.Minute + time.Second) }
	if header := strings.Split(ansi.Strip(m.render()), "\n")[1]; strings.Contains(header, "ago") || !strings.HasSuffix(strings.TrimRight(header, " "), "v0.7.0  ↑ 0.7.1") {
		t.Errorf("header %q", header)
	}
}

// Text from outside ctxtra is shown with its control characters as
// escapes: the frame keeps its size and its lines.
func TestOutsideText(t *testing.T) {
	evil := "\x1b[31mred\x1b]8;;https://x.example\x07link\x1b]8;;\x07\nrow\ttab\r"
	want := `\u001b[31mred\u001b]8;;https://x.example\u0007link\u001b]8;;\u0007\u000arow\u0009tab\u000d`
	for name, set := range map[string]func(*Header){
		"folder":   func(h *Header) { h.Folder = NewLine(evil) },
		"repo":     func(h *Header) { h.Repo = NewLine(evil) },
		"profiles": func(h *Header) { h.Profiles = []Line{NewLine("iam"), NewLine(evil)} },
		"version":  func(h *Header) { h.Version = NewLine(evil) },
		"release":  func(h *Header) { h.Release = NewLine(evil) },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake()
			set(&f.snap.Header)
			m := testModel(f, 200, 34, false)
			frame := m.render()
			checkFrame(t, frame, 200, 34)
			if header := strings.Split(ansi.Strip(frame), "\n")[1]; !strings.Contains(header, want) {
				t.Errorf("header %q, want the %s as %q", header, name, want)
			}
			for _, seq := range []string{"\x1b[31m", "\x1b]8", "\x07", "\t", "\r"} {
				if strings.Contains(frame, seq) {
					t.Errorf("the frame has %q from outside text", seq)
				}
			}
		})
	}
}

// With NO_COLOR, the current screen keeps its count when it has the
// keyboard.
func TestPlainCount(t *testing.T) {
	i := slices.IndexFunc(screens, func(d screenDef) bool { return d.id == Sources })
	old := screens[i].attention
	screens[i].attention = func(*Snapshot) []Item {
		return []Item{{Screen: Sources, Title: NewLine("one")}, {Screen: Sources, Title: NewLine("two")}}
	}
	t.Cleanup(func() { screens[i].attention = old })
	m := testModel(newFake().bare(), 120, 34, true)
	press(m, kTab)
	if s := ansi.Strip(m.render()); !strings.Contains(s, " > Sources       2 ") {
		t.Errorf("no count on the current screen:\n%s", s)
	}
}

// A dialog over wide characters keeps every row's width.
func TestOverlayWide(t *testing.T) {
	got := theme.Overlay([]string{"A界BCD", "界界界"}, []string{"x"}, 2, 0, nil)
	got = theme.Overlay(got, []string{"y"}, 1, 1, nil)
	got = append(got, theme.Overlay([]string{"AB界DE"}, []string{"X"}, 2, 0, nil)...)
	for i, l := range got {
		if theme.Width(l) != 6 {
			t.Errorf("row %d %q is %d cells, want 6", i, l, theme.Width(l))
		}
	}
}

// Wrap ends on wide characters, also at width 1.
func TestWrapWide(t *testing.T) {
	if got := theme.Wrap("界界 ab", 1); !slices.Equal(got, []string{"界", "界", "ab"}) {
		t.Errorf("Wrap = %q", got)
	}
}
