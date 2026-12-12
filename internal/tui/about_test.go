package tui

import (
	"bytes"
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest/v2"
)

var (
	kY = tea.KeyPressMsg{Code: 'y', Text: "y"}
	kN = tea.KeyPressMsg{Code: 'n', Text: "n"}
	kS = tea.KeyPressMsg{Code: 's', Text: "s"}
	kF = tea.KeyPressMsg{Code: 'f', Text: "f"}
	kX = tea.KeyPressMsg{Code: 'x', Text: "x"}
)

// toAbout opens About from the menu and gives it the keyboard.
func toAbout(m *model) {
	for m.cur != About {
		press(m, kDown)
	}
	press(m, kEnter)
}

func TestAboutExistingStar(t *testing.T) {
	for _, recorded := range []bool{false, true} {
		f := newFake()
		f.snap.About.Star.Starred, f.checkedStar = recorded, true
		m := testModel(f, 120, 34, true)
		if f.starChecks != 0 {
			t.Fatal("checked before About opened")
		}
		toAbout(m)
		wantChecks := 1
		if recorded {
			wantChecks = 0
		}
		if f.starChecks != wantChecks {
			t.Fatalf("checks %d, want %d", f.starChecks, wantChecks)
		}
		for _, size := range [][2]int{{120, 34}, {90, 26}} {
			m.w, m.h = size[0], size[1]
			text := screenText(t, m, m.w, m.h)
			if strings.Contains(text, "s  Star on GitHub") || strings.Contains(text, "s star") {
				t.Fatal(text)
			}
			for _, k := range m.screens[About].Keys() {
				if slices.Contains(k.Keys(), "s") {
					t.Fatal("star key still shown")
				}
			}
		}
		press(m, kS, kEsc, kUp, kDown, kEnter)
		if f.starChecks != wantChecks || len(f.aboutCalls) != 0 {
			t.Fatal("existing star checked or added again")
		}
	}
}

func TestAboutCheckRunsInCommand(t *testing.T) {
	f := newFake()
	m := testModel(f, 120, 34, true)
	m.cur = Settings
	_, cmd := m.Update(kDown)
	if cmd == nil || f.starChecks != 0 {
		t.Fatal("check did not stay in a command")
	}
	if len(m.app.writes) != 0 {
		t.Fatal("background lookup delays quitting")
	}
	run(m, cmd)
	press(m, kUp, kDown, kEnter)
	if f.starChecks != 1 {
		t.Fatal("unstarred check repeated")
	}
}

func TestAboutLookupDoesNotDelayQuit(t *testing.T) {
	m := testModel(newFake(), 120, 34, true)
	m.cur = Settings
	m.Update(kDown)
	cmd := m.quit()
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("quit waited for the background star lookup")
	}
}

func TestAboutGolden(t *testing.T) {
	noRelease := func(f *fake) { f.snap.About.Release = nil }
	noCommand := func(f *fake) {
		f.snap.About.Release.Command, f.snap.About.Install = Line{}, Line{}
	}
	star := func(f *fake) { f.snap.About.Star.Ask = true }
	for _, tc := range []struct {
		name   string
		w, h   int
		plain  bool
		change func(*fake)
		home   bool
	}{
		{name: "home_star_dark_120x34", w: 120, h: 34, change: star, home: true},
		{name: "home_star_dark_90x26", w: 90, h: 26, change: star, home: true},
		{name: "home_star_nocolor_120x34", w: 120, h: 34, plain: true, change: star, home: true},
		{name: "about_dark_120x34", w: 120, h: 34},
		{name: "about_dark_90x26", w: 90, h: 26},
		{name: "about_nocolor_120x34", w: 120, h: 34, plain: true},
		{name: "about_norelease_dark_120x34", w: 120, h: 34, change: noRelease},
		{name: "about_norelease_dark_90x26", w: 90, h: 26, change: noRelease},
		{name: "about_nocommand_dark_90x26", w: 90, h: 26, change: noCommand},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake()
			if tc.change != nil {
				tc.change(f)
			}
			m := testModel(f, tc.w, tc.h, tc.plain)
			if !tc.home {
				toAbout(m)
			}
			frame := m.render()
			checkFrame(t, frame, tc.w, tc.h)
			golden(t, tc.name, frame)
		})
	}
}

// About shows the version, how ctxtra was installed, the new release with
// its notes, and the command to upgrade; without a command, how to
// upgrade.
func TestAbout(t *testing.T) {
	m := testModel(newFake(), 120, 34, false)
	toAbout(m)
	s := ansi.Strip(m.render())
	for _, want := range []string{"v0.7.0", "installed with Homebrew", "/opt/homebrew/bin/ctxtra", "↑ ctxtra v0.7.1 is available",
		"- doctor names each dropped file's binding", "brew upgrade atelpis/tap/ctxtra", "y  Copy the command", "s  Star on GitHub", "f  Send feedback"} {
		if !strings.Contains(s, want) {
			t.Errorf("About has no %q:\n%s", want, s)
		}
	}

	f := newFake()
	f.snap.About.Release.Command, f.snap.About.Install = Line{}, Line{}
	m = testModel(f, 120, 34, false)
	toAbout(m)
	s = ansi.Strip(m.render())
	for _, want := range []string{"installed another way", "upgrade it the way you installed it"} {
		if !strings.Contains(s, want) {
			t.Errorf("About without a command has no %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "Copy the command") {
		t.Error("About offers to copy no command")
	}
	if _, cmd := m.Update(kY); cmd != nil {
		t.Error("y does something without a command")
	}

	f.snap.About.Release = nil
	f.snap.About.Checks = ChecksOff
	m = testModel(f, 120, 34, false)
	toAbout(m)
	if s := ansi.Strip(m.render()); !strings.Contains(s, "Release checks are off") {
		t.Errorf("About doesn't say that release checks are off:\n%s", s)
	}
	if m.counts[About] != 0 {
		t.Errorf("About counts %d without a release", m.counts[About])
	}
}

// A newer release is one item: About's count, and Home's.
func TestAboutAttention(t *testing.T) {
	f := newFake().bare()
	f.snap.About = fakeAbout()
	m := testModel(f, 120, 34, false)
	if m.counts[About] != 1 || m.counts[Home] != 1 {
		t.Errorf("counts %v, want 1 on About and Home", m.counts)
	}
	if items := aboutAttention(m.snap); len(items) != 1 || items[0].Title.String() != "ctxtra v0.7.1 is available" {
		t.Errorf("items %+v", items)
	}
}

// Copy the upgrade command: y puts it on the clipboard through the
// terminal, keeps it on screen, and runs nothing.
func TestAboutCopy(t *testing.T) {
	f := newFake()
	tm := teatest.NewTestModel(t, newModel(&app{backend: f, ctx: t.Context(), now: func() time.Time { return now }}, true),
		teatest.WithInitialTermSize(120, 34))
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte("Home isn't built yet")) })
	for range 7 {
		tm.Send(kDown)
	}
	tm.Send(kEnter)
	tm.Send(kY)
	osc := "\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte("brew upgrade atelpis/tap/ctxtra"))
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool {
		return bytes.Contains(b, []byte(osc)) && bytes.Contains(b, []byte("Sent to the clipboard"))
	})
	tm.Send(kQ)
	m := tm.FinalModel(t, teatest.WithFinalTimeout(5*time.Second)).(*model)
	if s := ansi.Strip(m.render()); !strings.Contains(s, "brew upgrade atelpis/tap/ctxtra") {
		t.Errorf("the command isn't on screen after copying:\n%s", s)
	}
	if calls := f.callList(); len(calls) != 0 {
		t.Errorf("copying called the backend: %q", calls)
	}
}

// Notes with escape sequences are shown escaped, on About and in the
// notes dialog.
func TestAboutEscapedNotes(t *testing.T) {
	f := newFake()
	f.snap.About.Release.Notes = NewText("- \x1b[31mred\x1b[0m and \x1b]8;;https://x.example\x07link\x1b]8;;\x07\n")
	m := testModel(f, 120, 34, false)
	toAbout(m)
	for _, frame := range []string{m.render(), func() string { press(m, kN); return m.render() }()} {
		for _, want := range []string{`\u001b[31mred\u001b[0m`, `\u001b]8;;https://x.example\u0007link`} {
			if !strings.Contains(frame, want) {
				t.Errorf("the notes don't show %s:\n%s", want, ansi.Strip(frame))
			}
		}
		for _, raw := range []string{"\x1b[31mred", "\x1b]8;;https://x.example"} {
			if strings.Contains(frame, raw) {
				t.Errorf("the frame has %q from the notes", raw)
			}
		}
	}
}

// Long notes are cut on About and shown whole, scrolled, with n.
func TestAboutNotes(t *testing.T) {
	f := newFake()
	var b strings.Builder
	for i := range 60 {
		b.WriteString("- change " + strings.Repeat("x", i%7) + " number " + string(rune('A'+i%26)) + "\n")
	}
	b.WriteString("- the last change\n")
	f.snap.About.Release.Notes = NewText(b.String())
	m := testModel(f, 90, 26, false)
	toAbout(m)
	frame := m.render()
	checkFrame(t, frame, 90, 26)
	s := ansi.Strip(frame)
	if !strings.Contains(s, "… n shows all notes") || strings.Contains(s, "the last change") {
		t.Errorf("long notes aren't cut on About:\n%s", s)
	}
	press(m, kN)
	if len(m.dialogs) != 1 {
		t.Fatal("n opens no dialog")
	}
	for range 80 {
		press(m, kDown)
	}
	frame = m.render()
	checkFrame(t, frame, 90, 26)
	if s := ansi.Strip(frame); !strings.Contains(s, "the last change") || !strings.Contains(s, "releases/tag/v0.7.1") {
		t.Errorf("the notes dialog doesn't scroll to the end:\n%s", s)
	}
	press(m, kEsc)
	if len(m.dialogs) != 0 {
		t.Error("esc doesn't close the notes")
	}
}

// s stars and f opens the feedback issue, only on the key; each says what
// it did.
func TestAboutStarAndFeedback(t *testing.T) {
	f := newFake()
	m := testModel(f, 120, 34, false)
	if calls := f.callList(); len(calls) != 0 {
		t.Fatalf("opening the app called %q", calls)
	}
	toAbout(m)
	press(m, kS)
	if s := ansi.Strip(m.render()); !strings.Contains(s, "Opened github.com/ctxtra/ctxtra in your browser.") {
		t.Errorf("no result of the star:\n%s", s)
	}
	f.starRes = StarDone
	press(m, kS)
	if s := ansi.Strip(m.render()); !strings.Contains(s, "Starred ctxtra through gh. Thank you!") || !strings.Contains(s, "You starred ctxtra on GitHub") {
		t.Errorf("no result of the star through gh:\n%s", s)
	}
	f.starErr = errors.New("gh: HTTP 500\x1b[31m")
	f.snap.About.Star = StarData{}
	press(m, kCtrlR)
	press(m, kS)
	if s := m.render(); !strings.Contains(s, `Can't star ctxtra: gh: HTTP 500\u001b[31m`) {
		t.Errorf("no error of the star:\n%s", ansi.Strip(s))
	}
	press(m, kF)
	if s := ansi.Strip(m.render()); !strings.Contains(s, "Opened a new issue in your browser.") {
		t.Errorf("no result of the feedback:\n%s", s)
	}
	if got, want := f.callList(), []string{"star", "star", "star", "feedback"}; !slices.Equal(got, want) {
		t.Errorf("calls %q, want %q", got, want)
	}
}

// Home asks for a star only when the snapshot says so; n, x and s answer.
func TestHomeStar(t *testing.T) {
	ask := "Is ctxtra useful to you? A star on GitHub helps others find it."
	m := testModel(newFake(), 120, 34, false)
	if s := ansi.Strip(m.render()); strings.Contains(s, ask) {
		t.Errorf("Home asks for a star without real use:\n%s", s)
	}
	for _, tc := range []struct {
		key  tea.KeyPressMsg
		res  Starred
		call string
		note string
		gone bool
	}{
		{kN, 0, "later", "", true},
		{kX, 0, "never", "", true},
		{kS, StarDone, "star", "Starred ctxtra through gh. Thank you!", true},
		{kS, StarAlready, "star", "You starred ctxtra already. Thank you!", true},
		{kS, StarOpened, "star", "Opened github.com/ctxtra/ctxtra in your browser.", false},
	} {
		f := newFake()
		f.snap.About.Star.Ask, f.starRes = true, tc.res
		m := testModel(f, 120, 34, false)
		frame := m.render()
		checkFrame(t, frame, 120, 34)
		if s := ansi.Strip(frame); !strings.Contains(s, ask) || !strings.Contains(s, "s star   n not now   x don't ask again") {
			t.Fatalf("Home doesn't ask for a star:\n%s", s)
		}
		press(m, kEnter, tc.key)
		s := ansi.Strip(m.render())
		if got := f.callList(); !slices.Equal(got, []string{tc.call}) {
			t.Errorf("%s: calls %q", tc.key, got)
		}
		if strings.Contains(s, ask) == tc.gone || tc.note != "" && !strings.Contains(s, tc.note) {
			t.Errorf("%s: after the answer:\n%s", tc.key, s)
		}
	}
}

// Home's star request, as Bubble Tea runs the app.
func TestHomeStarRun(t *testing.T) {
	f := newFake()
	f.snap.About.Star.Ask = true
	tm := teatest.NewTestModel(t, newModel(&app{backend: f, ctx: t.Context(), now: func() time.Time { return now }}, true),
		teatest.WithInitialTermSize(120, 34))
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte("A star on GitHub helps others find it.")) })
	tm.Send(kEnter)
	tm.Send(kN)
	// The answer reads a new snapshot; q waits for it.
	for start := time.Now(); f.readCount() < 2 && time.Since(start) < 5*time.Second; {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	tm.Send(kQ)
	m := tm.FinalModel(t, teatest.WithFinalTimeout(5*time.Second)).(*model)
	if strings.Contains(ansi.Strip(m.render()), "A star on GitHub") || !slices.Equal(f.callList(), []string{"later"}) {
		t.Errorf("not now: calls %q\n%s", f.callList(), ansi.Strip(m.render()))
	}
}

// A long upgrade command, install method and path are shown whole, on one
// line each, at every size.
func TestAboutLongCommand(t *testing.T) {
	for _, size := range [][2]int{{120, 34}, {116, 30}, {120, 26}, {90, 26}} {
		f := newFake()
		f.snap.About.Install = NewLine("Homebrew, the ctxtra-rc formula")
		f.snap.About.Path = NewLine("/opt/homebrew/Cellar/ctxtra-rc/0.7.1-rc.1/bin/ctxtra")
		f.snap.About.Release.Command = NewLine("go install github.com/ctxtra/ctxtra/cmd/ctxtra@latest")
		m := testModel(f, size[0], size[1], false)
		toAbout(m)
		frame := m.render()
		checkFrame(t, frame, size[0], size[1])
		s := ansi.Strip(frame)
		for _, want := range []string{"go install github.com/ctxtra/ctxtra/cmd/ctxtra@latest", "f  Feedback", "/opt/homebrew/Cellar/ctxtra-rc/0.7.1-rc.1/bin/ctxtra", "installed with Homebrew, the ctxtra-rc formula"} {
			if !strings.Contains(s, want) {
				t.Errorf("%dx%d: About has no %q:\n%s", size[0], size[1], want, s)
			}
		}
	}
}

// Resizing keeps the notes that a cut once replaced with its marker.
func TestAboutNotesResize(t *testing.T) {
	m := testModel(newFake(), 90, 26, false)
	toAbout(m)
	m.Update(tea.WindowSizeMsg{Width: 90, Height: 34})
	if s := ansi.Strip(m.render()); !strings.Contains(s, "- doctor names each dropped file's binding") || strings.Contains(s, "… n shows all notes") {
		t.Errorf("after growing, the notes aren't whole:\n%s", s)
	}
}

// A wide but short terminal shows the star and feedback whole.
func TestAboutShort(t *testing.T) {
	m := testModel(newFake(), 120, 26, false)
	toAbout(m)
	frame := m.render()
	checkFrame(t, frame, 120, 26)
	if s := ansi.Strip(frame); !strings.Contains(s, "f  Send feedback") || !strings.Contains(s, "s  Star on GitHub") {
		t.Errorf("star or feedback cut:\n%s", s)
	}
}
