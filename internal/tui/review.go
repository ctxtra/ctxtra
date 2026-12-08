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
	keyNextFile     = key.NewBinding(key.WithKeys("n"), key.WithHelp("n/p", "files"))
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

// reviewDialog fetches a source, shows its review and accepts or dismisses
// the commit it reviewed. The whole review is one viewport: the header,
// what it changes, the files and the diff of the selected file, which is
// read when it is shown. Only the visible rows are drawn.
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

	// sel is the selected file; diff its lines once read, diffErr why
	// they couldn't be.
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

	// off is the first row shown; page the number of rows at the last
	// draw, diffTop the row where the selected file's diff starts.
	off, page, diffTop int
	// wide is set when the terminal has room for the diff beside the
	// file list.
	wide bool
	// preRows are the rows of preLines for preKey.
	preKey  preKey
	preRows []string
}

func newReviewDialog(a *app, name string) *reviewDialog {
	return &reviewDialog{a: a, name: name}
}

func (d *reviewDialog) Title() string { return "Review " + d.name }

// Width is wide enough for the files beside the diff from 110 columns.
func (d *reviewDialog) Width(w int) int {
	d.wide = w >= 110
	return min(w-12, 100)
}

func (d *reviewDialog) Keys() []key.Binding {
	switch d.state {
	case reviewFetching:
		return nil
	case reviewFailed:
		return []key.Binding{keyReviewAgain}
	}
	ks := []key.Binding{keyReviewScroll}
	if len(d.rev.Files) > 1 {
		ks = append(ks, keyNextFile)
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
	return d.state == reviewShown && d.rev.Complete() && !d.stale && d.unread == "" && (d.sel >= len(d.rev.Files) || d.diffOK)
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
	d.sel, d.diff, d.diffOK, d.diffErr, d.off = 0, nil, false, nil, 0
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
	if d.sel >= len(d.rev.Files) {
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
	switch {
	case key.Matches(k, keyUp):
		d.off--
	case key.Matches(k, keyDown):
		d.off++
	case k.String() == "pgup":
		d.off -= max(d.page-1, 1)
	case k.String() == "pgdown" || k.String() == "space":
		d.off += max(d.page-1, 1)
	case k.String() == "home":
		d.off = 0
	case k.String() == "end":
		d.off = 1 << 30
	case key.Matches(k, keyNextFile) && d.sel+1 < len(d.rev.Files):
		d.sel++
		return d.showFile(), true
	case key.Matches(k, keyPrevFile) && d.sel > 0:
		d.sel--
		return d.showFile(), true
	case key.Matches(k, keyOtherFiles) && len(d.rev.Other) > 0:
		return openDialog(&otherFilesDialog{rev: d.rev}), true
	case key.Matches(k, keyAccept) && d.canAccept():
		d.state, d.err = reviewAccepting, nil
		b, ctx, rev := d.a.backend, d.a.ctx, d.rev
		return func() tea.Msg {
			warn, err := b.Accept(ctx, rev)
			return acceptDoneMsg{d, warn, err}
		}, true
	case key.Matches(k, keyDismiss) && d.canDismiss():
		d.state, d.err = reviewDismissing, nil
		b, ctx, rev := d.a.backend, d.a.ctx, d.rev
		return func() tea.Msg {
			newer, err := b.Dismiss(ctx, rev)
			return dismissDoneMsg{d, newer, err}
		}, true
	case key.Matches(k, keyReviewAgain) && d.again():
		return d.fetch(), true
	case key.Matches(k, keyClose):
		return nil, false
	}
	// Every other key is the dialog's: q doesn't quit the review unseen.
	return nil, true
}

// showFile reads the selected file's diff and scrolls to it.
func (d *reviewDialog) showFile() tea.Cmd {
	d.off = d.diffTop
	return d.loadDiff()
}

func (d *reviewDialog) View(p theme.Palette, w, h int) []string {
	c := p.Panel
	if d.state == reviewFetching || d.state == reviewFailed {
		return d.fetchView(p, w, h)
	}
	status := d.statusLines(p, w)
	page := max(h-2-len(status), 1)
	pre := d.pre(p, w)
	v := d.files(p, w, len(pre))
	total := len(pre) + v.rows()
	d.page = page
	d.off = max(min(d.off, total-page), 0)
	end := min(d.off+page, total)
	out := make([]string, 0, h)
	for r := d.off; r < end; r++ {
		if r < len(pre) {
			out = append(out, pre[r])
		} else {
			out = append(out, v.row(r-len(pre)))
		}
	}
	out = append(out, status...)
	out = append(out, theme.Space(w, c))
	bs := d.buttons(p, c, w)
	where := ""
	if total > page {
		where = theme.Paint(fmt.Sprintf("rows %d–%d of %d", d.off+1, end, total), p.Dim, c, false)
	}
	if theme.Width(where)+2+theme.Width(bs) > w {
		where = ""
	}
	return append(out, theme.Split(where, bs, w, c))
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
	bs := []string{p.Button("esc", "Cancel", false, c)}
	if len(d.rev.Other) > 0 {
		bs = append(bs, p.Button("f", "Other files", false, c))
	}
	if d.again() {
		bs = append(bs, p.Button("r", "Review again", true, c))
	}
	if d.canDismiss() {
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
		out = append(out, theme.Row(w, c, theme.Paint(frames[d.spin%len(frames)]+" ", p.Accent, c, true), theme.Paint("Fetching "+d.name+" and building its review…", p.Text, c, false)))
		out = append(out, theme.Space(w, c))
		para("esc stops the fetch. What was fetched stays in ctxtra's cache; nothing else changes.", p.Dim, false)
	} else {
		// The command to run has its room first: a long error is cut, not
		// the command.
		para("Git doesn't ask for passwords or passphrases here. To see the fetch with its prompts, run ctxtra source update --dry-run "+d.name+" in a terminal.", p.Sub, false)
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
		out = append(out, theme.Row(w, c, theme.Paint(rev.Name, p.Text, c, true), theme.Paint("  "+commits, p.Accent, c, false)))
	} else {
		para(rev.Name, p.Text, true, 0)
		para(commits, p.Accent, false, 0)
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
		para(amount(n, "changed file")+" that no binding uses: accepting accepts them too, and a file you reference later is used without review. f lists them; ctxtra source update --full "+rev.Name+" shows them with content warnings.", p.Sub, false, 0)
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

// filesView is the file list and the diff of the selected file, beside
// each other or the diff below the list.
type filesView struct {
	d    *reviewDialog
	p    theme.Palette
	w    int
	side bool
	// fw is the width of the file list, dw of the diff, at their place.
	fw, dw    int
	fileRows  int
	diffRows  int
	diffStart int
}

// files lays out the file list and the diff at width w, below top rows.
func (d *reviewDialog) files(p theme.Palette, w, top int) filesView {
	v := filesView{d: d, p: p, w: w, side: d.wide}
	if len(d.rev.Files) == 0 {
		return v
	}
	v.fileRows = len(d.rev.Files) + 1
	if v.side {
		v.fw = 36
		v.dw = w - v.fw - 2
	} else {
		v.fw, v.dw = w, w
		v.diffStart = v.fileRows + 1
	}
	v.diffRows = d.diffRows(v.dw)
	d.diffTop = top + v.diffStart
	return v
}

func (v filesView) rows() int {
	if v.fileRows == 0 {
		return 0
	}
	if v.side {
		return max(v.fileRows, v.diffRows)
	}
	return v.diffStart + v.diffRows
}

// row draws row i of the files and the diff.
func (v filesView) row(i int) string {
	c := v.p.Panel
	if v.side {
		return v.fileRow(i) + theme.Space(2, c) + v.diffRow(i)
	}
	switch {
	case i < v.fileRows:
		return v.fileRow(i)
	case i < v.diffStart:
		return theme.Space(v.w, c)
	}
	return v.diffRow(i - v.diffStart)
}

// fileRow is row i of the file list: a file, or the files nobody uses.
func (v filesView) fileRow(i int) string {
	p, c, w, rev := v.p, v.p.Panel, v.fw, v.d.rev
	if i >= len(rev.Files) {
		if i == len(rev.Files) && len(rev.Other) > 0 {
			return theme.Row(w, c, theme.Paint(fmt.Sprintf("+ %d files you don't use", len(rev.Other)), p.Dim, c, false))
		}
		return theme.Space(w, c)
	}
	f, bg := rev.Files[i], c
	sel := i == v.d.sel
	bar := theme.Space(2, bg)
	if sel {
		bg = p.Sel
		bar = theme.Paint("▌ ", p.Accent, bg, true)
	}
	status, sc := string(f.Status), p.Sub
	switch f.Status {
	case 'A':
		sc = p.Ok
	case 'D':
		sc = p.Err
	case 'M', 'T':
		sc = p.Warn
	}
	if f.Linked {
		status, sc = "→", p.Accent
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

// diffRow draws row i of the selected file's diff, its header first.
func (v filesView) diffRow(i int) string {
	d, p, w := v.d, v.p, v.dw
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
		fg = p.Accent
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

func (d *otherFilesDialog) Title() string       { return "Files you don't use · " + d.rev.Name }
func (d *otherFilesDialog) Width(w int) int     { return min(w-16, 92) }
func (d *otherFilesDialog) Keys() []key.Binding { return []key.Binding{keyReviewScroll} }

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
	for _, l := range wrapCells("Accepting accepts these files too: a file you reference later is used without review. ctxtra source update --full "+d.rev.Name+" shows them, with content warnings.", w) {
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
	d := &reviewDialog{name: r.Name, state: reviewShown, rev: r, wide: true}
	var out []string
	rows := func(lines []string) {
		for _, l := range lines {
			out = append(out, ansi.Strip(l))
		}
	}
	all := func(view func(h int) []string) { rows(view(1 << 20)) }
	all(func(h int) []string { return d.View(p, w, h) })
	for i := range r.Files {
		lines, err := b.FileDiff(ctx, r, i)
		if err != nil {
			return "", err
		}
		d.sel, d.diff, d.diffOK, d.layout = i, lines, true, diffLayout{}
		v := d.files(p, w, 0)
		for j := range v.diffRows {
			rows([]string{v.diffRow(j)})
		}
	}
	if len(r.Other) > 0 {
		all(func(h int) []string { return (&otherFilesDialog{rev: r}).View(p, w, h) })
	}
	return strings.Join(out, "\n"), nil
}
