package tui

import (
	"bytes"
	"errors"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest/v2"
)

var kD = tea.KeyPressMsg{Code: 'd', Text: "d"}

// homeRow is Home's row of the item titled title, "" when it isn't listed.
func homeRow(m *model, title string) string {
	for _, l := range strings.Split(plainFrame(m), "\n") {
		if strings.Contains(l, " "+title+" ") {
			return l
		}
	}
	return ""
}

// onHomeItem is the model with the keyboard on Home's item titled title.
func onHomeItem(t *testing.T, m *model, title string) {
	t.Helper()
	press(m, kEnter)
	h := m.screens[Home].(*home)
	i := slices.IndexFunc(h.items, func(it Item) bool { return it.Title.String() == title })
	if i < 0 {
		t.Fatalf("Home doesn't list %q:\n%s", title, plainFrame(m))
	}
	for range i {
		press(m, kDown)
	}
}

// Home lists every screen's items in one list, with an icon only on those
// that need attention, their ages when known, and the summary.
func TestHomeItems(t *testing.T) {
	m := testModel(newFake(), 120, 34, false)
	s := plainFrame(m)
	if !strings.Contains(s, "Home   8 things need you") {
		t.Errorf("no count in the title row:\n%s", s)
	}
	for _, tc := range []struct{ title, icon, detail, age string }{
		{"Doctor finds 3 errors", "✕", "~/.config/ctxtra/config.yaml: line 9", ""},
		{"Review update · team-ctx", "●", "3f2a91c → 8b01d77", "4m"},
		{"Fetch failed · security-kit", "✕", "github.com unreachable", "1h"},
		{"Trust notes again", "!", "its remotes changed", ""},
		{"Set up cursor", "▣", "found since the last setup", ""},
		{"Approve obs:grafana", "◇", "approval needed", ""},
		{"Sign in to linear", "◇", "needs sign-in", "2d"},
		{"ctxtra v0.7.1 is available", "", "you have v0.7.0", "2h"},
	} {
		r := homeRow(m, tc.title)
		if r == "" {
			t.Errorf("Home doesn't list %q:\n%s", tc.title, s)
			continue
		}
		before := strings.Fields(r[:strings.Index(r, tc.title)])
		icon := ""
		if len(before) > 0 && strings.Contains("✕●!▣◇↓", before[len(before)-1]) {
			icon = before[len(before)-1]
		}
		if icon != tc.icon || !strings.Contains(r, tc.detail) || !strings.HasSuffix(strings.TrimSpace(r), tc.age) {
			t.Errorf("row %q, want icon %q, %q and age %q", r, tc.icon, tc.detail, tc.age)
		}
	}
	if !strings.Contains(s, "✓ openspec and dotfiles fine · 4 instructions, 3 skills, 1 MCP server here ") {
		t.Errorf("no summary:\n%s", s)
	}
	// At 90 columns the summary keeps one line: what a session gets.
	m = testModel(newFake(), 90, 26, false)
	if s := plainFrame(m); !strings.Contains(s, "✓ 4 instructions, 3 skills, 1 MCP server here ") {
		t.Errorf("no one-line summary at 90×26:\n%s", s)
	}
}

// Nothing to do: Home says so in one line, with the summary below it.
func TestHomeNothing(t *testing.T) {
	f := newFake()
	f.snap.Doctor.Issues, f.snap.About.Release, f.snap.MCP.Servers = nil, nil, nil
	f.snap.Agents.Agents = slices.DeleteFunc(f.snap.Agents.Agents, func(a Agent) bool { return a.New || a.State == AgentBroken })
	f.snap.Sources.Sources = slices.DeleteFunc(f.snap.Sources.Sources, func(r Source) bool {
		return r.State != SourceUpToDate && r.State != SourceLive
	})
	for _, tc := range []struct {
		name  string
		w, h  int
		plain bool
	}{{"home_nothing_dark_120x34", 120, 34, false}, {"home_nothing_dark_90x26", 90, 26, false}, {"home_nothing_nocolor_120x34", 120, 34, true}} {
		t.Run(tc.name, func(t *testing.T) {
			m := testModel(f, tc.w, tc.h, tc.plain)
			frame := m.render()
			checkFrame(t, frame, tc.w, tc.h)
			golden(t, tc.name, frame)
		})
	}
	m := testModel(f, 120, 34, false)
	s := plainFrame(m)
	for _, want := range []string{"✓ Nothing needs you.", "openspec and dotfiles fine · 4 instructions, 3 skills, 1 MCP server here "} {
		if !strings.Contains(s, want) {
			t.Errorf("Home doesn't say %q:\n%s", want, s)
		}
	}
	if m.counts[Home] != 0 || strings.Contains(s, "things need") {
		t.Errorf("Home counts %d:\n%s", m.counts[Home], s)
	}
}

// enter on each item opens where it is handled.
func TestHomeOpen(t *testing.T) {
	execs := 0
	old := execProcess
	execProcess = func(*exec.Cmd, tea.ExecCallback) tea.Cmd { execs++; return nil }
	t.Cleanup(func() { execProcess = old })
	for _, tc := range []struct {
		title  string
		screen ScreenID
		dialog string
		// sel is the row selected there, as its name.
		sel string
	}{
		{"Doctor finds 3 errors", Doctor, "", ""},
		{"Review update · team-ctx", Sources, "Review team-ctx", "team-ctx"},
		{"Fetch failed · security-kit", Sources, "", "security-kit"},
		{"Trust notes again", Sources, "Trust notes", "notes"},
		{"Set up cursor", Agents, "", "cursor"},
		{"Approve obs:grafana", MCP, "Approve obs:grafana", "obs:grafana"},
		{"Sign in to linear", MCP, "", "linear"},
		{"ctxtra v0.7.1 is available", About, "", ""},
	} {
		f := newFake()
		m := testModel(f, 120, 34, false)
		onHomeItem(t, m, tc.title)
		press(m, kEnter)
		if m.cur != tc.screen || !m.onScreen {
			t.Errorf("%s: on %s, want %s", tc.title, def(m.cur).title, def(tc.screen).title)
		}
		dialog := ""
		if n := len(m.dialogs); n > 0 {
			dialog = m.dialogs[n-1].Title()
		}
		if dialog != tc.dialog {
			t.Errorf("%s: dialog %q, want %q", tc.title, dialog, tc.dialog)
		}
		sel := ""
		switch s := m.screens[m.cur].(type) {
		case *sourcesScreen:
			sel = s.row().Name
		case *agents:
			sel = s.data.Agents[s.sel].ID
		case *mcpScreen:
			sel = s.data.Servers[s.sel].Ref
		}
		if sel != tc.sel {
			t.Errorf("%s: %q selected, want %q", tc.title, sel, tc.sel)
		}
		if calls := f.calls(); slices.ContainsFunc(calls, func(c string) bool { return !strings.HasPrefix(c, "review ") && !strings.HasPrefix(c, "trust-view ") }) {
			t.Errorf("%s: calls %q", tc.title, calls)
		}
		if execs > 0 || len(f.setups) > 0 || len(f.fixes) > 0 || slices.ContainsFunc(f.mcp.calls, func(c string) bool { return !strings.HasPrefix(c, "view ") }) {
			t.Errorf("%s: enter did more than open: %d sign-ins, setups %q, fixes %v, MCP calls %q", tc.title, execs, f.setups, f.fixes, f.mcp.calls)
		}
	}
}

// a on an update opens its review and accepts nothing; on other items it
// does nothing.
func TestHomeAcceptKey(t *testing.T) {
	f := newFake()
	m := testModel(f, 120, 34, false)
	onHomeItem(t, m, "Fetch failed · security-kit")
	press(m, kA)
	if m.cur != Home || len(m.dialogs) != 0 {
		t.Errorf("a on a failed fetch: on %s, %d dialogs", def(m.cur).title, len(m.dialogs))
	}
	press(m, kUp, kA)
	if n := len(m.dialogs); n == 0 || m.dialogs[n-1].Title() != "Review team-ctx" {
		t.Fatalf("a doesn't open the review:\n%s", plainFrame(m))
	}
	if calls := f.calls(); !slices.Equal(calls, []string{"review team-ctx"}) {
		t.Errorf("calls %q, want only the review", calls)
	}
}

// d dismisses the commit Home shows: the item leaves Home and the lock is
// left alone.
func TestHomeDismiss(t *testing.T) {
	f := newFake()
	m := testModel(f, 120, 34, false)
	onHomeItem(t, m, "Review update · team-ctx")
	press(m, kD)
	if calls := f.calls(); !slices.Equal(calls, []string{"dismiss head team-ctx 8b01d77"}) {
		t.Errorf("calls %q", calls)
	}
	s := plainFrame(m)
	if homeRow(m, "Review update · team-ctx") != "" || !strings.Contains(s, "Dismissed 8b01d77 of team-ctx.") {
		t.Errorf("after d:\n%s", s)
	}
	if r := f.snap.Sources.Sources[0]; r.Accepted.String() != "3f2a91c" || r.Dismissed.String() != "8b01d77" {
		t.Errorf("team-ctx accepted %s, dismissed %s", r.Accepted, r.Dismissed)
	}
	if m.counts[Sources] != 2 || m.counts[Home] != 7 {
		t.Errorf("counts %v after d", m.counts)
	}
}

// A newer commit was found meanwhile: Home shows 8b01d77, a check records
// c94e2a0, and d dismisses nothing; Home shows c94e2a0.
func TestHomeDismissNewer(t *testing.T) {
	f := newFake()
	f.src.newer = NewLine("c94e2a0")
	m := testModel(f, 120, 34, false)
	onHomeItem(t, m, "Review update · team-ctx")
	press(m, kD)
	r := homeRow(m, "Review update · team-ctx")
	if !strings.Contains(r, "3f2a91c → c94e2a0") {
		t.Errorf("Home doesn't show the newer commit: %q", r)
	}
	if s := plainFrame(m); !strings.Contains(s, "A check found c94e2a0 of team-ctx since; nothing is dismissed.") {
		t.Errorf("no note:\n%s", s)
	}
	if got := f.snap.Sources.Sources[0].Dismissed; !got.Empty() {
		t.Errorf("dismissed %s", got)
	}
}

// A dismissal that fails says so, and the item stays.
func TestHomeDismissError(t *testing.T) {
	f := newFake()
	f.src.dismissErr = errors.New("team-ctx changed since the update was found; nothing dismissed")
	m := testModel(f, 120, 34, false)
	onHomeItem(t, m, "Review update · team-ctx")
	press(m, kD)
	s := plainFrame(m)
	if !strings.Contains(strings.Join(strings.Fields(s), " "), "Can't dismiss 8b01d77 of team-ctx: team-ctx changed since the update was found; nothing dismissed") ||
		homeRow(m, "Review update · team-ctx") == "" {
		t.Errorf("after a failed d:\n%s", s)
	}
}

// The star request follows the summary when it fits.
func TestHomeStarBelowSummary(t *testing.T) {
	f := newFake()
	f.snap.About.Star.Ask = true
	m := testModel(f, 120, 34, false)
	lines := strings.Split(plainFrame(m), "\n")
	sum := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "✓ openspec") })
	star := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "☆ Is ctxtra useful") })
	if sum < 0 || star != sum+2 {
		t.Errorf("the star request isn't right below the summary:\n%s", strings.Join(lines, "\n"))
	}
}

// d does nothing on a source with no accepted commit of what the config
// says, nor on other items, and the key bar doesn't offer it there.
func TestHomeNoDismiss(t *testing.T) {
	f := newFake()
	f.snap.Sources.Sources = append(f.snap.Sources.Sources, Source{Name: "new-ctx", Follows: NewLine("branch main"), State: SourceToReview})
	m := testModel(f, 120, 34, false)
	for _, title := range []string{"Review new-ctx to use it", "Fetch failed · security-kit", "Set up cursor"} {
		m.onScreen = false
		m.screens[Home].(*home).sel = 0
		onHomeItem(t, m, title)
		if s := plainFrame(m); strings.Contains(s, "d dismiss") {
			t.Errorf("%s: the key bar offers d:\n%s", title, s)
		}
		press(m, kD)
	}
	if calls := f.calls(); len(calls) != 0 {
		t.Errorf("calls %q", calls)
	}
}

// The release item: About's newer release is on Home, and enter opens
// About with its notes.
func TestHomeRelease(t *testing.T) {
	f := newFake()
	m := testModel(f, 120, 34, false)
	onHomeItem(t, m, "ctxtra v0.7.1 is available")
	press(m, kEnter)
	if s := plainFrame(m); m.cur != About || !strings.Contains(s, "source update lists renamed files once") {
		t.Errorf("enter doesn't open About with the notes:\n%s", s)
	}
	f.snap.About.Release = nil
	m = testModel(f, 120, 34, false)
	if r := homeRow(m, "ctxtra v0.7.1 is available"); r != "" {
		t.Errorf("Home lists a release with none: %q", r)
	}
}

// Home's list scrolls to keep the selected item in view at 90×26 with the
// star request below it.
func TestHomeScroll(t *testing.T) {
	f := newFake()
	f.snap.About.Star.Ask = true
	for i := range 12 {
		f.snap.Sources.Sources = append(f.snap.Sources.Sources, Source{Name: "new-" + string(rune('a'+i)), Follows: NewLine("branch main"), State: SourceToReview})
	}
	m := testModel(f, 90, 26, false)
	press(m, kEnter)
	for range 30 {
		press(m, kDown)
	}
	frame := m.render()
	checkFrame(t, frame, 90, 26)
	s := ansi.Strip(frame)
	if !strings.Contains(s, "ctxtra v0.7.1 is available") || !strings.Contains(s, "A star on GitHub") {
		t.Errorf("the last item or the star request isn't shown:\n%s", s)
	}
}

// In a running program: Home opens first, d dismisses the update, and the
// item leaves.
func TestHomeRun(t *testing.T) {
	f := newFake()
	tm := teatest.NewTestModel(t, newModel(&app{backend: f, ctx: t.Context(), now: func() time.Time { return now }}, true),
		teatest.WithInitialTermSize(120, 34))
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte("8 things need you")) })
	for _, k := range []tea.KeyPressMsg{kEnter, kDown, kD} {
		tm.Send(k)
	}
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte("Dismissed 8b01d77 of team-ctx.")) })
	tm.Send(kQ)
	tm.WaitFinished(t, teatest.WithFinalTimeout(5*time.Second))
	if calls := f.calls(); !slices.Equal(calls, []string{"dismiss head team-ctx 8b01d77"}) {
		t.Errorf("calls %q", calls)
	}
}

func TestHomeSummaryCountsUsableServers(t *testing.T) {
	for _, tc := range []struct {
		name    string
		entries []ContextEntry
		want    string
	}{
		{name: "unapproved", entries: []ContextEntry{{Kind: Server, Note: NewLine("not approved")}}},
		{name: "approved", entries: []ContextEntry{{Kind: Server}}, want: "1 MCP server here"},
		{name: "mixed", entries: []ContextEntry{{Kind: Server}, {Kind: Server, Note: NewLine("not approved")}}, want: "1 MCP server here"},
		{name: "left out", entries: []ContextEntry{{Kind: Server, Left: NewLine("left out")}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snap := &Snapshot{Context: ContextData{View: ContextView{Entries: tc.entries}}}
			if got := summary(snap).here; got != tc.want {
				t.Fatalf("summary %q, want %q", got, tc.want)
			}
		})
	}
}
