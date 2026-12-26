package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/ctxtra/ctxtra/internal/tui/theme"
)

// srcKey is a key with text, as Bubble Tea reports a letter.
func srcKey(s string) tea.KeyPressMsg {
	r := []rune(s)[0]
	return tea.KeyPressMsg{Code: r, Text: s}
}

// onSources is the shell over f at w×h with Sources open and the
// keyboard on it.
func onSources(f *fake, w, h int, noColor bool) *model {
	m := testModel(f, w, h, noColor)
	press(m, kTab)
	return m
}

// plainFrame is the frame without its escape sequences.
func plainFrame(m *model) string { return ansi.Strip(m.render()) }

// dialogText is the text inside the dialog on top of the frame, its rows
// joined with spaces and its runs of spaces made one: a wrapped
// paragraph reads as one.
func dialogText(m *model) string { return dialogFrom(m, 0) }

// dialogFrom is dialogText from cell x of each row of the dialog: the
// review's pane beside the list starts at paneX.
func dialogFrom(m *model, x int) string {
	var rows []string
	for _, l := range strings.Split(plainFrame(m), "\n") {
		i, j := strings.Index(l, "│"), strings.LastIndex(l, "│")
		if i >= 0 && j > i {
			r := []rune(l[i+len("│") : j])
			rows = append(rows, string(r[min(x, len(r)):]))
		}
	}
	return strings.Join(strings.Fields(strings.Join(rows, " ")), " ")
}

// paneX is the cell of the review's rows where the pane beside the list
// starts, in a terminal w cells wide: after the padding, the list and the
// gap.
func paneX(w int) int { return 1 + listWidth(w-10) + 2 }

// review is the review dialog on top, nil for none.
func review(m *model) *reviewDialog {
	if n := len(m.dialogs); n > 0 {
		d, _ := m.dialogs[n-1].(*reviewDialog)
		return d
	}
	return nil
}

func TestSourcesGoldenFrames(t *testing.T) {
	for _, tc := range []struct {
		name  string
		w, h  int
		plain bool
		keys  []tea.KeyPressMsg
	}{
		{name: "sources_dark_120x34", w: 120, h: 34},
		{name: "sources_dark_90x26", w: 90, h: 26},
		{name: "sources_nocolor_120x34", w: 120, h: 34, plain: true},
		{name: "sources_trust_dark_90x26", w: 90, h: 26, keys: []tea.KeyPressMsg{kDown, kDown, kDown, kDown}},
		{name: "review_dark_120x34", w: 120, h: 34, keys: []tea.KeyPressMsg{kEnter}},
		{name: "review_dark_100x30", w: 100, h: 30, keys: []tea.KeyPressMsg{kEnter}},
		{name: "review_light_120x34", w: 120, h: 34, keys: []tea.KeyPressMsg{kEnter}},
		{name: "review_nocolor_120x34", w: 120, h: 34, plain: true, keys: []tea.KeyPressMsg{kEnter}},
		{name: "review_dark_90x26", w: 90, h: 26, keys: []tea.KeyPressMsg{kEnter}},
		{name: "review_diff_dark_120x34", w: 120, h: 34, keys: []tea.KeyPressMsg{kEnter, kDown, kTab}},
		{name: "review_diff_dark_90x26", w: 90, h: 26, keys: []tea.KeyPressMsg{kEnter, kDown, kTab}},
		{name: "review_other_dark_120x34", w: 120, h: 34, keys: []tea.KeyPressMsg{kEnter, srcKey("f")}},
		{name: "trust_dark_120x34", w: 120, h: 34, keys: []tea.KeyPressMsg{kDown, kDown, kDown, kDown, srcKey("t")}},
		{name: "remove_dark_120x34", w: 120, h: 34, keys: []tea.KeyPressMsg{srcKey("x")}},
		{name: "remove_dark_90x26", w: 90, h: 26, keys: []tea.KeyPressMsg{srcKey("x")}},
		{name: "remove_nocolor_120x34", w: 120, h: 34, plain: true, keys: []tea.KeyPressMsg{srcKey("x")}},
		{name: "skills_dark_120x34", w: 120, h: 34, keys: []tea.KeyPressMsg{srcKey("s")}},
		{name: "skills_dark_90x26", w: 90, h: 26, keys: []tea.KeyPressMsg{srcKey("s")}},
		{name: "skills_nocolor_120x34", w: 120, h: 34, plain: true, keys: []tea.KeyPressMsg{srcKey("s")}},
		{name: "skills_none_dark_120x34", w: 120, h: 34, keys: []tea.KeyPressMsg{kDown, kDown, srcKey("s")}},
		{name: "skills_none_dark_90x26", w: 90, h: 26, keys: []tea.KeyPressMsg{kDown, kDown, srcKey("s")}},
		{name: "skills_noname_dark_120x34", w: 120, h: 34, keys: []tea.KeyPressMsg{kDown, kDown, kDown, srcKey("s")}},
		{name: "skills_noname_dark_90x26", w: 90, h: 26, keys: []tea.KeyPressMsg{kDown, kDown, kDown, srcKey("s")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := onSources(newFake(), tc.w, tc.h, tc.plain)
			if strings.Contains(tc.name, "light") {
				m.Update(tea.BackgroundColorMsg{Color: theme.Light().Bg})
			}
			press(m, tc.keys...)
			frame := m.render()
			checkFrame(t, frame, tc.w, tc.h)
			golden(t, tc.name, frame)
		})
	}
}

// The table and the card: each row's icon is its state, and the card names
// a new commit and when it was found; a dir source whose remotes changed
// says to trust it again with t, and no command.
func TestSourcesTable(t *testing.T) {
	m := onSources(newFake(), 120, 34, false)
	s := plainFrame(m)
	for _, want := range []string{"▌ ●  team-ctx", "✕  security-kit", "✓  openspec", "○  dotfiles", "!  notes", "3f2a91c → 8b01d77 · found 4m ago", "bindings go-repos, review", "collection essentials · repo set services · server jira",
		"5 sources · checked 4m ago"} {
		if !strings.Contains(s, want) {
			t.Errorf("Sources doesn't show %q:\n%s", want, s)
		}
	}
	press(m, kDown, kDown, kDown, kDown)
	s = plainFrame(m)
	if !strings.Contains(s, "notes.git). Press t to trust it.") || strings.Contains(s, "ctxtra source trust") {
		t.Errorf("the card of notes doesn't name the key:\n%s", s)
	}
}

// The key bar has review, check now, trust and download, each only on a
// source it applies to, remove on every source, and no add.
func TestSourcesKeys(t *testing.T) {
	f := newFake()
	f.snap.Sources.Sources[1].Missing = true
	m := onSources(f, 120, 34, false)
	keys := func() string {
		lines := strings.Split(plainFrame(m), "\n")
		return strings.Join(strings.Fields(lines[len(lines)-2]), " ")
	}
	for i, want := range []string{"enter review c check now", "enter review c check now D download", "enter review c check now", "", "t trust"} {
		bar := keys()
		if want != "" && !strings.Contains(bar, want) {
			t.Errorf("row %d: key bar %q, want %q", i+1, bar, want)
		}
		if strings.Contains(bar, "add") || !strings.Contains(bar, "x remove") {
			t.Errorf("row %d: key bar %q", i+1, bar)
		}
		press(m, kDown)
	}
	press(m, kUp)
	if bar := keys(); strings.Contains(bar, "review") || strings.Contains(bar, "check now") {
		t.Errorf("dir source dotfiles: key bar %q", bar)
	}
}

func TestSourcesAttention(t *testing.T) {
	f := newFake()
	f.snap.Sources.Sources[2].State, f.snap.Sources.Sources[2].Missing = SourceNotDownloaded, true
	f.snap.Sources.Sources = append(f.snap.Sources.Sources, Source{Name: "new-ctx", Follows: NewLine("branch main"), State: SourceToReview},
		Source{Name: "fresh", Dir: true, State: SourceToTrust})
	var got []string
	for _, it := range sourcesAttention(&f.snap) {
		if it.Screen != Sources {
			t.Errorf("item %q on screen %d", it.Title, it.Screen)
		}
		got = append(got, it.Title.String())
	}
	want := []string{"Review update · team-ctx", "Fetch failed · security-kit", "Download openspec", "Trust notes again", "Review new-ctx to use it", "Trust fresh"}
	if !slices.Equal(got, want) {
		t.Errorf("items %q, want %q", got, want)
	}
	m := testModel(f, 120, 34, false)
	if s := plainFrame(m); !strings.Contains(s, "Sources       6") {
		t.Errorf("the menu doesn't count 6 on Sources:\n%s", s)
	}
}

// A link to a source opens what it is for: the review of an update, the
// trust dialog, or the source's row.
func TestSourcesItemTargets(t *testing.T) {
	f := newFake()
	f.snap.Sources.Sources[0].Missing = true
	for _, tc := range []struct {
		row    int
		target sourceTarget
		dialog string
	}{{0, targetReview, "Review team-ctx"}, {0, targetRow, ""}, {1, targetRow, ""}, {4, targetTrust, "Trust notes"}} {
		m := testModel(f, 120, 34, false)
		r := f.snap.Sources.Sources[tc.row]
		_, cmd := m.Update(openSourceMsg{r.Name, tc.target})
		run(m, cmd)
		s := m.screens[Sources].(*sourcesScreen)
		if got := s.row().Name; got != r.Name {
			t.Errorf("%s: row %s selected", r.Name, got)
		}
		title := ""
		if n := len(m.dialogs); n > 0 {
			title = m.dialogs[n-1].Title()
		}
		if title != tc.dialog {
			t.Errorf("%s: dialog %q, want %q", r.Name, title, tc.dialog)
		}
	}
}

// The review: the overview with what it changes, the files with their
// warning marks, the diff with its warning right below line 17, the files
// nobody uses, the accept button with the number of changed files, and the
// dialog's own key bar.
func TestReviewDialog(t *testing.T) {
	m := onSources(newFake(), 120, 34, false)
	press(m, kEnter)
	s := plainFrame(m)
	for _, want := range []string{"team-ctx  3f2a91c → 8b01d77", "What it changes", "collection essentials newly adds skill", "new MCP server jira",
		"▸ Files", "Overview", "M go/style.md", "⚠ +12 −3", "+ 5 files you don't use", "a  Accept commit · 8 files", "D  Dismiss", "f  Other files",
		"f lists them.", "↑↓ select   tab overview", "a accept   esc close"} {
		if !strings.Contains(s, want) {
			t.Errorf("the review doesn't show %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "ctxtra source") {
		t.Errorf("the review names a command:\n%s", s)
	}
	press(m, kDown, kTab, srcKey("G"))
	s = plainFrame(m)
	lines := strings.Split(s, "\n")
	i := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "17  + See https://go.dev/blog/slog") })
	j := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "⚠ new URL: https://go.dev/blog/slog") })
	if i < 0 || j != i+1 || !strings.Contains(lines[i], "conventions.") {
		t.Errorf("the warning isn't right below line 17:\n%s", s)
	}
	press(m, srcKey("n"))
	if d := review(m); d == nil || d.sel != 1 || !strings.Contains(plainFrame(m), "name: deploy") {
		t.Errorf("n doesn't show the next file:\n%s", plainFrame(m))
	}
	press(m, srcKey("f"))
	s = plainFrame(m)
	for _, want := range []string{"added    ci/lint.sh  executable", "⚠ new executable file", "removed  old.md", "↑↓ scroll   ^d/^u half page   g/G top/end   esc close"} {
		if !strings.Contains(s, want) {
			t.Errorf("f doesn't list %q:\n%s", want, s)
		}
	}
	press(m, kEsc)
	if review(m) == nil {
		t.Error("esc in the list of other files closes the review")
	}
}

// Below 110 columns, the diff is below the file list.
func TestReviewNarrow(t *testing.T) {
	m := onSources(newFake(), 100, 30, false)
	press(m, kEnter, kDown)
	lines := strings.Split(plainFrame(m), "\n")
	file := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "M go/style.md") })
	diff := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "@@ -10,6 +10,11 @@") })
	if file < 0 || diff < 0 {
		t.Fatalf("no file or no diff shown:\n%s", strings.Join(lines, "\n"))
	}
	if strings.Contains(lines[diff], "go/style.md") || file > diff {
		t.Errorf("the diff isn't below the file list:\n%s", strings.Join(lines, "\n"))
	}
}

// The list and the pane each have the arrow keys when they have the
// focus: in the list they select, in the pane they scroll it; tab moves
// the focus, which the titles and the key bar show.
func TestReviewFocus(t *testing.T) {
	f := newFake()
	var lines []DiffLine
	for i := range 80 {
		lines = append(lines, DiffLine{Kind: DiffAdded, New: i + 1, Text: NewLine(fmt.Sprintf("line %d", i+1))})
	}
	f.src.diffs = fakeDiffs()
	f.src.diffs["go/style.md"] = lines
	m := onSources(f, 120, 34, false)
	press(m, kEnter)
	d := review(m)
	press(m, kDown)
	if d.sel != 0 || d.off != 0 || !strings.Contains(plainFrame(m), "▸ Files") {
		t.Fatalf("↓ in the list selects file %d, row %d:\n%s", d.sel, d.off, plainFrame(m))
	}
	press(m, kTab, kDown, kDown)
	if s := plainFrame(m); d.sel != 0 || d.off != 2 || !strings.Contains(s, "▸ Diff") || !strings.Contains(s, "↑↓ scroll   ^d/^u half page   g/G top/end   tab files") {
		t.Errorf("↓ in the pane: file %d, row %d:\n%s", d.sel, d.off, s)
	}
	press(m, srcKey("G"))
	if s := dialogFrom(m, paneX(120)); !strings.Contains(s, "+ line 80") {
		t.Errorf("G doesn't show the end:\n%s", plainFrame(m))
	}
	press(m, srcKey("g"), kTab, kDown)
	if d.sel != 1 || d.off != 0 || d.focus != focusFiles {
		t.Errorf("tab back and ↓: file %d, row %d, focus %d", d.sel, d.off, d.focus)
	}
}

// Accept and dismiss are writes: ctrl+c while one runs waits for it, and
// the dialog shows no keys meanwhile.
func TestReviewWritesHoldQuit(t *testing.T) {
	for _, k := range []string{"a", "D"} {
		m := onSources(newFake(), 120, 34, false)
		m.quitWait = 0
		press(m, kEnter)
		_, write := m.Update(srcKey(k))
		if len(m.app.writes) != 1 {
			t.Fatalf("%s: %d writes run, want 1", k, len(m.app.writes))
		}
		if s := dialogText(m); strings.Contains(s, "esc close") {
			t.Errorf("%s: keys shown while it writes:\n%s", k, plainFrame(m))
		}
		if _, cmd := m.Update(kCtrlC); quits(cmd) {
			t.Errorf("%s: ctrl+c quits while it writes", k)
		}
		if _, cmd := m.Update(write()); !quits(cmd) {
			t.Errorf("%s: the app doesn't quit when the write ends", k)
		}
	}
}

// With more files than the list shows, the line about the files nobody
// uses shows with the last file; page keys scroll the pane only while it
// has the focus.
func TestReviewLongList(t *testing.T) {
	f := newFake()
	rev := fakeReview()
	rev.Files = nil
	for i := range 20 {
		rev.Files = append(rev.Files, ReviewFile{Path: NewLine(fmt.Sprintf("f%02d.md", i)), Status: 'A', Added: 1})
	}
	f.src.reviews = map[string]*Review{"team-ctx": rev}
	m := onSources(f, 90, 26, false)
	press(m, kEnter)
	d := review(m)
	press(m, kHalfDown)
	if d.off != 0 {
		t.Errorf("ctrl+d in the list scrolls the pane to row %d", d.off)
	}
	for range 20 {
		press(m, kDown)
	}
	if s := plainFrame(m); d.sel != 19 || !strings.Contains(s, "f19.md") || !strings.Contains(s, "+ 5 files you don't use") {
		t.Errorf("the end of the list, file %d:\n%s", d.sel, s)
	}
}

// reachable scrolls d from its top to its bottom and returns the text of
// each frame, as dialogText has it.
func reachable(m *model) string { return reachableFrom(m, 0) }

// reachableFrom is reachable from cell x of each row, for the overview
// and each file; see dialogFrom.
func reachableFrom(m *model, x int) string {
	d := review(m)
	if d.focus == focusFiles {
		press(m, kTab)
	}
	for d.sel > -1 {
		press(m, srcKey("p"))
	}
	var b strings.Builder
	for {
		press(m, srcKey("g"))
		for last := -1; ; {
			// Drawing the frame keeps d.off within the text.
			text := dialogFrom(m, x)
			if d.off == last {
				break
			}
			b.WriteString(text + "\n")
			last = d.off
			press(m, kHalfDown)
		}
		sel := d.sel
		press(m, srcKey("n"))
		if d.sel == sel {
			return b.String()
		}
	}
}

// A warning wider than the diff pane wraps, and nothing of it is cut.
func TestReviewLongWarning(t *testing.T) {
	long := "new URL: https://example.com/" + strings.Repeat("very-long-path-segment/", 12) + "END"
	for _, size := range [][3]int{{120, 34, paneX(120)}, {90, 26, 0}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			t.Parallel()
			f := newFake()
			f.src.diffs = map[string][]DiffLine{"go/style.md": {{Kind: DiffAdded, New: 1, Text: NewLine("see the link"), Warnings: []Line{NewLine(long)}}}}
			m := onSources(f, size[0], size[1], false)
			press(m, kEnter)
			all := strings.ReplaceAll(reachableFrom(m, size[2]), " ", "")
			if !strings.Contains(all, strings.ReplaceAll(long, " ", "")) {
				t.Error("the long warning is cut")
			}
		})
	}
}

// At 90×26, below eight rows of "What it changes", a warning taller than
// the pane can be scrolled through, and so can every line below it.
func TestReviewTallWarning(t *testing.T) {
	t.Parallel()
	f := newFake()
	rev := fakeReview()
	rev.Notes = nil
	for i := range 8 {
		rev.Notes = append(rev.Notes, ReviewNote{Severity: Notice, Text: NewText(fmt.Sprintf("change %d", i+1))})
	}
	f.src.reviews = map[string]*Review{"team-ctx": rev}
	words := make([]string, 300)
	for i := range words {
		words[i] = fmt.Sprintf("w%03d", i)
	}
	tall := "hidden text: " + strings.Join(words, " ")
	f.src.diffs = fakeDiffs()
	f.src.diffs["go/style.md"] = []DiffLine{
		{Kind: DiffAdded, New: 1, Text: NewLine("first"), Warnings: []Line{NewLine(tall)}},
		{Kind: DiffAdded, New: 2, Text: NewLine("the last line")},
	}
	m := onSources(f, 90, 26, false)
	press(m, kEnter)
	all := reachable(m)
	for _, w := range append(words, "the last line", "change 8") {
		if !strings.Contains(all, w) {
			t.Fatalf("%q can't be reached by scrolling", w)
		}
	}
}

// Escape sequences and line breaks in a review's text are shown as
// escapes.
func TestReviewEscapes(t *testing.T) {
	evil := "x\x1b[31mred\x1b]8;;https://x.example\x07link\x1b]8;;\x07\nnext\r"
	f := newFake()
	rev := fakeReview()
	rev.Notes = []ReviewNote{{Severity: Warning, Text: NewText("collection " + evil)}}
	rev.Files[0].Path = NewLine("go/" + evil)
	rev.Other[0].Describe = NewLine("added " + evil)
	f.src.reviews = map[string]*Review{"team-ctx": rev}
	f.src.diffs = map[string][]DiffLine{"go/" + NewLine(evil).String(): {{Kind: DiffAdded, New: 1, Text: NewLine(evil), Warnings: []Line{NewLine("hidden: " + evil)}}}}
	m := onSources(f, 160, 40, false)
	press(m, kEnter)
	frames := []string{m.render()}
	press(m, srcKey("f"))
	frames = append(frames, m.render())
	for _, frame := range frames {
		checkFrame(t, frame, 160, 40)
		for _, seq := range []string{"\x1b[31mred", "\x1b]8;;https", "\x07", "\r"} {
			if strings.Contains(frame, seq) {
				t.Errorf("the frame has %q from the review", seq)
			}
		}
		if !strings.Contains(ansi.Strip(frame), `\u001b[31mred`) {
			t.Errorf("the escape isn't shown as an escape:\n%s", ansi.Strip(frame))
		}
	}
}

// The fetch shows progress; esc cancels it and nothing is accepted or
// dismissed.
func TestReviewCancel(t *testing.T) {
	f := newFake()
	f.src.wait = make(chan struct{})
	m := onSources(f, 120, 34, false)
	_, cmd := m.Update(kEnter)
	runQuick(m, cmd)
	if d := review(m); d == nil || d.state != reviewFetching || !strings.Contains(plainFrame(m), "Fetching team-ctx") {
		t.Fatalf("no progress while fetching:\n%s", plainFrame(m))
	}
	press(m, kEsc)
	if review(m) != nil {
		t.Fatal("esc doesn't close the review")
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		f.mu.Lock()
		n := f.src.cancelled
		f.mu.Unlock()
		if n > 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if f.src.cancelled == 0 {
		t.Error("esc doesn't cancel the fetch")
	}
	for _, c := range f.calls() {
		if !strings.HasPrefix(c, "review ") {
			t.Errorf("cancelling the fetch did %q", c)
		}
	}
}

// runQuick runs cmd as run does, but leaves a command that waits, such as
// a fetch the fake holds or a tick, running on its own.
func runQuick(m *model, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-done:
	case <-time.After(50 * time.Millisecond):
		return
	}
	switch msg := msg.(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			runQuick(m, c)
		}
	case tea.QuitMsg, nil:
	default:
		_, next := m.Update(msg)
		runQuick(m, next)
	}
}

// A fetch that fails, for example on a passphrase git can't ask for,
// says so, without a command to run; the app keeps working.
func TestReviewFetchFails(t *testing.T) {
	f := newFake()
	f.src.reviewErr = errors.New("git fetch: Permission denied (publickey)")
	m := onSources(f, 120, 34, false)
	press(m, kEnter)
	s := dialogText(m)
	for _, want := range []string{"Permission denied (publickey)", "Git doesn't ask for passwords or passphrases here", "r Review again"} {
		if !strings.Contains(s, want) {
			t.Errorf("the failed review doesn't show %q:\n%s", want, s)
		}
	}
	press(m, srcKey("a"), srcKey("q"))
	if slices.ContainsFunc(f.calls(), func(c string) bool { return strings.HasPrefix(c, "accept") }) {
		t.Error("a failed review accepted")
	}
	press(m, kEsc, kDown)
	if review(m) != nil || m.screens[Sources].(*sourcesScreen).sel != 1 {
		t.Error("the app doesn't keep working after a failed review")
	}
}

// An up-to-date source opens no review: the screen says so.
func TestReviewUpToDate(t *testing.T) {
	f := newFake()
	f.src.reviews = map[string]*Review{"team-ctx": {Name: "team-ctx", Follows: NewLine("branch main"), Commit: NewLine("3f2a91c"), UpToDate: true}}
	m := onSources(f, 120, 34, false)
	press(m, kEnter)
	if review(m) != nil {
		t.Fatal("an up-to-date source opens a review")
	}
	if s := plainFrame(m); !strings.Contains(s, "team-ctx is up to date (branch main at 3f2a91c)") {
		t.Errorf("the screen doesn't say the source is up to date:\n%s", s)
	}
}

// a accepts the reviewed commit; the dialog closes and the row shows it.
func TestReviewAccept(t *testing.T) {
	f := newFake()
	m := onSources(f, 120, 34, false)
	press(m, kEnter, srcKey("a"))
	if review(m) != nil {
		t.Fatal("the review stays open after accepting")
	}
	if got := f.calls(); !slices.Equal(got, []string{"review team-ctx", "accept team-ctx 8b01d77"}) {
		t.Errorf("calls %q", got)
	}
	s := plainFrame(m)
	if !strings.Contains(s, "accepted team-ctx 8b01d77") || !strings.Contains(s, "accepted 8b01d77") {
		t.Errorf("Sources doesn't show the accept:\n%s", s)
	}
}

// A stale accept shows the error and offers a new review, not another
// accept.
func TestReviewAcceptStale(t *testing.T) {
	f := newFake()
	f.src.acceptErr = errors.New("team-ctx changed since you reviewed it; review it again")
	m := onSources(f, 120, 34, false)
	press(m, kEnter, srcKey("a"))
	s := plainFrame(m)
	if review(m) == nil || !strings.Contains(s, "team-ctx changed since you reviewed it; review it again") || strings.Contains(s, "Accept commit") {
		t.Fatalf("a stale accept:\n%s", s)
	}
	press(m, srcKey("a"))
	f.mu.Lock()
	f.src.acceptErr = nil
	f.mu.Unlock()
	press(m, srcKey("r"), srcKey("a"))
	want := []string{"review team-ctx", "accept team-ctx 8b01d77", "review team-ctx", "accept team-ctx 8b01d77"}
	if got := f.calls(); !slices.Equal(got, want) {
		t.Errorf("calls %q, want %q", got, want)
	}
}

// esc closes the review without accepting or dismissing.
func TestReviewEscWritesNothing(t *testing.T) {
	f := newFake()
	m := onSources(f, 120, 34, false)
	press(m, kEnter, kEsc)
	if review(m) != nil {
		t.Fatal("esc doesn't close the review")
	}
	if got := f.calls(); !slices.Equal(got, []string{"review team-ctx"}) {
		t.Errorf("calls %q", got)
	}
}

// D dismisses the reviewed commit; when a check found a newer one, it
// dismisses nothing and offers to review that one.
func TestReviewDismiss(t *testing.T) {
	f := newFake()
	m := onSources(f, 120, 34, false)
	press(m, kEnter, srcKey("D"))
	if review(m) != nil || !strings.Contains(plainFrame(m), "dismissed 8b01d77; you keep 3f2a91c") {
		t.Errorf("dismiss:\n%s", plainFrame(m))
	}

	f = newFake()
	f.src.newer = NewLine("c94e2a0")
	m = onSources(f, 120, 34, false)
	press(m, kEnter, srcKey("D"))
	s := plainFrame(m)
	if review(m) == nil || !strings.Contains(s, "8b01d77 is not dismissed: a check found a newer commit of team-ctx, c94e2a0. r reviews it.") || strings.Contains(s, "D  Dismiss") {
		t.Errorf("dismiss with a newer commit:\n%s", s)
	}
	press(m, srcKey("a"))
	if got := f.calls(); !slices.Equal(got, []string{"review team-ctx", "dismiss team-ctx 8b01d77", "accept team-ctx 8b01d77"}) {
		t.Errorf("a after a refused dismiss: calls %q", got)
	}
}

// No dismiss for a new source or a changed ref, and no accept for an
// incomplete review.
func TestReviewOffers(t *testing.T) {
	f := newFake()
	rev := fakeReview()
	rev.Kind, rev.CanDismiss, rev.Old = ReviewFirst, false, Line{}
	f.src.reviews = map[string]*Review{"team-ctx": rev}
	m := onSources(f, 120, 34, false)
	press(m, kEnter, srcKey("D"))
	s := plainFrame(m)
	if strings.Contains(s, "Dismiss") || !strings.Contains(s, "accepting it accepts the first version") {
		t.Errorf("first version:\n%s", s)
	}

	rev = fakeReview()
	rev.Err = NewLine("git diff: signal: killed")
	f = newFake()
	f.src.reviews = map[string]*Review{"team-ctx": rev}
	m = onSources(f, 120, 34, false)
	press(m, kEnter, srcKey("a"), srcKey("D"))
	s = plainFrame(m)
	if strings.Contains(s, "Accept commit") || !strings.Contains(s, "The review is incomplete, so it can't be accepted: git diff: signal: killed") {
		t.Errorf("incomplete review:\n%s", s)
	}
	if got := f.calls(); !slices.Equal(got, []string{"review team-ctx"}) {
		t.Errorf("calls %q", got)
	}
}

// The header notes of the CLI: a force-push, a moved tag, a changed ref.
func TestReviewHeaderNotes(t *testing.T) {
	for _, tc := range []struct {
		set  func(*Review)
		want string
	}{
		{func(r *Review) { r.ForcePushed = true }, "8b01d77 doesn't continue 3f2a91c: the branch was force-pushed"},
		{func(r *Review) { r.TagMoved, r.Follows = true, NewLine("tag v1.4.0") }, "The tag v1.4.0 moved: it was at 3f2a91c, it is at 8b01d77 now"},
		{func(r *Review) { r.RefChanged, r.WasRef = true, NewLine("branch main") }, "ctxtra.lock has 3f2a91c accepted for branch main"},
		{func(r *Review) { r.Kind, r.Was = ReviewNewSource, NewLine("repo github.com/acme/old") }, "A new source: ctxtra.lock has a commit accepted for repo github.com/acme/old"},
	} {
		f := newFake()
		rev := fakeReview()
		tc.set(rev)
		f.src.reviews = map[string]*Review{"team-ctx": rev}
		m := onSources(f, 120, 34, false)
		press(m, kEnter)
		if s := dialogFrom(m, paneX(120)); !strings.Contains(s, tc.want) {
			t.Errorf("no %q:\n%s", tc.want, plainFrame(m))
		}
	}
}

// c checks the selected source; a moved tag shows on its card, and Sources
// counts it.
func TestSourcesCheckNow(t *testing.T) {
	f := newFake()
	f.src.found = NewLine("c94e2a0")
	f.snap.Sources.Sources[1].State, f.snap.Sources.Sources[1].CheckErr = SourceUpToDate, Line{}
	m := onSources(f, 120, 34, false)
	before := m.counts
	press(m, kDown, srcKey("c"))
	if got := f.calls(); !slices.Equal(got, []string{"check security-kit"}) {
		t.Errorf("calls %q", got)
	}
	s := plainFrame(m)
	if !strings.Contains(s, "→ c94e2a0") || !strings.Contains(s, "checked security-kit: its newest commit is c94e2a0") {
		t.Errorf("after the check:\n%s", s)
	}
	moved := func(it Item) bool { return it.Title.String() == "Review update · security-kit" }
	if !slices.ContainsFunc(attention(m.snap), moved) || m.counts[Sources] != before[Sources]+1 {
		t.Errorf("counts %v, before the check %v", m.counts, before)
	}

	// No check for a rev source: its row says why.
	f = newFake()
	f.snap.Sources.Sources[2].Rev, f.snap.Sources.Sources[2].CanCheck, f.snap.Sources.Sources[2].Follows = true, false, NewLine("rev 1a2b3c4")
	f.snap.Sources.Sources[2].ChecksOff = false
	m = onSources(f, 120, 34, false)
	press(m, kDown, kDown, srcKey("c"))
	if len(f.calls()) > 0 || !strings.Contains(plainFrame(m), "changes only when you edit rev") {
		t.Errorf("rev source: calls %q\n%s", f.calls(), plainFrame(m))
	}
}

// t opens the trust dialog with the folder and remotes; confirming
// trusts them. When the remotes changed meanwhile, nothing is trusted and
// the dialog shows the new ones.
func TestSourcesTrust(t *testing.T) {
	f := newFake()
	f.src.moved = true
	m := onSources(f, 120, 34, false)
	press(m, kDown, kDown, kDown, kDown, srcKey("t"))
	s := dialogText(m)
	if !strings.Contains(plainFrame(m), "╭─ Trust notes ─") {
		t.Errorf("no trust dialog:\n%s", plainFrame(m))
	}
	for _, want := range []string{"git@github.com:me/notes.git", "without review"} {
		if !strings.Contains(s, want) {
			t.Errorf("trust dialog without %q:\n%s", want, s)
		}
	}
	press(m, kEnter)
	s = dialogText(m)
	if len(f.src.trusted) > 0 || !strings.Contains(s, "git@github.com:other/notes.git") || !strings.Contains(s, "nothing was trusted") {
		t.Errorf("remote changed while the dialog was open:\n%s", s)
	}
	press(m, srcKey("t"))
	if !slices.Equal(f.src.trusted, []string{"git@github.com:other/notes.git"}) || len(m.dialogs) > 0 {
		t.Errorf("trusted %q, dialogs %d", f.src.trusted, len(m.dialogs))
	}
	if s := plainFrame(m); !strings.Contains(s, "trusted notes") {
		t.Errorf("no note after trusting:\n%s", s)
	}
}

// D downloads the selected source only.
func TestSourcesDownload(t *testing.T) {
	f := newFake()
	f.snap.Sources.Sources[0].Missing, f.snap.Sources.Sources[1].Missing = true, true
	m := onSources(f, 120, 34, false)
	press(m, srcKey("D"))
	if got := f.calls(); !slices.Equal(got, []string{"download team-ctx"}) {
		t.Errorf("calls %q", got)
	}
	if s := plainFrame(m); !strings.Contains(s, "team-ctx: downloaded 3f2a91c (the commit in ctxtra.lock)") {
		t.Errorf("no note after the download:\n%s", s)
	}
}

// A near-limit review: many files with many short lines. Scrolling,
// resizing and cancelling stay quick, and only the visible rows are
// drawn.
func TestReviewNearLimit(t *testing.T) {
	f := newFake()
	rev := fakeReview()
	rev.Files = nil
	for i := range 3000 {
		rev.Files = append(rev.Files, ReviewFile{Path: NewLine(fmt.Sprintf("skills/s%04d/SKILL.md", i)), Status: 'A', Added: 2000})
	}
	f.src.reviews = map[string]*Review{"team-ctx": rev}
	lines := make([]DiffLine, 200000)
	for i := range lines {
		lines[i] = DiffLine{Kind: DiffAdded, New: i + 1, Text: NewLine("x")}
	}
	f.src.diffs = map[string][]DiffLine{"skills/s0000/SKILL.md": lines}
	m := onSources(f, 120, 34, false)
	start := time.Now()
	press(m, kEnter)
	for range 200 {
		press(m, kHalfDown)
		m.render()
	}
	m.Update(tea.WindowSizeMsg{Width: 90, Height: 26})
	m.render()
	press(m, srcKey("G"))
	m.render()
	press(m, kEsc)
	if d := time.Since(start); !raceEnabled && d > 5*time.Second {
		t.Errorf("scrolling, resizing and closing a near-limit review took %v", d)
	}
	if review(m) != nil {
		t.Error("esc doesn't close the near-limit review")
	}
}

// The app runs the review end to end through Bubble Tea.
func TestReviewRun(t *testing.T) {
	f := newFake()
	m := newModel(&app{backend: f, ctx: context.Background(), now: func() time.Time { return now }}, true)
	tm := teatest.NewTestModel(t, m, teatest.WithInitialTermSize(120, 34))
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return strings.Contains(string(b), "5 sources") }, teatest.WithDuration(5*time.Second))
	tm.Send(kTab)
	tm.Send(kEnter)
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return strings.Contains(string(b), "Accept commit") }, teatest.WithDuration(5*time.Second))
	tm.Send(srcKey("a"))
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return strings.Contains(string(b), "accepted team-ctx") }, teatest.WithDuration(5*time.Second))
	tm.Send(kQ)
	tm.WaitFinished(t, teatest.WithFinalTimeout(5*time.Second))
	if got := f.calls(); !slices.Equal(got, []string{"review team-ctx", "accept team-ctx 8b01d77"}) {
		t.Errorf("calls %q", got)
	}
}

// A diff read after the dialog was drawn shows when it arrives.
func TestReviewDiffAfterDraw(t *testing.T) {
	m := onSources(newFake(), 120, 34, false)
	press(m, kEnter, kDown)
	d := review(m)
	cmd, _ := d.Update(srcKey("n"))
	if s := dialogFrom(m, paneX(120)); !strings.Contains(s, "reading the diff…") {
		t.Fatalf("the next file's diff is shown before it is read:\n%s", s)
	}
	_, next := m.Update(cmd())
	run(m, next)
	if s := dialogFrom(m, paneX(120)); strings.Contains(s, "reading the diff…") || !strings.Contains(s, "name: deploy") {
		t.Errorf("the diff isn't shown once read:\n%s", plainFrame(m))
	}
}

// A file whose diff can't be read keeps the review from being accepted
// or dismissed, also after moving to another file; r reviews again.
func TestReviewDiffFails(t *testing.T) {
	f := newFake()
	diffs := fakeDiffs()
	delete(diffs, "skills/deploy/SKILL.md")
	f.src.diffs = diffs
	m := onSources(f, 120, 34, false)
	press(m, kEnter, srcKey("n"), srcKey("n"), srcKey("a"), srcKey("D"))
	if got := f.calls(); !slices.Equal(got, []string{"review team-ctx"}) {
		t.Errorf("calls %q", got)
	}
	s := dialogText(m)
	if !strings.Contains(s, "can't read the diff of skills/deploy/SKILL.md") || !strings.Contains(s, "r Review again") || strings.Contains(s, "Accept commit") {
		t.Errorf("a review with a file it can't show can be decided:\n%s", plainFrame(m))
	}
	f.src.diffs = nil
	press(m, srcKey("r"), srcKey("a"))
	if got := f.calls(); !slices.Equal(got, []string{"review team-ctx", "review team-ctx", "accept team-ctx 8b01d77"}) {
		t.Errorf("calls %q", got)
	}
}

// The review's fetch starts once its dialog is open, so that a quick
// result reaches it.
func TestReviewOpensBeforeFetch(t *testing.T) {
	m := onSources(newFake(), 120, 34, false)
	_, cmd := m.Update(kEnter)
	msg, ok := cmd().(openDialogMsg)
	if !ok || msg.then == nil {
		t.Fatalf("enter gives %T, want the dialog that then fetches", msg)
	}
}

// A trust dialog with more remotes than fit: t shows the rest before it
// trusts.
func TestTrustManyRemotes(t *testing.T) {
	f := newFake()
	for i := range 30 {
		f.src.remotes = append(f.src.remotes, fmt.Sprintf("git@github.com:me/notes-%02d.git", i))
	}
	m := onSources(f, 90, 26, false)
	press(m, kDown, kDown, kDown, kDown, srcKey("t"))
	if s := dialogText(m); strings.Contains(s, "notes-29") || !strings.Contains(s, "t Show the rest") {
		t.Fatalf("the dialog shows every remote at 90×26:\n%s", plainFrame(m))
	}
	press(m, srcKey("t"))
	for len(f.src.trusted) == 0 && !strings.Contains(dialogText(m), "t Trust") {
		press(m, srcKey("t"))
	}
	if len(f.src.trusted) > 0 || !strings.Contains(dialogText(m), "notes-29") {
		t.Fatalf("trusted before the last remote was shown:\n%s", plainFrame(m))
	}
	press(m, srcKey("t"))
	if len(f.src.trusted) != 30 {
		t.Errorf("trusted %d remotes", len(f.src.trusted))
	}
}

// G jumps to the end of the trust dialog, but the remotes it skips don't
// count as shown: t shows them before it trusts.
func TestTrustSkippedRemotes(t *testing.T) {
	f := newFake()
	for i := range 60 {
		f.src.remotes = append(f.src.remotes, fmt.Sprintf("git@github.com:me/notes-%02d.git", i))
	}
	m := onSources(f, 90, 26, false)
	press(m, kDown, kDown, kDown, kDown, srcKey("t"))
	seen := dialogText(m)
	press(m, srcKey("G"))
	if s := dialogText(m); !strings.Contains(s, "notes-59") || !strings.Contains(s, "t Show the rest") {
		t.Fatalf("after G:\n%s", plainFrame(m))
	}
	for range 20 {
		press(m, srcKey("t"))
		if len(f.src.trusted) > 0 {
			break
		}
		seen += dialogText(m)
	}
	for _, r := range f.src.remotes {
		if !strings.Contains(seen, r) {
			t.Errorf("trusted before %s was shown", r)
		}
	}
	if len(f.src.trusted) != 60 {
		t.Errorf("trusted %d remotes", len(f.src.trusted))
	}
}

// A line of megabytes wraps quickly and keeps every character.
func TestWrapLongLine(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("abcdefghij", 2<<20) + " end"
	start := time.Now()
	rows := wrapCells(long, 77)
	if took := time.Since(start); !raceEnabled && took > 5*time.Second {
		t.Errorf("wrapping took %v", took)
	}
	if strings.Join(rows, "") != long {
		t.Error("wrapping changed the line")
	}
	for _, r := range rows {
		if ansi.StringWidth(r) > 77 {
			t.Fatalf("a row of %d cells", ansi.StringWidth(r))
		}
	}
	l := layoutDiff([]DiffLine{{Kind: DiffAdded, New: 1, Text: NewLine(long)}}, 90)
	if l.rows() != len(rows) {
		t.Errorf("%d rows, wrapped %d", l.rows(), len(rows))
	}
}

// A long fetch error is cut before the note about passwords.
func TestReviewLongFetchError(t *testing.T) {
	f := newFake()
	f.src.reviewErr = errors.New("git fetch: " + strings.Repeat("remote: something went wrong ", 60))
	m := onSources(f, 90, 26, false)
	press(m, kEnter)
	if s := dialogText(m); !strings.Contains(s, "Git doesn't ask for passwords or passphrases here") {
		t.Errorf("no note after a long error:\n%s", plainFrame(m))
	}
}

// The header wraps a long repository and names the subdir; a long path
// of a file nobody uses wraps whole.
func TestReviewLongNames(t *testing.T) {
	f := newFake()
	rev := fakeReview()
	rev.Repo = NewLine("https://git.example.com/" + strings.Repeat("group/", 20) + "team-ctx.git")
	rev.Subdir = NewLine("agents/shared")
	long := "M skills/" + strings.Repeat("very-long-folder-name/", 8) + "SKILL.md"
	rev.Other[0].Describe = NewLine(long)
	f.src.reviews = map[string]*Review{"team-ctx": rev}
	m := onSources(f, 90, 26, false)
	press(m, kEnter)
	s := strings.ReplaceAll(dialogText(m), " ", "")
	if !strings.Contains(s, strings.ReplaceAll(rev.Repo.String()+" · subdir agents/shared", " ", "")) {
		t.Errorf("the header is cut:\n%s", plainFrame(m))
	}
	other := ansi.Strip(strings.Join((&otherFilesDialog{rev: rev}).View(theme.Plain(), 60, 40), ""))
	if !strings.Contains(strings.ReplaceAll(other, " ", ""), strings.ReplaceAll(long, " ", "")) {
		t.Errorf("a long path is cut:\n%s", other)
	}
}

// A diff read that ends after r started a new review is dropped, and a
// review whose shown diff is still read can't be decided.
func TestReviewDiffReadOverlaps(t *testing.T) {
	f := newFake()
	rev := fakeReview()
	f.src.reviews = map[string]*Review{"team-ctx": rev}
	m := onSources(f, 120, 34, false)
	press(m, kEnter)
	d := review(m)
	d.Update(srcKey("n"))
	gen := d.diffGen
	press(m, srcKey("a"), srcKey("D"))
	if got := f.calls(); !slices.Equal(got, []string{"review team-ctx"}) {
		t.Errorf("decided while the diff is read: %q", got)
	}
	d.stale = true
	d.Update(srcKey("r"))
	m.Update(reviewDiffMsg{d: d, gen: gen, err: errors.New("read failed")})
	if d.rev != nil || d.unread != "" {
		t.Errorf("the read of the earlier review was taken: %+v", d.unread)
	}
}

// A failed dismiss leaves only r; the diff's line numbers widen past four
// digits; a path that fills the pane leaves the last diff row reachable;
// a long diff error keeps the buttons.
func TestReviewEdges(t *testing.T) {
	t.Run("failed dismiss", func(t *testing.T) {
		f := newFake()
		f.src.dismissErr = errors.New("team-ctx changed since the update was found; nothing dismissed")
		m := onSources(f, 120, 34, false)
		press(m, kEnter, srcKey("D"))
		if s := dialogText(m); strings.Contains(s, "D Dismiss") || !strings.Contains(s, "r Review again") {
			t.Errorf("after a failed dismiss:\n%s", plainFrame(m))
		}
	})
	t.Run("wide line numbers", func(t *testing.T) {
		f := newFake()
		f.src.diffs = map[string][]DiffLine{"go/style.md": {{Kind: DiffAdded, New: 123456, Text: NewLine("the end of the line")}}}
		m := onSources(f, 120, 34, false)
		press(m, kEnter, kDown)
		if s := plainFrame(m); !strings.Contains(s, "123456  + the end of the line") {
			t.Errorf("wide line numbers:\n%s", s)
		}
	})
	t.Run("long path", func(t *testing.T) {
		f := newFake()
		rev := fakeReview()
		rev.Files = []ReviewFile{{Path: NewLine("skills/" + strings.Repeat("p", 50)), Status: 'A', Added: 30}}
		rev.Other = nil
		f.src.reviews = map[string]*Review{"team-ctx": rev}
		var lines []DiffLine
		for i := range 30 {
			lines = append(lines, DiffLine{Kind: DiffAdded, New: i + 1, Text: NewLine(fmt.Sprintf("line %d", i+1))})
		}
		f.src.diffs = map[string][]DiffLine{rev.Files[0].Path.String(): lines}
		m := onSources(f, 120, 34, false)
		press(m, kEnter, kDown, kTab, srcKey("G"))
		if s := dialogText(m); !strings.Contains(s, "+ line 30") {
			t.Errorf("the last line can't be reached:\n%s", plainFrame(m))
		}
	})
	t.Run("long diff error", func(t *testing.T) {
		m := onSources(newFake(), 90, 26, false)
		press(m, kEnter, kDown)
		d := review(m)
		d.Update(reviewDiffMsg{d: d, gen: d.diffGen, err: errors.New(strings.Repeat("git diff failed badly ", 80))})
		if s := plainFrame(m); !strings.Contains(s, "r  Review again") {
			t.Errorf("no button after a long diff error:\n%s", s)
		}
	})
}

// The trust dialog shows a remote's spaces as trust records them.
func TestTrustKeepsSpaces(t *testing.T) {
	f := newFake()
	f.src.remotes = []string{"/srv/team  notes.git"}
	m := onSources(f, 120, 34, false)
	press(m, kDown, kDown, kDown, kDown, srcKey("t"))
	if s := plainFrame(m); !strings.Contains(s, "/srv/team  notes.git") {
		t.Errorf("the remote's spaces aren't kept:\n%s", s)
	}
}

// esc doesn't close a trust dialog while it writes; a dialog closes also
// when another opened above it; a long source name leaves the commits
// readable.
func TestSourcesDialogEdges(t *testing.T) {
	t.Run("esc while trusting", func(t *testing.T) {
		m := onSources(newFake(), 120, 34, false)
		press(m, kDown, kDown, kDown, kDown, srcKey("t"))
		d, ok := m.dialogs[len(m.dialogs)-1].(*trustDialog)
		if !ok {
			t.Fatal("no trust dialog")
		}
		d.busy = true
		press(m, kEsc)
		if len(m.dialogs) != 1 {
			t.Error("esc closed the dialog while it trusts")
		}
	})
	t.Run("close under another", func(t *testing.T) {
		m := onSources(newFake(), 120, 34, false)
		a, b := &otherFilesDialog{rev: fakeReview()}, &otherFilesDialog{rev: fakeReview()}
		run(m, openDialog(a))
		run(m, openDialog(b))
		run(m, closeDialog(a))
		if len(m.dialogs) != 1 || m.dialogs[0] != b {
			t.Errorf("dialogs %v", m.dialogs)
		}
	})
	t.Run("long name", func(t *testing.T) {
		f := newFake()
		rev := fakeReview()
		rev.Name = strings.Repeat("n", 64)
		f.src.reviews = map[string]*Review{"team-ctx": rev}
		m := onSources(f, 90, 26, false)
		press(m, kEnter)
		if s := dialogText(m); !strings.Contains(s, "3f2a91c → 8b01d77") {
			t.Errorf("the commits are cut:\n%s", plainFrame(m))
		}
	})
}

// BINDINGS shows the names that fit and +N for the others; the card lists
// them all.
func TestSourcesBindings(t *testing.T) {
	m := onSources(newFake(), 120, 34, false)
	s := plainFrame(m)
	for _, want := range []string{"BINDINGS", "go-repos, review", "infra", "everywhere", "used by   bindings go-repos, review"} {
		if !strings.Contains(s, want) {
			t.Errorf("Sources doesn't show %q:\n%s", want, s)
		}
	}
	for _, tc := range []struct {
		names []string
		w     int
		want  string
	}{
		{nil, 12, ""},
		{[]string{"a", "b"}, 12, "a, b"},
		{[]string{"go-repos", "review", "infra"}, 12, "go-repos +2"},
		{[]string{"a-very-long-binding", "b"}, 12, "a-very-l… +1"},
		{[]string{"a-very-long-binding"}, 12, "a-very-long…"},
	} {
		if got := bindingsCell(lines(tc.names...), tc.w); got != tc.want || theme.Width(got) > tc.w {
			t.Errorf("bindingsCell(%q, %d) = %q, want %q", tc.names, tc.w, got, tc.want)
		}
	}
}

// x lists what goes; esc changes nothing, and x again removes it.
func TestSourcesRemove(t *testing.T) {
	f := newFake()
	m := onSources(f, 120, 34, false)
	press(m, srcKey("x"))
	if !strings.Contains(plainFrame(m), "╭─ Remove team-ctx ─") {
		t.Fatalf("no remove dialog:\n%s", plainFrame(m))
	}
	s := dialogText(m)
	for _, want := range []string{"✕ source team-ctx git@github.com:acme/team-ctx.git", "− binding go-repos collections team-ctx:essentials instructions team-ctx:go/style.md",
		"✕ binding review nothing else is left in it", "Its accepted commit goes from ctxtra.lock", "esc Cancel", "x Remove"} {
		if !strings.Contains(s, want) {
			t.Errorf("remove dialog without %q:\n%s", want, s)
		}
	}
	press(m, kEsc)
	if len(m.dialogs) > 0 || len(f.calls()) > 0 || len(m.snap.Sources.Sources) != 5 {
		t.Fatalf("esc: dialogs %d, calls %q", len(m.dialogs), f.calls())
	}
	// The dialog removes only after it showed its last row.
	press(m, srcKey("x"))
	plainFrame(m)
	press(m, srcKey("x"))
	if !slices.Equal(f.src.removed, []string{"team-ctx"}) || len(m.dialogs) > 0 {
		t.Fatalf("removed %q, dialogs %d", f.src.removed, len(m.dialogs))
	}
	s = plainFrame(m)
	if !strings.Contains(s, "removed source team-ctx and every part of the config that named it") || strings.Contains(s, "team-ctx  ") {
		t.Errorf("after the remove:\n%s", s)
	}
}

// A remove whose source or uses changed while the dialog was open removes
// nothing and shows them as they are now.
func TestSourcesRemoveChanged(t *testing.T) {
	f := newFake()
	f.src.usesMoved = true
	m := onSources(f, 120, 34, false)
	press(m, srcKey("x"))
	plainFrame(m)
	press(m, kEnter)
	s := dialogText(m)
	if len(f.src.removed) > 0 || !strings.Contains(s, "nothing was removed") || !strings.Contains(s, "binding infra skills team-ctx:deploy") ||
		!strings.Contains(s, "source team-ctx ~/replacement") || !strings.Contains(s, "Its folder stays on disk") {
		t.Fatalf("uses changed while the dialog was open:\n%s", s)
	}
	press(m, srcKey("x"))
	if !slices.Equal(f.src.removed, []string{"team-ctx"}) {
		t.Errorf("removed %q", f.src.removed)
	}
}

// s lists the skills of the selected source with their descriptions and
// notes; esc closes the list. A source that isn't read has no s.
func TestSourcesSkills(t *testing.T) {
	f := newFake()
	m := onSources(f, 120, 34, false)
	press(m, srcKey("s"))
	if !strings.Contains(plainFrame(m), "╭─ Skills · team-ctx ─") {
		t.Fatalf("no skills dialog:\n%s", plainFrame(m))
	}
	s := dialogText(m)
	for _, want := range []string{"At the accepted commit 3f2a91c.", "Skills 5", "deploy Deploy a service to staging", "go-style Review Go code",
		"scratch no description"} {
		if !strings.Contains(s, want) {
			t.Errorf("skills dialog without %q:\n%s", want, s)
		}
	}
	press(m, kEsc)
	if len(m.dialogs) > 0 || !slices.Equal(f.calls(), []string{"skills team-ctx"}) {
		t.Fatalf("esc: dialogs %d, calls %q", len(m.dialogs), f.calls())
	}

	press(m, kDown, kDown, kDown, srcKey("s"))
	s = dialogText(m)
	for _, want := range []string{"Read live from ~/dev/dotfiles.", "Skills 1", "commit Write a commit message",
		"· skills/notes-sync: its SKILL.md marks it as internal", "⚠ skills/broken: a session would refuse its SKILL.md"} {
		if !strings.Contains(s, want) {
			t.Errorf("skills of dotfiles without %q:\n%s", want, s)
		}
	}
	press(m, kEsc, kUp, srcKey("s"))
	if s := dialogText(m); !strings.Contains(s, "Skills 0 openspec offers no skills.") {
		t.Errorf("skills of openspec:\n%s", s)
	}

	press(m, kEsc, kDown, kDown, srcKey("s"))
	if len(m.dialogs) > 0 || slices.Contains(f.calls(), "skills notes") {
		t.Errorf("s on notes, which isn't read: dialogs %d, calls %q", len(m.dialogs), f.calls())
	}
}

// The list shows that it reads, and why it can't.
func TestSourcesSkillsStates(t *testing.T) {
	m := onSources(newFake(), 120, 34, false)
	run(m, openDialog(&offerDialog{name: "team-ctx", src: m.snap.Sources.Sources[0], loading: true}))
	if s := dialogText(m); !strings.Contains(s, "Reading its skills…") {
		t.Errorf("loading:\n%s", s)
	}

	f := newFake()
	f.src.offerErr = errors.New("ctxtra.lock has no accepted commit of it")
	m = onSources(f, 120, 34, false)
	press(m, srcKey("s"))
	if s := dialogText(m); !strings.Contains(s, "✕ Can't read its skills: ctxtra.lock has no accepted commit of it") {
		t.Errorf("failed read:\n%s", s)
	}
}

// A long list scrolls, and nothing in it is cut.
func TestSourcesSkillsScroll(t *testing.T) {
	f := newFake()
	o := &SourceOffer{}
	for i := range 40 {
		o.Skills = append(o.Skills, OfferedSkill{Name: NewLine(fmt.Sprintf("skill-%02d", i)), Description: NewLine("Does task " + strconv.Itoa(i) + ".")})
	}
	o.Skills = append(o.Skills, OfferedSkill{Name: NewLine(strings.Repeat("n", 64)), Description: NewLine(strings.Repeat("word ", 60))})
	f.src.offers = map[string]*SourceOffer{"team-ctx": o}
	m := onSources(f, 90, 26, false)
	press(m, srcKey("s"))
	checkFrame(t, m.render(), 90, 26)
	s := dialogText(m)
	if !strings.Contains(s, "skill-00 Does task 0.") || strings.Contains(s, "skill-39") || !strings.Contains(s, "rows 1–") {
		t.Fatalf("first page:\n%s", s)
	}
	for range 30 {
		press(m, kHalfDown)
	}
	s = dialogText(m)
	// The long name wraps in its column, beside its description.
	name := 0
	for _, w := range strings.Fields(s) {
		if strings.Trim(w, "n") == "" {
			name += len(w)
		}
	}
	if !strings.Contains(s, "skill-39 Does task 39.") || name != 64 || strings.Count(s, "word") != 60 {
		t.Errorf("last page:\n%s", s)
	}
}
