package tui

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image/color"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/ctxtra/ctxtra/internal/tui/theme"
)

var (
	kF = tea.KeyPressMsg{Code: 'f', Text: "f"}
	kG = tea.KeyPressMsg{Code: 'g', Text: "g"}
	kN = tea.KeyPressMsg{Code: 'n', Text: "n"}
	kR = tea.KeyPressMsg{Code: 'r', Text: "r"}
	kS = tea.KeyPressMsg{Code: 's', Text: "s"}
	kU = tea.KeyPressMsg{Code: 'u', Text: "u"}
	kW = tea.KeyPressMsg{Code: 'w', Text: "w"}
	kX = tea.KeyPressMsg{Code: 'x', Text: "x"}
	kY = tea.KeyPressMsg{Code: 'y', Text: "y"}
)

// curlInstall is f for a ctxtra that the app updates itself.
func curlInstall(f *fake) *fake {
	f.snap.About.CanUpdate, f.snap.About.Release.Command = true, Line{}
	f.updated = NewLine("v0.7.1")
	return f
}

func TestAboutFrames(t *testing.T) {
	for _, tc := range []struct {
		name         string
		w, h         int
		light, plain bool
		set          func(f *fake)
		keys         []tea.KeyPressMsg
		// at is the wordmark's time; the frames are at its start.
		at time.Duration
	}{
		{name: "about_dark_120x34", w: 120, h: 34},
		{name: "about_dark_90x26", w: 90, h: 26},
		{name: "about_light_120x34", w: 120, h: 34, light: true},
		{name: "about_fade_dark_120x34", w: 120, h: 34, at: 2700 * time.Millisecond},
		{name: "about_plainx_light_90x26", w: 90, h: 26, light: true, at: 3700 * time.Millisecond},
		{name: "about_nocolor_120x34", w: 120, h: 34, plain: true},
		{name: "about_nocolor_90x26", w: 90, h: 26, plain: true},
		{name: "about_starred_dark_120x34", w: 120, h: 34, set: func(f *fake) { f.snap.About.Star.Starred = true }},
		{name: "about_starred_dark_90x26", w: 90, h: 26, set: func(f *fake) { f.snap.About.Star.Starred = true }},
		{name: "about_ask_dark_120x34", w: 120, h: 34, set: func(f *fake) { f.snap.About.Star.Ask = true }},
		{name: "about_norelease_dark_120x34", w: 120, h: 34, set: func(f *fake) { f.snap.About.Release = nil }},
		{name: "about_update_dark_120x34", w: 120, h: 34, set: func(f *fake) { curlInstall(f) }},
		{name: "about_update_dark_90x26", w: 90, h: 26, set: func(f *fake) { curlInstall(f) }},
		{name: "about_updating_dark_120x34", w: 120, h: 34, set: func(f *fake) { curlInstall(f).updating = make(chan struct{}) }, keys: []tea.KeyPressMsg{kU}},
		{name: "about_updated_dark_120x34", w: 120, h: 34, set: func(f *fake) { curlInstall(f) }, keys: []tea.KeyPressMsg{kU}},
		{name: "about_updated_dark_90x26", w: 90, h: 26, set: func(f *fake) { curlInstall(f) }, keys: []tea.KeyPressMsg{kU}},
		{name: "about_updated_nocolor_120x34", w: 120, h: 34, plain: true, set: func(f *fake) { curlInstall(f) }, keys: []tea.KeyPressMsg{kU}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake()
			if tc.set != nil {
				tc.set(f)
			}
			m := testModel(f, tc.w, tc.h, tc.plain)
			if tc.light {
				m.Update(tea.BackgroundColorMsg{Color: theme.Light().Bg})
			}
			open(m, About)
			m.screens[About].(*about).markAt = tc.at
			if f.updating != nil {
				// The update stays running: its command isn't run.
				m.Update(tc.keys[0])
			} else {
				press(m, tc.keys...)
			}
			frame := m.render()
			checkFrame(t, frame, tc.w, tc.h)
			golden(t, tc.name, frame)
		})
	}
}

// About shows the version, ctxtra's pages and the newer release with the
// package manager's command; never a ctxtra command, the install method or
// the binary's path.
func TestAboutRelease(t *testing.T) {
	for _, size := range [][2]int{{120, 34}, {90, 26}} {
		m := testModel(newFake(), size[0], size[1], false)
		open(m, About)
		s := plainFrame(m)
		for _, want := range []string{"ctxtra v0.7.0", "ctxtra.dev", "github.com/ctxtra/ctxtra", "↑ ctxtra v0.7.1 is available", "brew upgrade atelpis/tap/ctxtra"} {
			if !strings.Contains(s, want) {
				t.Errorf("%v: About has no %q:\n%s", size, want, s)
			}
		}
		for _, noise := range []string{"installed with", "Homebrew", "/opt/homebrew", "ctxtra update", "u update"} {
			if strings.Contains(s, noise) {
				t.Errorf("%v: About shows %q:\n%s", size, noise, s)
			}
		}
	}
	// Without a command: how to upgrade isn't known.
	f := newFake()
	f.snap.About.Release.Command = Line{}
	m := testModel(f, 120, 34, false)
	open(m, About)
	if s := plainFrame(m); !strings.Contains(s, "ctxtra can't tell how it was installed") || strings.Contains(s, "copy the command") {
		t.Errorf("without a command:\n%s", s)
	}
	if _, cmd := m.Update(kY); cmd != nil {
		t.Error("y does something without a command")
	}
	for _, tc := range []struct {
		checks ReleaseChecks
		want   string
	}{
		{ChecksOff, "The config has check-releases: false."},
		{ChecksDev, "It isn't compared with new releases."},
		{ChecksOn, "checked 2h ago"},
	} {
		f.snap.About.Release, f.snap.About.Checks = nil, tc.checks
		m = testModel(f, 120, 34, false)
		open(m, About)
		if s := plainFrame(m); !strings.Contains(s, tc.want) || strings.Contains(s, "release notes") {
			t.Errorf("About doesn't say %q:\n%s", tc.want, s)
		}
	}
}

// u updates a ctxtra from the curl installer in the app: a write that
// shows its progress and its result, then says when the new version runs.
func TestAboutUpdate(t *testing.T) {
	flat := func(m *model) string { return strings.Join(strings.Fields(plainFrame(m)), " ") }
	f := curlInstall(newFake())
	m := testModel(f, 120, 34, false)
	m.quitWait = 0
	open(m, About)
	if s := plainFrame(m); !strings.Contains(s, "u  Update now") || strings.Contains(s, "ctxtra update") || strings.Contains(s, "Upgrade in your terminal") {
		t.Fatalf("About doesn't offer the update:\n%s", s)
	}
	_, cmd := m.Update(kU)
	if cmd == nil || len(m.app.writes) != 1 || len(f.callList()) != 0 {
		t.Fatalf("the update isn't a write in a command: %d writes, calls %q", len(m.app.writes), f.callList())
	}
	if s := plainFrame(m); !strings.Contains(s, "Updating ctxtra to v0.7.1…") || !strings.Contains(s, "updating…") || strings.Contains(s, "Update now") {
		t.Errorf("the update's progress isn't shown:\n%s", s)
	}
	if _, again := m.Update(kU); again != nil {
		t.Error("u runs a second update while one runs")
	}
	if _, quit := m.Update(kQ); quits(quit) {
		t.Error("q quits while the update runs")
	}
	m.quitting = false
	run(m, cmd)
	s := flat(m)
	if !strings.Contains(s, "✓ Updated to v0.7.1. The new version runs the next time ctxtra starts.") || strings.Contains(s, "Update now") {
		t.Errorf("the update's result isn't shown:\n%s", s)
	}
	if !slices.Equal(f.callList(), []string{"update"}) {
		t.Errorf("calls %q", f.callList())
	}
	press(m, kU)
	if len(f.callList()) != 1 {
		t.Error("u updates again after the update")
	}

	// A failed update says why, and u tries again.
	f = curlInstall(newFake())
	f.updateErr = errors.New("the installer failed: checksum mismatch\x1b[2J")
	m = testModel(f, 90, 26, false)
	open(m, About)
	press(m, kU)
	if s := flat(m); !strings.Contains(s, `✕ Can't update: the installer failed: checksum mismatch\u001b[2J`) || strings.Contains(s, "Updated") {
		t.Errorf("the failure isn't shown:\n%s", s)
	}
	f.updateErr = nil
	press(m, kU)
	if s := plainFrame(m); !strings.Contains(s, "✓ Updated to v0.7.1.") || len(f.callList()) != 2 {
		t.Errorf("u doesn't try again: calls %q\n%s", f.callList(), s)
	}

	// Without a newer release, or for a package manager install, u does
	// nothing.
	for _, set := range []func(f *fake){
		func(f *fake) { f.snap.About.Release = nil },
		func(f *fake) { f.snap.About.CanUpdate = false },
	} {
		f := curlInstall(newFake())
		set(f)
		m := testModel(f, 120, 34, false)
		open(m, About)
		press(m, kU)
		if len(f.callList()) != 0 {
			t.Errorf("u updated: %q", f.callList())
		}
	}
}

// A long update error keeps the keys in view: the card shows its start,
// and e shows all of it.
func TestAboutLongUpdateError(t *testing.T) {
	long := "the installer failed: " + strings.Repeat("a very long line of what the installer said ", 12) + "THE END"
	for _, size := range [][2]int{{120, 34}, {90, 26}} {
		f := curlInstall(newFake())
		f.updateErr = errors.New(long)
		m := testModel(f, size[0], size[1], false)
		open(m, About)
		press(m, kU)
		frame := m.render()
		checkFrame(t, frame, size[0], size[1])
		s := ansi.Strip(frame)
		if !strings.Contains(s, "… e shows all of it") || !strings.Contains(s, "e the whole error") || strings.Contains(s, "THE END") {
			t.Errorf("%v: the error isn't cut with its key:\n%s", size, s)
		}
		if size[0] == 120 && !strings.Contains(s, "u  Try again") {
			t.Errorf("the card's keys are cut:\n%s", s)
		}
		press(m, tea.KeyPressMsg{Code: 'e', Text: "e"})
		if len(m.dialogs) != 1 {
			t.Fatal("e opens no dialog")
		}
		press(m, srcKey("G"))
		if s := strings.Join(strings.Fields(dialogText(m)), " "); !strings.Contains(s, "THE END") {
			t.Errorf("%v: the dialog doesn't show the whole error:\n%s", size, s)
		}
	}
}

// A newer release puts an arrow on About in the menu; with none, About has
// no badge.
func TestAboutBadge(t *testing.T) {
	m := testModel(newFake(), 120, 34, false)
	if !strings.Contains(plainFrame(m), "About         ↑") {
		t.Errorf("no badge on About:\n%s", plainFrame(m))
	}
	f := newFake()
	f.snap.About.Release = nil
	m = testModel(f, 120, 34, false)
	if m.counts[About] != 0 || strings.Contains(plainFrame(m), "About         ↑") {
		t.Errorf("a badge without a release:\n%s", plainFrame(m))
	}
}

// The wordmark's x changes color on a tick that runs only while About is
// shown, and never without colors.
func TestAboutTick(t *testing.T) {
	hasTick := func(cmd tea.Cmd) bool {
		if cmd == nil {
			return false
		}
		var walk func(msg tea.Msg) bool
		walk = func(msg tea.Msg) bool {
			if b, ok := msg.(tea.BatchMsg); ok {
				for _, c := range b {
					if c != nil && walk(c()) {
						return true
					}
				}
				return false
			}
			_, ok := msg.(markTickMsg)
			return ok
		}
		return walk(cmd())
	}
	m := testModel(newFake(), 120, 34, false)
	for m.cur != Doctor {
		if _, cmd := m.Update(kDown); hasTick(cmd) {
			t.Fatalf("%s starts the tick", def(m.cur).title)
		}
	}
	_, cmd := m.Update(kDown)
	if m.cur != About || !hasTick(cmd) || !m.ticking {
		t.Fatal("About doesn't start the tick")
	}
	start := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	m.Update(markTickMsg{start})
	before := m.render()
	_, next := m.Update(markTickMsg{start.Add(3 * time.Second)})
	if a := m.screens[About].(*about); next == nil || a.markAt != 3*time.Second {
		t.Fatalf("the tick doesn't go on while About is shown: at %v", a.markAt)
	}
	if m.render() == before {
		t.Error("the wordmark doesn't change")
	}
	// Back on About before the pending tick: no second tick.
	press(m, kUp)
	if _, cmd := m.Update(kDown); hasTick(cmd) {
		t.Error("a second tick started while one is pending")
	}
	m.Update(kUp)
	if _, next := m.Update(markTickMsg{start.Add(4 * time.Second)}); next != nil || m.ticking || m.screens[About].(*about).markAt != 0 {
		t.Error("the tick goes on after About was left, or the wordmark doesn't start again")
	}
	if _, cmd := m.Update(kDown); !hasTick(cmd) {
		t.Error("About doesn't start the tick again")
	}

	plain := testModel(newFake(), 120, 34, true)
	for plain.cur != About {
		if _, cmd := plain.Update(kDown); hasTick(cmd) {
			t.Fatal("NO_COLOR starts the tick")
		}
	}
	if _, next := plain.Update(markTickMsg{}); next != nil {
		t.Error("NO_COLOR goes on with the tick")
	}
}

// The wordmark runs as on the hero image: the x is in the gradient for
// 2.4 s, fades to the plain color over 0.6 s, stays plain for 2.4 s and fades
// back; the cursor shows for 0.55 s of every 1.1 s.
func TestMarkTiming(t *testing.T) {
	ms := func(n int) time.Duration { return time.Duration(n) * time.Millisecond }
	for _, tc := range []struct {
		at   time.Duration
		want float64
	}{{0, 1}, {ms(2400), 1}, {ms(2700), 0.5}, {ms(3000), 0}, {ms(5399), 0}, {ms(5700), 0.5}, {ms(6000), 1}, {ms(8700), 0.5}} {
		if got := xGradient(tc.at); got < tc.want-0.01 || got > tc.want+0.01 {
			t.Errorf("x at %v: %.2f of the gradient, want %.2f", tc.at, got, tc.want)
		}
	}
	for _, tc := range []struct {
		at time.Duration
		on bool
	}{{0, true}, {ms(549), true}, {ms(550), false}, {ms(1099), false}, {ms(1100), true}, {ms(1700), false}} {
		if cursorOn(tc.at) != tc.on {
			t.Errorf("cursor at %v: on %v, want %v", tc.at, !tc.on, tc.on)
		}
	}
}

// ct takes the gradient across the whole wordmark, tra the plain color, and
// the x its gradient colors blended into the plain color.
func TestMarkColors(t *testing.T) {
	rgb := func(c color.Color) string {
		r, g, b, _ := c.RGBA()
		return fmt.Sprintf("#%02X%02X%02X", r>>8, g>>8, b>>8)
	}
	for _, tc := range []struct {
		p                theme.Palette
		first, text, mid string
	}{{theme.Dark(), "#A78BFA", "#E6EDF3", "#22D3EE"}, {theme.Light(), "#7C3AED", "#1F2328", "#0E7490"}} {
		if got := rgb(tc.p.GradientAt(0)); got != tc.first {
			t.Errorf("gradient starts at %s, want %s", got, tc.first)
		}
		if got := rgb(tc.p.GradientAt(0.5)); got != tc.mid {
			t.Errorf("gradient middle %s, want %s", got, tc.mid)
		}
		if got := rgb(tc.p.MarkText); got != tc.text {
			t.Errorf("plain letters %s, want %s", got, tc.text)
		}
		if got := rgb(tc.p.MarkCursor); got != tc.mid {
			t.Errorf("cursor %s, want %s", got, tc.mid)
		}
		at := func(d time.Duration) string { return strings.Join(bigMark(tc.p, tc.p.Bg, d), "\n") }
		gradient, plain, faded := at(0), at(3*time.Second), at(2700*time.Millisecond)
		fg := func(c color.Color) string {
			r, g, b, _ := c.RGBA()
			return fmt.Sprintf("38;2;%d;%d;%d", r>>8, g>>8, b>>8)
		}
		// The first cell of the x is at column 12 of 44.
		xc := tc.p.GradientAt(12.0 / 43)
		if !strings.Contains(gradient, fg(xc)) || strings.Contains(plain, fg(xc)) || !strings.Contains(faded, fg(theme.Mix(tc.p.MarkText, xc, 0.5))) {
			t.Errorf("the x isn't in its gradient color at 0 s, blended at 2.7 s, and plain at 3 s")
		}
		if !strings.Contains(plain, fg(tc.p.MarkText)) || !strings.Contains(plain, fg(tc.p.GradientAt(0))) {
			t.Error("tra isn't plain, or c doesn't start the gradient")
		}
		if !strings.Contains(gradient, fg(tc.p.MarkCursor)) || strings.Contains(at(600*time.Millisecond), fg(tc.p.MarkCursor)) {
			t.Error("the cursor doesn't blink")
		}
	}
	plain := theme.Plain()
	if a, b := bigMark(plain, nil, 0), bigMark(plain, nil, 3*time.Second+600*time.Millisecond); !slices.Equal(a, b) || strings.Contains(strings.Join(a, ""), "38;") {
		t.Error("the plain wordmark has colors or changes")
	}
}

// About looks up an existing star once a run, in the background, and then
// shows no star; recording it is a write. A recorded star isn't looked up.
func TestAboutExistingStar(t *testing.T) {
	for _, recorded := range []bool{false, true} {
		f := newFake()
		f.snap.About.Star.Starred, f.checkedStar = recorded, true
		m := newModel(&app{backend: f, ctx: t.Context(), now: func() time.Time { return now }}, true)
		m.Update(tea.WindowSizeMsg{Width: 120, Height: 34})
		s, _ := f.Snapshot(t.Context())
		_, cmd := m.Update(snapshotMsg{s, nil})
		if f.starChecks != 0 || len(m.app.writes) != 0 {
			t.Fatal("the lookup didn't stay in a command, or is a write")
		}
		run(m, cmd)
		wantChecks, wantCalls := 1, []string{"record"}
		if recorded {
			wantChecks, wantCalls = 0, nil
		}
		if f.starChecks != wantChecks {
			t.Fatalf("checks %d, want %d", f.starChecks, wantChecks)
		}
		open(m, About)
		for _, size := range [][2]int{{120, 34}, {90, 26}} {
			m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			if text := plainFrame(m); strings.Contains(text, "Star") || strings.Contains(text, "s star") {
				t.Fatalf("About shows the star:\n%s", text)
			}
		}
		press(m, kS, kCtrlR)
		if f.starChecks != wantChecks || !slices.Equal(f.callList(), wantCalls) {
			t.Fatalf("existing star looked up or added again: %d checks, calls %q", f.starChecks, f.callList())
		}
	}
}

// A star found in this run stays found when ctxtra can't record it: the
// next snapshot, which has no star, doesn't bring the star back.
func TestAboutStarNotRecorded(t *testing.T) {
	for _, found := range []func(m *model, f *fake){
		func(m *model, f *fake) { run(m, func() tea.Msg { return starCheckedMsg{starred: true} }) },
		func(m *model, f *fake) { f.starRes = StarAlready; open(m, About); press(m, kS) },
	} {
		f := newFake()
		f.recordErr = errors.New("permission denied")
		m := testModel(f, 120, 34, false)
		found(m, f)
		press(m, kCtrlR)
		open(m, About)
		if s := plainFrame(m); strings.Contains(s, "Star ctxtra on GitHub") || f.snap.About.Star.Starred {
			t.Errorf("the star shows again after a failed record:\n%s", s)
		}
	}
}

// Recording a star that the lookup found is a write: quitting waits for
// it.
func TestAboutStarRecordIsWrite(t *testing.T) {
	f := newFake()
	m := testModel(f, 120, 34, false)
	m.quitWait = 0
	_, cmd := m.Update(starCheckedMsg{starred: true})
	if len(m.app.writes) != 1 || len(f.callList()) != 0 {
		t.Fatalf("%d writes, calls %q", len(m.app.writes), f.callList())
	}
	if _, quit := m.Update(kQ); quits(quit) {
		t.Error("the app quits while the star is recorded")
	}
	if _, next := m.Update(cmd()); !quits(next) || !slices.Equal(f.callList(), []string{"record"}) {
		t.Errorf("after the record: calls %q", f.callList())
	}
}

// s stars, f opens the feedback issue, w and g open ctxtra's pages, only
// on the key; each says what went wrong.
func TestAboutKeys(t *testing.T) {
	f := newFake()
	m := testModel(f, 120, 34, false)
	if calls := f.callList(); len(calls) != 0 {
		t.Fatalf("opening the app called %q", calls)
	}
	open(m, About)
	press(m, kS)
	if s := plainFrame(m); !strings.Contains(s, "Opened github.com/ctxtra/ctxtra in your browser.") {
		t.Errorf("no result of the star:\n%s", s)
	}
	f.starRes = StarDone
	press(m, kS)
	if s := plainFrame(m); !strings.Contains(s, "Starred ctxtra through gh. Thank you!") || strings.Contains(s, "Star ctxtra on GitHub") {
		t.Errorf("no result of the star through gh:\n%s", s)
	}
	// A new run, in which gh fails.
	f.starErr = errors.New("gh: HTTP 500\x1b[31m")
	f.snap.About.Star = StarData{}
	m = testModel(f, 120, 34, false)
	open(m, About)
	press(m, kS)
	if s := m.render(); !strings.Contains(s, `Can't star ctxtra: gh: HTTP 500\u001b[31m`) {
		t.Errorf("no error of the star:\n%s", ansi.Strip(s))
	}
	press(m, kF)
	if s := plainFrame(m); !strings.Contains(s, "Opened a new issue in your browser.") {
		t.Errorf("no result of the feedback:\n%s", s)
	}
	press(m, kW, kG)
	if got, want := f.callList(), []string{"star", "star", "star", "feedback", "website", "github"}; !slices.Equal(got, want) {
		t.Errorf("calls %q, want %q", got, want)
	}
}

// About asks for a star only when the snapshot says so; n, x and s answer.
func TestAboutAsk(t *testing.T) {
	ask := "Is ctxtra useful to you?"
	m := testModel(newFake(), 120, 34, false)
	open(m, About)
	if s := plainFrame(m); strings.Contains(s, ask) {
		t.Errorf("About asks for a star without real use:\n%s", s)
	}
	press(m, kN, kX)
	if len(newFake().callList()) != 0 {
		t.Error("n and x without the request answer it")
	}
	for _, tc := range []struct {
		key  tea.KeyPressMsg
		call string
	}{{kN, "later"}, {kX, "never"}, {kS, "star"}} {
		f := newFake()
		f.snap.About.Star.Ask, f.starRes = true, StarDone
		m := testModel(f, 120, 34, false)
		open(m, About)
		if s := plainFrame(m); !strings.Contains(s, ask) || !strings.Contains(s, "n not now   x don't ask again") {
			t.Fatalf("About doesn't ask for a star:\n%s", s)
		}
		press(m, tc.key)
		if got := f.callList(); !slices.Equal(got, []string{tc.call}) {
			t.Errorf("%s: calls %q", tc.key, got)
		}
		if s := plainFrame(m); strings.Contains(s, ask) {
			t.Errorf("%s: About still asks:\n%s", tc.key, s)
		}
	}
}

// y puts the upgrade command on the clipboard through the terminal, keeps
// it on screen, and runs nothing.
func TestAboutCopy(t *testing.T) {
	f := newFake()
	tm := teatest.NewTestModel(t, newModel(&app{backend: f, ctx: t.Context(), now: func() time.Time { return now }}, true),
		teatest.WithInitialTermSize(120, 34))
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte("5 sources")) })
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

// r shows all the notes, scrolled, with escape sequences shown escaped.
func TestAboutNotes(t *testing.T) {
	f := newFake()
	var b strings.Builder
	b.WriteString("- \x1b[31mred\x1b[0m and \x1b]8;;https://x.example\x07link\x1b]8;;\x07\n")
	for i := range 60 {
		b.WriteString("- change " + strings.Repeat("x", i%7) + " number " + string(rune('A'+i%26)) + "\n")
	}
	b.WriteString("- the last change\n")
	f.snap.About.Release.Notes = NewText(b.String())
	m := testModel(f, 90, 26, false)
	open(m, About)
	press(m, kR)
	if len(m.dialogs) != 1 {
		t.Fatal("r opens no dialog")
	}
	frame := m.render()
	if !strings.Contains(frame, `\u001b[31mred\u001b[0m`) || strings.Contains(frame, "\x1b[31mred") || strings.Contains(frame, "\x1b]8;;https://x.example") {
		t.Errorf("the notes aren't escaped:\n%s", ansi.Strip(frame))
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

// A long upgrade command is shown whole, at every size.
func TestAboutLongCommand(t *testing.T) {
	for _, size := range [][2]int{{120, 34}, {90, 26}} {
		f := newFake()
		f.snap.About.Release.Command = NewLine("go install github.com/ctxtra/ctxtra/cmd/ctxtra@latest")
		m := testModel(f, size[0], size[1], false)
		open(m, About)
		frame := m.render()
		checkFrame(t, frame, size[0], size[1])
		if s := strings.Join(strings.Fields(ansi.Strip(frame)), " "); !strings.Contains(s, "go install github.com/ctxtra/ctxtra/cmd/ctxtra@latest") {
			t.Errorf("%dx%d: the command isn't whole:\n%s", size[0], size[1], ansi.Strip(frame))
		}
	}
}
