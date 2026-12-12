package tui

import (
	"context"
	"fmt"
	"image/color"
	"sort"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ctxtra/ctxtra/internal/tui/theme"
)

// Review is the review of a new commit of a repo source: what source
// update --dry-run shows for it, as data.
type Review struct {
	Name string
	// Repo is the source's repository, Follows its branch, tag or rev.
	Repo, Follows Line
	Kind          ReviewKind
	// Old is the accepted commit the review compares with, short; empty
	// for a review from nothing. Commit is the reviewed commit, short.
	Old, Commit Line

	// Subdir is the source's subdir, empty for its whole repository.
	Subdir Line
	// UpToDate is set when there is nothing to review: Commit is the
	// accepted commit, or, with Unchanged, it changes nothing under Subdir
	// since Old.
	UpToDate, Unchanged bool

	// The header notes: the lock entry has another branch, tag or rev,
	// WasRef; the tag moved; the branch doesn't continue Old.
	RefChanged  bool
	WasRef      Line
	TagMoved    bool
	ForcePushed bool
	// Was is the lock entry of a new source: its address, ref and subdir.
	Was Line

	// Notes are what the commit changes besides files, in the CLI's
	// order: new errors, collections, repo sets, MCP servers.
	Notes []ReviewNote
	// Summary says why no file is shown, empty when files are.
	Summary Line
	// Files are the changed files the bindings use, then the files that
	// changed links newly reach; Other the changed files nobody uses.
	Files, Other []ReviewFile
	// Changed is the number of changed files the commit has.
	Changed int
	// Err is why the review is incomplete: it shows what it has, and it
	// can't be accepted.
	Err Line
	// CanDismiss is set when the commit can be dismissed: a new commit of
	// the source and ref the lock entry is about.
	CanDismiss bool
	// Token is the backend's own, for FileDiff, Accept and Dismiss.
	Token any
}

// ReviewKind is what a review compares.
type ReviewKind int

const (
	// ReviewUpdate is a new commit of the source the lock entry is about.
	ReviewUpdate ReviewKind = iota
	// ReviewFirst is a source without a lock entry: every file its
	// collections offer is shown.
	ReviewFirst
	// ReviewNewSource is a source whose address or subdir differs from
	// its lock entry's.
	ReviewNewSource
)

// Complete reports whether the whole review was built, so that it can be
// accepted.
func (r *Review) Complete() bool { return r.Err.Empty() }

// ReviewNote is one thing a commit changes besides files.
type ReviewNote struct {
	Severity Severity
	Text     Text
	// Definition is an MCP server's definition, for a note that names one
	// in Text.
	Definition Text
}

// Severity is how much a note needs the user.
type Severity int

const (
	Notice Severity = iota
	Warning
	Error
)

// ReviewFile is a changed file, or a file that a changed link reaches.
type ReviewFile struct {
	Path Line
	// Status is 'A' added, 'D' removed, 'M' changed or 'T' type changed;
	// Describe is the change in words, for a file listed by name.
	Status   byte
	Describe Line
	// Added and Removed count the diff's lines.
	Added, Removed int
	// Warnings counts its content warnings; Note says when it wasn't
	// checked or has more than are shown.
	Warnings int
	Note     Line
	// NewExec is set when the change makes it executable.
	NewExec bool
	// Linked is set for a file that a changed link newly reaches: Path is
	// the link the bindings use, Target the file it reaches.
	Linked bool
	Target Line
}

// DiffLine is one line of a file's diff, with the content warnings of the
// line it adds.
type DiffLine struct {
	Kind DiffKind
	// Old and New are its line numbers in each version, 0 for none.
	Old, New int
	Text     Line
	Warnings []Line
}

// DiffKind is what a diff line is.
type DiffKind int

const (
	DiffContext DiffKind = iota
	DiffAdded
	DiffRemoved
	// DiffHunk is a hunk header; DiffMeta a line of git's about the
	// file, such as its mode.
	DiffHunk
	DiffMeta
)

// The keys of the review dialog.
var (
	keyReviewScroll = key.NewBinding(key.WithKeys("up", "down", "k", "j"), key.WithHelp("↑↓", "scroll"))
	keyReviewSelect = key.NewBinding(key.WithKeys("up", "down", "k", "j"), key.WithHelp("↑↓", "select"))
	keyReviewPage   = key.NewBinding(key.WithKeys("pgup", "pgdown", "space"), key.WithHelp("pgup/pgdn", "page"))
	keyReviewTop    = key.NewBinding(key.WithKeys("g", "home"), key.WithHelp("g/G", "top/end"))
	keyReviewEnd    = key.NewBinding(key.WithKeys("G", "end"))
	keyNextFile     = key.NewBinding(key.WithKeys("n"), key.WithHelp("n/p", "next file"))
	keyPrevFile     = key.NewBinding(key.WithKeys("p"))
	keyOtherFiles   = key.NewBinding(key.WithKeys("f"), key.WithHelp("f", "unused files"))
	keyAccept       = key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "accept"))
	keyDismiss      = key.NewBinding(key.WithKeys("d"), key.WithHelp("d", "dismiss"))
	keyReviewAgain  = key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "review again"))
)

// reviewState is where a review dialog is.
type reviewState int

const (
	reviewFetching reviewState = iota
	reviewShown
	reviewFailed
	reviewAccepting
	reviewDismissing
)

// reviewFocus is the part of the review dialog that has the arrow keys.
type reviewFocus int

const (
	focusFiles reviewFocus = iota
	focusPane
)

// reviewDialog fetches a source, shows its review and accepts or dismisses
// the commit it reviewed. It has two parts: the list of the overview and
// the files, and the pane that shows the selected one: the header and what
// the commit changes, or the file's diff, which is read when it is shown.
// tab moves the focus between them. Only the visible rows are drawn.
type reviewDialog struct {
	a     *app
	name  string
	state reviewState
	// gen counts the fetches; a result of an earlier one is dropped.
	gen    int
	cancel context.CancelFunc
	spin   int

	rev *Review
	// err is why the fetch or the last action failed; stale is set after
	// a failed accept, which only a new review can fix.
	err   error
	stale bool
	// newer is a commit that a check found since the review: the dismiss
	// dismissed nothing.
	newer Line

	// focus is the part with the arrow keys. sel is the selected file, -1
	// for the overview; diff its lines once read, diffErr why they
	// couldn't be.
	focus   reviewFocus
	sel     int
	diffGen int
	// diffCancel stops the read of the diff shown before; diffW is the
	// width the diff was last drawn at, which a read lays its lines out
	// for.
	diffCancel context.CancelFunc
	diffW      int
	diff       []DiffLine
	diffOK     bool
	diffErr    error
	layout     diffLayout
	// unread is why a file's diff couldn't be read: the review can't be
	// accepted or dismissed until it is fetched again.
	unread string

	// off is the first row of the pane shown, listOff of the list; page
	// is the number of rows of the pane at the last draw.
	off, listOff, page int
	// wide is set when the terminal has room for the pane beside the
	// list.
	wide bool
	// preRows are the rows of preLines for preKey.
	preKey  preKey
	preRows []string
}

func newReviewDialog(a *app, name string) *reviewDialog {
	return &reviewDialog{a: a, name: name}
}

func (d *reviewDialog) Title() string { return "Review " + d.name }

// Width is the whole terminal but a margin; from 110 columns the pane
// is beside the list.
func (d *reviewDialog) Width(w int) int {
	d.wide = w >= 110
	return w - 6
}

func (d *reviewDialog) Keys() []key.Binding {
	switch d.state {
	case reviewFetching:
		return nil
	case reviewFailed:
		return []key.Binding{keyReviewAgain}
	}
	var ks []key.Binding
	if d.focus == focusFiles {
		ks = append(ks, keyReviewSelect, key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", strings.ToLower(d.paneName()))))
	} else {
		ks = append(ks, keyReviewScroll, keyReviewPage, keyReviewTop, key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "files")))
		if len(d.rev.Files) > 0 {
			ks = append(ks, keyNextFile)
		}
	}
	if len(d.rev.Other) > 0 {
		ks = append(ks, keyOtherFiles)
	}
	if d.canDismiss() {
		ks = append(ks, keyDismiss)
	}
	if d.canAccept() {
		ks = append(ks, keyAccept)
	}
	if d.again() {
		ks = append(ks, keyReviewAgain)
	}
	return ks
}

// decidable reports whether the review can be accepted or dismissed: it
// is complete and current, and the diff it shows was read.
func (d *reviewDialog) decidable() bool {
	return d.state == reviewShown && d.rev.Complete() && !d.stale && d.unread == "" && (d.sel < 0 || d.diffOK)
}

func (d *reviewDialog) canAccept() bool { return d.decidable() }

func (d *reviewDialog) canDismiss() bool {
	return d.decidable() && d.rev.CanDismiss && d.newer.Empty()
}

// again reports whether r reviews again: the review can't be decided as it is.
func (d *reviewDialog) again() bool {
	return d.stale || !d.newer.Empty() || !d.rev.Complete() || d.unread != ""
}

// The messages of a review dialog.
type (
	reviewMsg struct {
		d   *reviewDialog
		gen int
		rev *Review
		err error
	}
	reviewTickMsg struct {
		d   *reviewDialog
		gen int
	}
	reviewDiffMsg struct {
		d      *reviewDialog
		gen    int
		lines  []DiffLine
		layout diffLayout
		err    error
	}
	acceptDoneMsg struct {
		d    *reviewDialog
		warn Line
		err  error
	}
	dismissDoneMsg struct {
		d     *reviewDialog
		newer Line
		err   error
	}
)

// fetch starts the review's fetch, and its spinner.
func (d *reviewDialog) fetch() tea.Cmd {
	if d.cancel != nil {
		d.cancel()
	}
	ctx, cancel := context.WithCancel(d.a.ctx)
	d.gen++
	d.diffGen++
	d.state, d.cancel, d.spin = reviewFetching, cancel, 0
	d.rev, d.err, d.stale, d.newer, d.unread = nil, nil, false, Line{}, ""
	d.focus, d.sel, d.diff, d.diffOK, d.diffErr, d.off, d.listOff = focusFiles, -1, nil, false, nil, 0, 0
	b, name, gen := d.a.backend, d.name, d.gen
	return tea.Batch(func() tea.Msg {
		rev, err := b.Review(ctx, name)
		return reviewMsg{d, gen, rev, err}
	}, d.tick())
}

func (d *reviewDialog) tick() tea.Cmd {
	gen := d.gen
	return tea.Tick(120*time.Millisecond, func(time.Time) tea.Msg { return reviewTickMsg{d, gen} })
}

// Close stops the fetch: esc while it runs cancels it, and what was
// fetched stays in the cache.
func (d *reviewDialog) Close() tea.Cmd {
	if d.cancel != nil {
		d.cancel()
	}
	if d.diffCancel != nil {
		d.diffCancel()
	}
	return nil
}

// loadDiff reads the diff of the selected file.
// The read lays the lines out too, away from the UI, for the width the
// diff was drawn at; one read at a time.
func (d *reviewDialog) loadDiff() tea.Cmd {
	d.diffGen++
	if d.diffCancel != nil {
		d.diffCancel()
	}
	d.diff, d.diffOK, d.diffErr, d.layout = nil, false, nil, diffLayout{}
	if d.sel < 0 {
		return nil
	}
	ctx, cancel := context.WithCancel(d.a.ctx)
	d.diffCancel = cancel
	b, rev, i, gen, w := d.a.backend, d.rev, d.sel, d.diffGen, d.diffW
	return func() tea.Msg {
		defer cancel()
		lines, err := b.FileDiff(ctx, rev, i)
		var l diffLayout
		if err == nil && w > 0 {
			l = layoutDiff(lines, w)
		}
		return reviewDiffMsg{d, gen, lines, l, err}
	}
}

func (d *reviewDialog) Update(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case reviewTickMsg:
		if msg.d != d || msg.gen != d.gen || d.state != reviewFetching {
			return nil, false
		}
		d.spin++
		return d.tick(), true
	case reviewMsg:
		if msg.d != d || msg.gen != d.gen {
			return nil, false
		}
		return d.fetched(msg.rev, msg.err), true
	case reviewDiffMsg:
		if msg.d != d || msg.gen != d.diffGen {
			return nil, false
		}
		d.diff, d.diffOK, d.diffErr, d.layout = msg.lines, msg.err == nil, msg.err, msg.layout
		if msg.err != nil && d.unread == "" {
			d.unread = "can't read the diff of " + d.rev.Files[d.sel].Path.String() + ": " + NewLine(msg.err.Error()).String()
		}
		return nil, true
	case acceptDoneMsg:
		if msg.d != d {
			return nil, false
		}
		if msg.err != nil {
			d.state, d.err, d.stale = reviewShown, msg.err, true
			return nil, true
		}
		note := "accepted " + d.name + " " + d.rev.Commit.String()
		if !msg.warn.Empty() {
			note += "; " + msg.warn.String()
		}
		return tea.Batch(closeDialog(d), func() tea.Msg { return sourceNoteMsg{note, false} }), true
	case dismissDoneMsg:
		if msg.d != d {
			return nil, false
		}
		d.state = reviewShown
		switch {
		case msg.err != nil:
			// The review no longer matches the lock or the config.
			d.err, d.stale = msg.err, true
		case !msg.newer.Empty():
			d.newer = msg.newer
		default:
			note := "dismissed " + d.rev.Commit.String() + "; you keep " + d.rev.Old.String()
			return tea.Batch(closeDialog(d), func() tea.Msg { return sourceNoteMsg{note, false} }), true
		}
		return nil, true
	case tea.KeyPressMsg:
		return d.key(msg)
	}
	return nil, false
}

// fetched takes the result of the fetch: an up-to-date source closes the
// dialog with a note, as source update says it.
func (d *reviewDialog) fetched(rev *Review, err error) tea.Cmd {
	d.cancel()
	if err != nil {
		d.state, d.err = reviewFailed, err
		return reload
	}
	if rev.UpToDate {
		note := upToDate(rev)
		return tea.Batch(closeDialog(d), func() tea.Msg { return sourceNoteMsg{note, false} })
	}
	d.state, d.rev = reviewShown, rev
	return tea.Batch(reload, d.loadDiff())
}

// upToDate says that rev has nothing to review.
func upToDate(rev *Review) string {
	switch {
	case strings.HasPrefix(rev.Follows.String(), "rev "):
		return rev.Name + " is up to date (" + rev.Follows.String() + "); it changes only when you edit rev"
	case rev.Unchanged:
		s := rev.Name + " is up to date: " + rev.Follows.String() + " at " + rev.Commit.String() + " changes nothing under " + rev.Subdir.String() + " since " + rev.Old.String()
		if rev.ForcePushed {
			s += "; " + forcePushed(rev)
		}
		return s
	}
	return rev.Name + " is up to date (" + rev.Follows.String() + " at " + rev.Commit.String() + ")"
}

func forcePushed(rev *Review) string {
	return rev.Commit.String() + " doesn't continue " + rev.Old.String() + ": the branch was force-pushed, or " + rev.Old.String() + " was never pushed"
}

func (d *reviewDialog) key(k tea.KeyPressMsg) (tea.Cmd, bool) {
	switch d.state {
	case reviewFetching:
		return nil, !key.Matches(k, keyClose)
	case reviewAccepting, reviewDismissing:
		// The write runs to its end: esc doesn't leave it unseen.
		return nil, true
	case reviewFailed:
		if key.Matches(k, keyReviewAgain) {
			return d.fetch(), true
		}
		return nil, !key.Matches(k, keyClose)
	}
	files := d.focus == focusFiles
	switch {
	case key.Matches(k, keySwitch):
		d.focus = 1 - d.focus
	case files && key.Matches(k, keyOpen):
		d.focus = focusPane
	case files && key.Matches(k, keyUp), key.Matches(k, keyPrevFile):
		return d.choose(d.sel - 1), true
	case files && key.Matches(k, keyDown), key.Matches(k, keyNextFile):
		return d.choose(d.sel + 1), true
	case key.Matches(k, keyUp):
		d.off--
	case key.Matches(k, keyDown):
		d.off++
	case !files && k.String() == "pgup":
		d.off -= max(d.page-1, 1)
	case !files && (k.String() == "pgdown" || k.String() == "space"):
		d.off += max(d.page-1, 1)
	case !files && key.Matches(k, keyReviewTop):
		d.off = 0
	case !files && key.Matches(k, keyReviewEnd):
		d.off = 1 << 30
	case key.Matches(k, keyOtherFiles) && len(d.rev.Other) > 0:
		return openDialog(&otherFilesDialog{rev: d.rev}), true
	case key.Matches(k, keyAccept) && d.canAccept():
		d.state, d.err = reviewAccepting, nil
		b, ctx, rev := d.a.backend, d.a.ctx, d.rev
		return d.a.write("accepting "+d.name+" "+rev.Commit.String(), func() tea.Msg {
			warn, err := b.Accept(ctx, rev)
			return acceptDoneMsg{d, warn, err}
		}), true
	case key.Matches(k, keyDismiss) && d.canDismiss():
		d.state, d.err = reviewDismissing, nil
		b, ctx, rev := d.a.backend, d.a.ctx, d.rev
		return d.a.write("dismissing "+d.name+" "+rev.Commit.String(), func() tea.Msg {
			newer, err := b.Dismiss(ctx, rev)
			return dismissDoneMsg{d, newer, err}
		}), true
	case key.Matches(k, keyReviewAgain) && d.again():
		return d.fetch(), true
	case key.Matches(k, keyClose):
		return nil, false
	}
	// Every other key is the dialog's: q doesn't quit the review unseen.
	return nil, true
}

// choose selects item i of the list, -1 the overview, and reads its diff.
func (d *reviewDialog) choose(i int) tea.Cmd {
	if i < -1 || i >= len(d.rev.Files) || i == d.sel {
		return nil
	}
	d.sel, d.off = i, 0
	return d.loadDiff()
}

// Busy is set while an accept or a dismiss is written.
func (d *reviewDialog) Busy() bool { return d.state == reviewAccepting || d.state == reviewDismissing }

// paneName is the name of what the pane shows.
func (d *reviewDialog) paneName() string {
	if d.sel < 0 {
		return "Overview"
	}
	return "Diff"
}

func (d *reviewDialog) View(p theme.Palette, w, h int) []string {
	c := p.Panel
	if d.state == reviewFetching || d.state == reviewFailed {
		return d.fetchView(p, w, h)
	}
	status := d.statusLines(p, w)
	rows := max(h-2-len(status), 5)
	var out []string
	if d.wide {
		lw := listWidth(w)
		pw := w - lw - 2
		page := rows - 1
		list := d.listRows(p, lw, page)
		pane, where := d.paneRows(p, pw, page)
		out = append(out, d.title(p, lw, "Files", focusFiles, d.fileCount(p))+theme.Space(2, c)+d.title(p, pw, d.paneName(), focusPane, where))
		for i := range page {
			out = append(out, list[i]+theme.Space(2, c)+pane[i])
		}
	} else {
		lh := min(d.listLen(), max((rows-3)/3, 3))
		page := max(rows-lh-3, 1)
		pane, where := d.paneRows(p, w, page)
		out = append(out, d.title(p, w, "Files", focusFiles, d.fileCount(p)))
		out = append(out, d.listRows(p, w, lh)...)
		out = append(out, theme.Space(w, c), d.title(p, w, d.paneName(), focusPane, where))
		out = append(out, pane...)
	}
	out = append(out, status...)
	out = append(out, theme.Space(w, c))
	return append(out, theme.Split("", d.buttons(p, c, w), w, c))
}

// listWidth is the width of the list beside the pane, in a dialog w
// cells wide.
func listWidth(w int) int { return min(max(w*3/10, 32), 48) }

// title is the title of a part of the dialog, marked when it has the
// focus, with right at its end.
func (d *reviewDialog) title(p theme.Palette, w int, name string, f reviewFocus, right string) string {
	c := p.Panel
	if d.focus == f {
		return theme.Split(theme.Paint("▸ "+name, p.Accent, c, true), right, w, c)
	}
	return theme.Split(theme.Paint("  "+name, p.Dim, c, true), right, w, c)
}

// fileCount is the number of files, at the right of the list's title: the
// list may show only some.
func (d *reviewDialog) fileCount(p theme.Palette) string {
	return theme.Paint(amount(len(d.rev.Files), "file"), p.Dim, p.Panel, false)
}

// listLen is the number of rows of the list: the overview, the files and
// the line about the files nobody uses.
func (d *reviewDialog) listLen() int {
	n := 1 + len(d.rev.Files)
	if len(d.rev.Other) > 0 {
		n++
	}
	return n
}

// listRows are h rows of the list, w cells wide, scrolled to show the
// selected item.
func (d *reviewDialog) listRows(p theme.Palette, w, h int) []string {
	r := d.sel + 1
	if r < d.listOff {
		d.listOff = r
	}
	// The last file brings the line about the files nobody uses with it.
	if d.sel == len(d.rev.Files)-1 {
		r = d.listLen() - 1
	}
	if r >= d.listOff+h {
		d.listOff = r - h + 1
	}
	d.listOff = max(min(d.listOff, d.listLen()-h), 0)
	out := make([]string, h)
	for i := range out {
		out[i] = d.listRow(p, w, d.listOff+i)
	}
	return out
}

// paneRows are h rows of the pane, w cells wide, from off, and where they
// are in it when it has more.
func (d *reviewDialog) paneRows(p theme.Palette, w, h int) ([]string, string) {
	c := p.Panel
	// A diff read lays its lines out for this width, also the first one.
	d.diffW = w
	var total int
	var row func(int) string
	if d.sel < 0 {
		pre := d.pre(p, w)
		total = len(pre)
		row = func(i int) string {
			if i < len(pre) {
				return pre[i]
			}
			return theme.Space(w, c)
		}
	} else {
		total = d.diffRows(w)
		row = func(i int) string { return d.diffRow(p, w, i) }
	}
	d.page = h
	d.off = max(min(d.off, total-h), 0)
	out := make([]string, h)
	for i := range out {
		out[i] = row(d.off + i)
	}
	where := ""
	if total > h {
		where = theme.Paint(fmt.Sprintf("rows %d–%d of %d", d.off+1, min(d.off+h, total), total), p.Dim, c, false)
	}
	return out, where
}

// buttons are the dialog's buttons, the accept last, in w cells: Cancel
// and Other files give way first, as the key bar has their keys too.
func (d *reviewDialog) buttons(p theme.Palette, c color.Color, w int) string {
	bs := d.buttonList(p, c)
	for len(bs) > 1 && theme.Width(strings.Join(bs, theme.Space(2, c))) > w {
		bs = bs[1:]
	}
	return strings.Join(bs, theme.Space(2, c))
}

func (d *reviewDialog) buttonList(p theme.Palette, c color.Color) []string {
	var bs []string
	if !d.Busy() {
		bs = append(bs, p.Button("esc", "Cancel", false, c))
	}
	if len(d.rev.Other) > 0 {
		bs = append(bs, p.Button("f", "Other files", false, c))
	}
	if d.again() {
		bs = append(bs, p.Button("r", "Review again", true, c))
	}
	if d.canDismiss() || d.state == reviewDismissing {
		label := "Dismiss"
		if d.state == reviewDismissing {
			label = "Dismissing…"
		}
		bs = append(bs, p.Button("d", label, false, c))
	}
	if d.canAccept() || d.state == reviewAccepting {
		label := fmt.Sprintf("Accept commit · %s", amount(d.rev.Changed, "file"))
		if d.state == reviewAccepting {
			label = "Accepting…"
		}
		bs = append(bs, p.Button("a", label, true, c))
	}
	return bs
}

// fetchView is the dialog while it fetches, or after the fetch failed.
func (d *reviewDialog) fetchView(p theme.Palette, w, h int) []string {
	c := p.Panel
	var out []string
	para := func(s string, fg color.Color, bold bool) {
		for _, l := range theme.Wrap(s, w) {
			out = append(out, theme.Row(w, c, theme.Paint(l, fg, c, bold)))
		}
	}
	bs := []string{p.Button("esc", "Cancel", false, c)}
	if d.state == reviewFetching {
		frames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
		out = append(out, theme.Row(w, c, theme.Paint(frames[d.spin%len(frames)]+" ", p.Detail, c, true), theme.Paint("Fetching "+d.name+" and building its review…", p.Text, c, false)))
		out = append(out, theme.Space(w, c))
		para("esc stops the fetch. What was fetched stays in ctxtra's cache; nothing else changes.", p.Dim, false)
	} else {
		// The note has its room first: a long error is cut, not the note.
		para("Git doesn't ask for passwords or passphrases here: a fetch that needs one fails.", p.Sub, false)
		hint := out
		out = nil
		para("✕ "+NewLine(d.err.Error()).String(), p.Err, false)
		if room := max(h-3-len(hint), 1); len(out) > room {
			out = append(out[:room-1], theme.Row(w, c, theme.Paint("…", p.Err, c, false)))
		}
		out = append(append(out, theme.Space(w, c)), hint...)
		bs = append(bs, p.Button("r", "Review again", true, c))
	}
	out = append(out[:min(len(out), max(h-2, 0))], theme.Space(w, c))
	// The dialog keeps the size it has once the review is shown.
	for len(out) < h-1 {
		out = append(out, theme.Space(w, c))
	}
	return append(out, buttons(p, w, bs...))
}

// statusLines are what the last action said, above the buttons.
func (d *reviewDialog) statusLines(p theme.Palette, w int) []string {
	c := p.Panel
	var msg string
	fg := p.Err
	switch {
	case d.err != nil && d.stale:
		msg = "✕ " + NewLine(d.err.Error()).String() + ". r reviews it again."
	case d.err != nil:
		msg = "✕ " + NewLine(d.err.Error()).String()
	case !d.newer.Empty():
		msg, fg = "⚠ "+d.rev.Commit.String()+" is not dismissed: a check found a newer commit of "+d.name+", "+d.newer.String()+". r reviews it.", p.Warn
	case !d.rev.Complete():
		msg = "✕ The review is incomplete, so it can't be accepted: " + d.rev.Err.String()
	case d.unread != "":
		msg = "✕ The review " + d.unread + ", so it can't be accepted or dismissed. r reviews it again."
	default:
		return nil
	}
	// At most three rows, so that the review and its buttons keep their
	// room.
	lines := theme.Wrap(msg, w)
	if len(lines) > 3 {
		lines = append(lines[:2], ansi.Truncate(lines[2], w-1, "")+"…")
	}
	out := []string{theme.Space(w, c)}
	for _, l := range lines {
		out = append(out, theme.Row(w, c, theme.Paint(l, fg, c, false)))
	}
	return out
}

// pre is preLines, drawn once for each review, width and palette: they
// stay the same while the review is scrolled.
func (d *reviewDialog) pre(p theme.Palette, w int) []string {
	key := preKey{d.rev, w, fmt.Sprint(p)}
	if d.preKey != key {
		d.preKey, d.preRows = key, d.preLines(p, w)
	}
	return d.preRows
}

type preKey struct {
	rev *Review
	w   int
	p   string
}

// preLines are the rows above the files: the header and what the commit
// changes besides files.
func (d *reviewDialog) preLines(p theme.Palette, w int) []string {
	c, rev := p.Panel, d.rev
	var out []string
	para := func(s string, fg color.Color, bold bool, indent int) {
		for i, l := range wrapCells(s, w-indent) {
			lead := theme.Space(indent, c)
			if i == 0 && indent > 0 {
				lead = ""
			}
			out = append(out, theme.Row(w, c, lead, theme.Paint(l, fg, c, bold)))
		}
	}
	commits := rev.Commit.String()
	if !rev.Old.Empty() {
		commits = rev.Old.String() + " → " + commits
	}
	if theme.Width(rev.Name)+2+theme.Width(commits) <= w {
		out = append(out, theme.Row(w, c, theme.Paint(rev.Name, p.Text, c, true), theme.Paint("  "+commits, p.Detail, c, false)))
	} else {
		para(rev.Name, p.Text, true, 0)
		para(commits, p.Detail, false, 0)
	}
	where := rev.Follows.String() + " · " + rev.Repo.String()
	if !rev.Subdir.Empty() {
		where += " · subdir " + rev.Subdir.String()
	}
	para(where, p.Dim, false, 0)
	switch rev.Kind {
	case ReviewFirst:
		para("No accepted commit of "+rev.Name+" yet: this review shows every file its collections offer, and accepting it accepts the first version.", p.Sub, false, 0)
	case ReviewNewSource:
		para("A new source: ctxtra.lock has a commit accepted for "+rev.Was.String()+". Its MCP servers need approval and sign-in again.", p.Warn, false, 0)
	}
	switch {
	case rev.RefChanged:
		para("⚠ ctxtra.lock has "+rev.Old.String()+" accepted for "+rev.WasRef.String()+"; the config now says "+rev.Follows.String()+".", p.Warn, false, 2)
	case rev.TagMoved:
		para("⚠ The tag "+strings.TrimPrefix(rev.Follows.String(), "tag ")+" moved: it was at "+rev.Old.String()+", it is at "+rev.Commit.String()+" now.", p.Warn, false, 2)
	case rev.ForcePushed:
		para("⚠ "+forcePushed(rev)+".", p.Warn, false, 2)
	}
	out = append(out, theme.Space(w, c), theme.Row(w, c, theme.Paint("What it changes", p.Sub, c, true)))
	if len(rev.Notes) == 0 {
		para("Nothing besides files: no collection, repo set or MCP server changes, and no new errors.", p.Dim, false, 0)
	}
	for _, n := range rev.Notes {
		glyph, fg := "+ ", p.Sub
		switch n.Severity {
		case Warning:
			glyph, fg = "⚠ ", p.Warn
		case Error:
			glyph, fg = "✕ ", p.Err
		}
		lines := n.Text.Lines()
		if len(n.Definition.Lines()) > 0 {
			glyph = "◇ "
			lines = []string{"MCP definition " + strings.Join(lines, " ") + ":"}
		}
		for i, t := range lines {
			g := glyph
			if i > 0 {
				g = "  "
			}
			for j, l := range wrapCells(t, w-2) {
				if j > 0 {
					g = "  "
				}
				out = append(out, theme.Row(w, c, theme.Paint(g, fg, c, true), theme.Paint(l, fg, c, false)))
			}
		}
		for _, t := range n.Definition.Lines() {
			for _, l := range wrapCells(t, w-4) {
				out = append(out, theme.Row(w, c, theme.Space(2, c), theme.Row(w-2, p.Sunken, theme.Space(1, p.Sunken), theme.Paint(l, p.Sub, p.Sunken, false))))
			}
		}
	}
	if n := len(rev.Other); n > 0 {
		out = append(out, theme.Space(w, c))
		para(amount(n, "changed file")+" that no binding uses: accepting accepts them too, and a file you reference later is used without review. f lists them.", p.Sub, false, 0)
	}
	out = append(out, theme.Space(w, c))
	if !rev.Summary.Empty() {
		para(rev.Summary.String(), p.Sub, false, 0)
		out = append(out, theme.Space(w, c))
	}
	return out
}

// amount is n and what, with an s unless n is 1.
func amount(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

// listRow is row i of the list: the overview, a file, or the files
// nobody uses.
func (d *reviewDialog) listRow(p theme.Palette, w, i int) string {
	c, rev := p.Panel, d.rev
	i--
	sel := i == d.sel
	bg, bar := c, theme.Space(2, c)
	if sel {
		edge := p.Accent
		if d.focus != focusFiles {
			edge = p.Dim
		}
		bg = p.Sel
		bar = theme.Paint("▌ ", edge, bg, true)
	}
	if i < 0 {
		row := theme.Row(w, bg, bar, theme.Paint("Overview", p.Text, bg, sel))
		if p.Plain && sel {
			row = theme.Reverse(row)
		}
		return row
	}
	if i >= len(rev.Files) {
		if i == len(rev.Files) && len(rev.Other) > 0 {
			return theme.Row(w, c, theme.Space(2, c), theme.Paint(fmt.Sprintf("+ %d files you don't use", len(rev.Other)), p.Dim, c, false))
		}
		return theme.Space(w, c)
	}
	f := rev.Files[i]
	status, sc := string(f.Status), p.Sub
	switch f.Status {
	case 'A':
		sc = p.Ok
	case 'D':
		sc = p.Err
	case 'M', 'T':
		sc = p.Sub
	}
	if f.Linked {
		status, sc = "→", p.Detail
	}
	mark := theme.Space(2, bg)
	if f.Warnings > 0 || f.NewExec || !f.Note.Empty() {
		mark = theme.Paint("⚠ ", p.Warn, bg, true)
	}
	counts := theme.Paint(fmt.Sprintf("+%d", f.Added), p.Ok, bg, false)
	if f.Removed > 0 {
		counts += theme.Paint(fmt.Sprintf(" −%d", f.Removed), p.Err, bg, false)
	}
	if f.Linked {
		counts = ""
	}
	left := bar + theme.Paint(status+" ", sc, bg, true)
	right := mark + counts
	name := theme.Fit(theme.Paint(f.Path.String(), p.Text, bg, sel), w-theme.Width(left)-theme.Width(right)-1, bg)
	row := theme.Row(w, bg, left, name, theme.Space(1, bg), right)
	if p.Plain && sel {
		row = theme.Reverse(row)
	}
	return row
}

// diffRows counts the rows of the selected file's diff at width w, laying
// it out once per width.
func (d *reviewDialog) diffRows(w int) int {
	d.diffW = w
	if d.layout.w != w || d.layout.lines == nil {
		d.layout = layoutDiff(d.diff, w)
	}
	return len(d.header(w-2)) + max(d.layout.rows(), 1)
}

// header is the rows above the selected file's diff: its path and what
// the review says about it.
func (d *reviewDialog) header(w int) []headerRow {
	f := d.rev.Files[d.sel]
	var out []headerRow
	add := func(s string, kind byte) {
		for _, l := range wrapCells(s, w) {
			out = append(out, headerRow{l, kind})
		}
	}
	if f.Linked {
		add("file reached through "+f.Path.String()+" → "+f.Target.String(), 'p')
	} else {
		add(f.Path.String(), 'p')
	}
	if f.NewExec {
		add("⚠ new executable file", 'w')
	}
	if !f.Note.Empty() {
		add("note: "+f.Note.String(), 'n')
	}
	return out
}

type headerRow struct {
	s    string
	kind byte // 'p' path, 'w' warning, 'n' note
}

// diffRow draws row i of the selected file's diff, w cells wide, its
// header first.
func (d *reviewDialog) diffRow(p theme.Palette, w, i int) string {
	bg := p.Sunken
	hs := d.header(w - 2)
	if i < len(hs) {
		h := hs[i]
		switch h.kind {
		case 'w':
			return theme.Row(w, bg, theme.Space(1, bg), theme.Paint(h.s, p.Warn, bg, true))
		case 'n':
			return theme.Row(w, bg, theme.Space(1, bg), theme.Paint(h.s, p.Sub, bg, false))
		}
		return theme.Row(w, bg, theme.Space(1, bg), theme.Paint(h.s, p.Text, bg, true))
	}
	i -= len(hs)
	switch {
	case d.diffErr != nil:
		if i == 0 {
			return theme.Row(w, bg, theme.Space(1, bg), theme.Paint("✕ can't read the diff: "+NewLine(d.diffErr.Error()).String(), p.Err, bg, false))
		}
		return theme.Space(w, bg)
	case !d.diffOK:
		if i == 0 {
			return theme.Row(w, bg, theme.Space(1, bg), theme.Paint("reading the diff…", p.Dim, bg, false))
		}
		return theme.Space(w, bg)
	case len(d.diff) == 0:
		if i == 0 {
			return theme.Row(w, bg, theme.Space(1, bg), theme.Paint("no lines changed", p.Dim, bg, false))
		}
		return theme.Space(w, bg)
	}
	return d.layout.draw(p, i)
}

// diffLayout places a diff's lines and warnings in rows of a given width.
// It keeps little per line: a diff can have millions.
type diffLayout struct {
	w     int
	lines []DiffLine
	// nw is the width of the line numbers: two numbers of as many digits
	// as the largest, at least four, and their gaps.
	nw int
	// starts has, for each part, its first row; parts are each line and
	// each of its warnings. wrapped has the rows of the parts that take
	// more than one, by their index.
	starts  []int
	parts   []diffPart
	wrapped map[int][]string
	total   int
}

type diffPart struct {
	line    int32 // the index in lines
	warning int32 // -1 for the line itself
}

func layoutDiff(lines []DiffLine, w int) diffLayout {
	digits := 4
	for _, dl := range lines {
		digits = max(digits, len(lineNum(dl.Old)), len(lineNum(dl.New)))
	}
	l := diffLayout{w: w, lines: lines, nw: 2*digits + 3, wrapped: map[int][]string{}}
	l.parts = make([]diffPart, 0, len(lines))
	l.starts = make([]int, 0, len(lines))
	tw := max(w-l.nw-2, 2)
	add := func(i, j int, s string) {
		n := 1
		if len(s) > tw {
			if rows := wrapCells(s, tw); len(rows) > 1 {
				l.wrapped[len(l.parts)], n = rows, len(rows)
			}
		}
		l.parts = append(l.parts, diffPart{int32(i), int32(j)})
		l.starts = append(l.starts, l.total)
		l.total += n
	}
	for i, dl := range lines {
		add(i, -1, dl.Text.String())
		for j, warn := range dl.Warnings {
			add(i, j, "⚠ "+warn.String())
		}
	}
	if lines == nil {
		l.lines = []DiffLine{}
	}
	return l
}

// row is row sub of part k, whose text is s.
func (l diffLayout) row(k, sub int, s string) string {
	if rows, ok := l.wrapped[k]; ok {
		return rows[sub]
	}
	return s
}

func (l diffLayout) rows() int { return l.total }

// draw draws row r of the diff.
func (l diffLayout) draw(p theme.Palette, r int) string {
	w := l.w
	if r >= l.total {
		return theme.Space(w, p.Sunken)
	}
	k := sort.Search(len(l.starts), func(i int) bool { return l.starts[i] > r }) - 1
	part := l.parts[k]
	sub := r - l.starts[k]
	dl := l.lines[part.line]
	bg, fg, mark := p.Sunken, p.Sub, "  "
	if part.warning >= 0 {
		text := l.row(k, sub, "⚠ "+dl.Warnings[part.warning].String())
		if sub > 0 {
			text = "  " + text
		}
		return theme.Row(w, bg, theme.Space(l.nw, bg), theme.Paint(text, p.Warn, bg, true))
	}
	switch dl.Kind {
	case DiffAdded:
		bg, fg, mark = p.AddBg, p.Ok, "+ "
	case DiffRemoved:
		bg, fg, mark = p.DelBg, p.Err, "- "
	case DiffHunk:
		fg = p.Detail
	case DiffMeta:
		fg = p.Dim
	}
	if bg == nil {
		bg = p.Sunken
	}
	num := strings.Repeat(" ", l.nw)
	if sub == 0 && (dl.Kind == DiffContext || dl.Kind == DiffAdded || dl.Kind == DiffRemoved) {
		d := (l.nw - 3) / 2
		num = fmt.Sprintf("%*s %*s  ", d, lineNum(dl.Old), d, lineNum(dl.New))
	}
	if sub > 0 {
		mark = "  "
	}
	text := l.row(k, sub, dl.Text.String())
	return theme.Row(w, bg, theme.Paint(num, p.Dim, bg, false), theme.Paint(mark, fg, bg, true), theme.Paint(text, fg, bg, false))
}

func lineNum(n int) string {
	if n <= 0 {
		return ""
	}
	return fmt.Sprint(n)
}

// wrapCells breaks s into lines of at most w cells, after a space where
// one is near the end, and keeps every character: a diff line's spaces
// are part of what is reviewed. It reads s once, so a line of megabytes
// wraps in linear time.
func wrapCells(s string, w int) []string {
	w = max(w, 2)
	if len(s) <= w {
		// A cell takes at least one byte.
		return []string{s}
	}
	var out []string
	start, cells := 0, 0
	space, spaceCells := -1, 0 // after the last space of the line, and its cells
	for i := 0; i < len(s); {
		g, gw := ansi.FirstGraphemeCluster(s[i:], ansi.GraphemeWidth)
		if cells+gw > w && i > start {
			cut, cutCells := i, cells
			if space > start && spaceCells > w*2/3 {
				cut, cutCells = space, spaceCells
			}
			out = append(out, s[start:cut])
			start, cells, space = cut, cells-cutCells, -1
		}
		i += len(g)
		cells += gw
		if g == " " {
			space, spaceCells = i, cells
		}
	}
	return append(out, s[start:])
}

// otherFilesDialog lists the changed files that no binding uses, as
// source update lists them without --full.
type otherFilesDialog struct {
	rev       *Review
	off, page int
}

func (d *otherFilesDialog) Title() string   { return "Files you don't use · " + d.rev.Name }
func (d *otherFilesDialog) Width(w int) int { return min(w-16, 92) }
func (d *otherFilesDialog) Keys() []key.Binding {
	return []key.Binding{keyReviewScroll, keyReviewPage}
}

func (d *otherFilesDialog) Update(msg tea.Msg) (tea.Cmd, bool) {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil, false
	}
	switch {
	case key.Matches(k, keyUp):
		d.off--
	case key.Matches(k, keyDown):
		d.off++
	case k.String() == "pgup":
		d.off -= max(d.page-1, 1)
	case k.String() == "pgdown" || k.String() == "space":
		d.off += max(d.page-1, 1)
	default:
		return nil, false
	}
	return nil, true
}

func (d *otherFilesDialog) View(p theme.Palette, w, h int) []string {
	c := p.Panel
	// The rows as text with their color; only the visible ones are painted.
	type row struct {
		s    string
		fg   color.Color
		bold bool
	}
	var lines []row
	for _, l := range wrapCells("Accepting accepts these files too: a file you reference later is used without review.", w) {
		lines = append(lines, row{l, p.Sub, false})
	}
	lines = append(lines, row{})
	for _, f := range d.rev.Other {
		for i, l := range wrapCells(f.Describe.String(), w-4) {
			lead := "  "
			if i > 0 {
				lead = "    "
			}
			lines = append(lines, row{lead + l, p.Text, false})
		}
		if f.NewExec {
			lines = append(lines, row{"    ⚠ new executable file", p.Warn, true})
		}
	}
	page := max(h-2, 1)
	d.page = page
	d.off = max(min(d.off, len(lines)-page), 0)
	end := min(d.off+page, len(lines))
	var out []string
	for _, l := range lines[d.off:end] {
		out = append(out, theme.Row(w, c, theme.Paint(l.s, l.fg, c, l.bold)))
	}
	out = append(out, theme.Space(w, c))
	where := ""
	if len(lines) > page {
		where = theme.Paint(fmt.Sprintf("rows %d–%d of %d", d.off+1, end, len(lines)), p.Dim, c, false)
	}
	return append(out, theme.Split(where, p.Button("esc", "Back to the review", false, c), w, c))
}

// ReviewText is every row of the review dialog of r at width w, with the
// diff of each of its files read through b, and the rows of the list of
// the files no binding uses, without colors: what a user can scroll to.
// The CLI's tests check it against the review the CLI builds.
func ReviewText(ctx context.Context, b SourcesBackend, r *Review, w int) (string, error) {
	p := theme.Plain()
	d := &reviewDialog{name: r.Name, state: reviewShown, rev: r, sel: -1}
	var out []string
	rows := func(lines []string) {
		for _, l := range lines {
			out = append(out, ansi.Strip(l))
		}
	}
	all := func(view func(h int) []string) { rows(view(1 << 20)) }
	rows(d.preLines(p, w))
	for i := range d.listLen() {
		rows([]string{d.listRow(p, w, i)})
	}
	for i := range r.Files {
		lines, err := b.FileDiff(ctx, r, i)
		if err != nil {
			return "", err
		}
		d.sel, d.diff, d.diffOK, d.layout = i, lines, true, diffLayout{}
		for j := range d.diffRows(w) {
			rows([]string{d.diffRow(p, w, j)})
		}
	}
	if len(r.Other) > 0 {
		all(func(h int) []string { return (&otherFilesDialog{rev: r}).View(p, w, h) })
	}
	return strings.Join(out, "\n"), nil
}
