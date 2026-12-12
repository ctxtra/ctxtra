package tui

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest/v2"
	"github.com/ctxtra/ctxtra/internal/tui/theme"
)

// toContext opens Context from the menu.
func toContext(m *model) {
	press(m, kDown, kDown, kDown, kEnter)
}

func screenText(t *testing.T, m *model, w, h int) string {
	t.Helper()
	frame := m.render()
	checkFrame(t, frame, w, h)
	return ansi.Strip(frame)
}

func TestContextFrames(t *testing.T) {
	for _, tc := range []struct {
		name string
		w, h int
	}{{"context_dark_120x34", 120, 34}, {"context_dark_90x26", 90, 26}} {
		m := testModel(newFake(), tc.w, tc.h, false)
		toContext(m)
		frame := m.render()
		checkFrame(t, frame, tc.w, tc.h)
		golden(t, tc.name, frame)
	}
}

// Context opens on the snapshot's agent and active profiles, without a
// read of its own.
func TestContextDefault(t *testing.T) {
	f := newFake()
	m := testModel(f, 120, 34, true)
	toContext(m)
	s := screenText(t, m, 120, 34)
	for _, want := range []string{"[agent  claude-code ▾] [profiles  iam ▾]", "go/style.md", "team-ctx", "go-repos", "2.1k",
		"8.6k of 40k chars", "NOT HERE  2", "location: no repos entry matches github.com/acme/api", "instructions: security-kit:infra.md"} {
		if !strings.Contains(s, want) {
			t.Errorf("Context doesn't show %q:\n%s", want, s)
		}
	}
	if len(f.contexts) != 0 {
		t.Errorf("Context read %v; the snapshot has it", f.contexts)
	}
}

// Previewing a profile shows a session with it and stores nothing.
func TestContextPreviewProfile(t *testing.T) {
	f := newFake()
	m := testModel(f, 120, 34, true)
	toContext(m)
	press(m, kP, kDown, kDown, kSpace, kEnter)
	if want := [][]string{{"claude-code", "iam", "oncall"}}; !slices.EqualFunc(f.contexts, want, slices.Equal) {
		t.Errorf("reads %q, want %q", f.contexts, want)
	}
	s := screenText(t, m, 120, 34)
	if !strings.Contains(s, "[profiles  iam, oncall ▾]") || !strings.Contains(s, "oncall.md") || !strings.Contains(s, "NOT HERE  1") {
		t.Errorf("the preview with oncall isn't shown:\n%s", s)
	}
	if len(f.saved) != 0 || !slices.Equal(strs(f.snap.Profiles.Stored), []string{"iam"}) {
		t.Errorf("previewing stored %q", f.saved)
	}
	if !slices.Equal(strs(m.snap.Header.Profiles), []string{"iam"}) {
		t.Errorf("the header's profiles changed: %q", strs(m.snap.Header.Profiles))
	}
}

// Clearing every profile previews a session with none.
func TestContextPreviewNoProfile(t *testing.T) {
	f := newFake()
	m := testModel(f, 120, 34, true)
	toContext(m)
	press(m, kP, kDown, kSpace, kEnter)
	if want := [][]string{{"claude-code"}}; !slices.EqualFunc(f.contexts, want, slices.Equal) {
		t.Errorf("reads %q, want %q", f.contexts, want)
	}
	if s := screenText(t, m, 120, 34); !strings.Contains(s, "[profiles  none ▾]") {
		t.Errorf("no profile isn't shown:\n%s", s)
	}
}

func TestContextPreviewAgent(t *testing.T) {
	f := newFake()
	m := testModel(f, 120, 34, true)
	toContext(m)
	press(m, kA, kDown, kEnter)
	if want := [][]string{{"codex", "iam"}}; !slices.EqualFunc(f.contexts, want, slices.Equal) {
		t.Errorf("reads %q, want %q", f.contexts, want)
	}
	if s := screenText(t, m, 120, 34); !strings.Contains(s, "[agent  codex ▾]") {
		t.Errorf("codex isn't shown:\n%s", s)
	}
	// The last choice is no agent.
	press(m, kA, kDown, kDown, kDown, kDown, kEnter)
	if s := screenText(t, m, 120, 34); !strings.Contains(s, "[agent  no agent ▾]") || f.contexts[1][0] != "" {
		t.Errorf("no agent: reads %q\n%s", f.contexts, s)
	}
	// Back to the snapshot's agent and profiles: its view, without a read.
	press(m, kA, kUp, kUp, kUp, kEnter)
	if len(f.contexts) != 2 {
		t.Errorf("picking the default read again: %q", f.contexts)
	}
	if s := screenText(t, m, 120, 34); !strings.Contains(s, "[agent  claude-code ▾]") {
		t.Errorf("the default isn't shown:\n%s", s)
	}
	// esc closes a picker without a change.
	press(m, kA, kDown, kEsc)
	if len(f.contexts) != 2 || !m.onScreen {
		t.Errorf("esc in the picker: reads %q, on screen %v", f.contexts, m.onScreen)
	}
}

// A reload reads the picked session again; only the latest read counts.
func TestContextReload(t *testing.T) {
	f := newFake()
	m := testModel(f, 120, 34, true)
	toContext(m)
	press(m, kA, kDown, kEnter)
	press(m, kCtrlR)
	if len(f.contexts) != 2 || f.contexts[1][0] != "codex" {
		t.Errorf("reads after ctrl+r %q, want codex twice", f.contexts)
	}
	s := m.screens[Context].(*contextScreen)
	old := contextViewMsg{seq: s.seq - 1, view: &ContextView{Agent: NewLine("stale")}}
	m.Update(old)
	if s.view.Agent.String() != "codex" {
		t.Errorf("a stale read replaced the view: %q", s.view.Agent)
	}
}

// The meter and what the limits leave out.
func TestContextLimits(t *testing.T) {
	f := newFake()
	v := &f.snap.Context.View
	v.Total, v.Limit = 45200, 40000
	v.Entries[3].Left = NewLine("max-ctx-chars")
	v.LimitDrops = lines("AGENTS.md")
	v.Capacity = &Capacity{Limit: NewLine("Copilot's limit of 140,000 bytes"), Agent: NewLine("Copilot"), Size: 152013,
		Unit: NewLine("bytes"), Dropped: lines("review.md")}
	m := testModel(f, 200, 34, true)
	toContext(m)
	s := screenText(t, m, 200, 34)
	for _, want := range []string{"45.2k of 40k chars, over by 5.2k", "Over max-ctx-chars: the session leaves out AGENTS.md.", "The session gets 3 of 4 instructions.",
		"Over Copilot's limit of 140,000 bytes: after max-ctx-chars the text is 152,013 bytes. Copilot sessions don't get review.md.", "left out"} {
		if !strings.Contains(s, want) {
			t.Errorf("Context doesn't say %q:\n%s", want, s)
		}
	}

	v.Limit, v.LimitDrops, v.Capacity = 0, nil, nil
	v.Entries[3].Left = Line{}
	m = testModel(f, 120, 34, true)
	toContext(m)
	if s := screenText(t, m, 120, 34); !strings.Contains(s, "45.2k chars · no limit") {
		t.Errorf("no limit isn't shown:\n%s", s)
	}
}

// What doesn't fit scrolls.
func TestContextScroll(t *testing.T) {
	f := newFake()
	for i := range 30 {
		f.snap.Context.View.NotHere = append(f.snap.Context.View.NotHere, NotHere{Binding: NewLine("b" + string(rune('a'+i%26))), Why: lines("agents: no")})
	}
	m := testModel(f, 90, 26, true)
	toContext(m)
	screenText(t, m, 90, 26)
	for range 60 {
		press(m, kDown)
	}
	s := screenText(t, m, 90, 26)
	if strings.Contains(s, "go/style.md") || !strings.Contains(s, "agents: no") {
		t.Errorf("down doesn't scroll to the end:\n%s", s)
	}
	press(m, tea.KeyPressMsg{Code: tea.KeyPgUp}, tea.KeyPressMsg{Code: tea.KeyPgUp}, tea.KeyPressMsg{Code: tea.KeyPgUp})
	if s := screenText(t, m, 90, 26); !strings.Contains(s, "go/style.md") {
		t.Errorf("pgup doesn't scroll to the top:\n%s", s)
	}
}

// Text from outside comes through as escapes in Context.
func TestContextOutsideText(t *testing.T) {
	f := newFake()
	evil := "x\x1b[31mred\n"
	f.snap.Context.View.Entries[0].Name = NewLine(evil)
	f.snap.Context.View.NotHere[0].Why = lines(evil)
	m := testModel(f, 120, 34, false)
	toContext(m)
	frame := m.render()
	checkFrame(t, frame, 120, 34)
	if strings.Contains(frame, "\x1b[31mred") || !strings.Contains(ansi.Strip(frame), `x\u001b[31mred\u000a`) {
		t.Errorf("outside text isn't escaped:\n%s", ansi.Strip(frame))
	}
}

// In a running program: preview a profile from the keyboard.
func TestContextRun(t *testing.T) {
	f := newFake()
	tm := teatest.NewTestModel(t, newModel(&app{backend: f, ctx: t.Context(), now: time.Now}, true), teatest.WithInitialTermSize(120, 34))
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte("Home isn't built yet")) }, teatest.WithDuration(10*time.Second))
	for _, k := range []tea.KeyPressMsg{kDown, kDown, kDown, kEnter, kP, kDown, kDown, kSpace, kEnter} {
		tm.Send(k)
	}
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte("oncall.md")) }, teatest.WithDuration(10*time.Second))
	tm.Send(kCtrlC)
	m := tm.FinalModel(t, teatest.WithFinalTimeout(5*time.Second)).(*model)
	if s := screenText(t, m, 120, 34); !strings.Contains(s, "oncall.md") {
		t.Errorf("the preview with oncall isn't shown:\n%s", s)
	}
	if len(f.saved) != 0 {
		t.Errorf("previewing stored %q", f.saved)
	}
}

// Both limits leave files out: the count is of what the session gets.
func TestContextBothLimits(t *testing.T) {
	f := newFake()
	v := &f.snap.Context.View
	v.Entries[2].Left, v.Entries[3].Left = NewLine("max-ctx-chars"), NewLine("Copilot's limit of 140,000 bytes")
	v.LimitDrops = lines("AGENTS.md")
	v.Capacity = &Capacity{Limit: NewLine("Copilot's limit of 140,000 bytes"), Agent: NewLine("Copilot"), Size: 150000, Unit: NewLine("bytes"), Dropped: lines("english.md")}
	m := testModel(f, 200, 34, true)
	toContext(m)
	if s := screenText(t, m, 200, 34); !strings.Contains(s, "The session gets 2 of 4 instructions.") {
		t.Errorf("the count isn't of what the session gets:\n%s", s)
	}
}

// Errors and sources that can't be used are shown.
func TestContextProblems(t *testing.T) {
	f := newFake()
	f.snap.Context.View.Problems = lines("binding team: source team-ctx can't be used here: not fetched yet")
	m := testModel(f, 200, 34, true)
	toContext(m)
	if s := screenText(t, m, 200, 34); !strings.Contains(s, "✕ binding team: source team-ctx can't be used here: not fetched yet") {
		t.Errorf("the problem isn't shown:\n%s", s)
	}
}

// A long name keeps its end, where two paths differ.
func TestContextLongName(t *testing.T) {
	f := newFake()
	f.snap.Context.View.Entries[0].Name = NewLine("~/dev/acme/some/very/long/folder/for/instructions/go/style.md")
	m := testModel(f, 90, 26, true)
	toContext(m)
	if s := screenText(t, m, 90, 26); !strings.Contains(s, "…uctions/go/style.md") {
		t.Errorf("the name's end is cut:\n%s", s)
	}
}

// Two long paths with the same end: the selected one is shown in full.
func TestContextFullName(t *testing.T) {
	f := newFake()
	long := "/some/very/long/folder/that/the/table/cuts/AGENTS.md"
	f.snap.Context.View.Entries[0].Name = NewLine("~/dev/one" + long)
	f.snap.Context.View.Entries[1].Name = NewLine("~/dev/two" + long)
	m := testModel(f, 200, 34, true)
	toContext(m)
	press(m, kDown)
	s := screenText(t, m, 200, 34)
	if !strings.Contains(s, "~/dev/two/some/very/long/folder/that/the/table/cuts/AGENTS.md · from team-ctx · binding go-repos") {
		t.Errorf("the selected entry isn't shown in full:\n%s", s)
	}
}

// At 90 columns both pickers show, also with a long agent and several
// profiles.
func TestContextChipsNarrow(t *testing.T) {
	f := newFake()
	f.snap.Context.View.Agent, f.snap.Context.View.Profiles = NewLine("github-copilot"), lines("iam", "oncall", "billing")
	m := testModel(f, 90, 26, true)
	toContext(m)
	screenText(t, m, 90, 26)
	if s := screenText(t, m, 90, 26); !strings.Contains(s, "[agent  github-copilot ▾] [profiles  iam, oncall,… ▾]") {
		t.Errorf("the pickers don't show:\n%s", s)
	}
}

// A left-out entry shows its size in full.
func TestContextLeftOutSize(t *testing.T) {
	f := newFake()
	f.snap.Context.View.Entries[0].Left = NewLine("max-ctx-chars")
	m := testModel(f, 200, 34, true)
	toContext(m)
	if s := screenText(t, m, 200, 34); !strings.Contains(s, "go/style.md · from team-ctx · binding go-repos · 2,100 chars, left out over max-ctx-chars") {
		t.Errorf("the size of a left-out entry isn't shown:\n%s", s)
	}
}

func TestContextFileDialog(t *testing.T) {
	f := newFake()
	f.fileText = NewText(strings.Repeat("Preview content\n", 150) + "LAST LINE")
	m := testModel(f, 120, 34, true)
	toContext(m)
	_, cmd := m.Update(kEnter)
	if len(f.fileReads) != 0 {
		t.Fatal("file read on Update")
	}
	run(m, cmd)
	if len(f.fileReads) != 1 || f.fileReads[0].Name != f.snap.Context.View.Entries[0].Name {
		t.Fatal("wrong file read")
	}
	text := screenText(t, m, 120, 34)
	for _, want := range []string{"Preview content", "from team-ctx", "binding go-repos", fmt.Sprintf("%d bytes", len(strings.Join(f.fileText.Lines(), "\n"))), "pgup/pgdn"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q:\n%s", want, text)
		}
	}
	d := m.dialogs[0].(*contextFileDialog)
	press(m, typed("G")...)
	if text := screenText(t, m, 120, 34); !strings.Contains(text, "LAST LINE") {
		t.Fatal("G misses end")
	}
	press(m, typed("g")...)
	if d.top != 0 {
		t.Fatal("g misses start")
	}
	press(m, typed("j")...)
	if d.top != 1 {
		t.Fatal("j does not scroll")
	}
	press(m, typed("k")...)
	if d.top != 0 {
		t.Fatal("k does not scroll")
	}
	press(m, tea.KeyPressMsg{Code: tea.KeyPgDown})
	if d.top != d.page {
		t.Fatal("pgdn does not page")
	}
	press(m, tea.KeyPressMsg{Code: tea.KeyPgUp})
	if d.top != 0 {
		t.Fatal("pgup does not page")
	}
	press(m, kEsc)
	if len(m.dialogs) != 0 || !m.onScreen {
		t.Fatal("esc did not close preview")
	}
	for range 4 {
		press(m, kDown)
	}
	press(m, kEnter)
	if f.fileReads[1].Kind != Skill {
		t.Fatal("skill not previewed")
	}
	press(m, kEsc, kDown, kDown, kDown, kEnter)
	if len(f.fileReads) != 2 {
		t.Fatal("server preview read a file")
	}
}

func TestContextFileErrorAndFrames(t *testing.T) {
	for _, size := range [][2]int{{120, 34}, {90, 26}} {
		f := newFake()
		f.fileText = NewText("---\ndescription: Example skill.\n---\n\nRead the instructions.\n\tIndented text.")
		m := testModel(f, size[0], size[1], false)
		toContext(m)
		press(m, kEnter)
		frame := m.render()
		checkFrame(t, frame, size[0], size[1])
		golden(t, fmt.Sprintf("context_preview_dark_%dx%d", size[0], size[1]), frame)
	}
	d := &contextFileDialog{entry: ContextEntry{Name: NewLine("missing.md")}, loading: true}
	d.Update(contextFileMsg{d: d, err: errors.New("gone\x1b[31m")})
	text := strings.Join(d.View(theme.Plain(), 80, 20), "\n")
	if !strings.Contains(text, `Can't read this file: gone\u001b[31m`) {
		t.Fatal(text)
	}
}

func TestContextFileWhitespace(t *testing.T) {
	for _, line := range []string{"left  middle   right  ", strings.Repeat(" ", 60) + "indented", "  wide 界  words " + strings.Repeat("end ", 50)} {
		d := &contextFileDialog{file: FilePreview{Text: NewText(line)}}
		d.View(theme.Plain(), 82, 19)
		if got := strings.Join(d.wrapped.out, ""); got != line {
			t.Fatalf("preview changed whitespace: %q, want %q", got, line)
		}
	}
}

func TestContextFileAtCap(t *testing.T) {
	const capBytes = 256 << 10
	content := strings.Repeat("a", capBytes-3) + "END"
	d := &contextFileDialog{file: FilePreview{Text: NewText(content), Bytes: capBytes}}
	d.View(theme.Plain(), 82, 19)
	if got := strings.Join(d.wrapped.out, ""); got != content {
		t.Fatal("long line lost text")
	}
	d.Update(typed("G")[0])
	if got := strings.Join(d.View(theme.Plain(), 82, 19), "\n"); !strings.Contains(got, "END") {
		t.Fatal("end of capped preview is unreachable")
	}
	result := testing.Benchmark(func(b *testing.B) {
		for b.Loop() {
			d.wrapped = wrapped{}
			d.View(theme.Plain(), 82, 19)
		}
	})
	if allocated := result.AllocedBytesPerOp(); allocated > 8<<20 {
		t.Fatalf("render allocated %d bytes for a %d-byte file", allocated, capBytes)
	}
}
