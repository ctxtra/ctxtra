package tui

import (
	"context"
	"fmt"
	"image/color"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ctxtra/ctxtra/internal/tui/theme"
)

// SourcesBackend is what Sources asks the backend for and does through it.
// A source is named by its name in the config.
type SourcesBackend interface {
	// Review fetches what source name follows into the cache and builds
	// its review, as source update does. ctx cancels the fetch. A fetch
	// that worked counts as an update check of the source.
	Review(ctx context.Context, name string) (*Review, error)
	// FileDiff reads the diff of the file i of r.Files again from the
	// cache, with each content warning under its line.
	FileDiff(ctx context.Context, r *Review, i int) ([]DiffLine, error)
	// Accept accepts the commit that r reviewed, without fetching again,
	// and cleans the store. It fails when the config or the source's lock
	// entry changed since the review. warn is a problem after the accept,
	// such as a state file that couldn't be written.
	Accept(ctx context.Context, r *Review) (warn Line, err error)
	// Dismiss records the commit that r reviewed as dismissed, unless a
	// check found a newer commit since: then it returns that commit and
	// dismisses nothing.
	Dismiss(ctx context.Context, r *Review) (newer Line, err error)
	// DismissHead records the Head of s as dismissed, as Dismiss does for
	// a review: Home's d, which dismisses the commit Home shows.
	DismissHead(ctx context.Context, s *Source) (newer Line, err error)
	// CheckNow runs the update check of source name now, as
	// check-updates does for it, and returns the commit it found.
	CheckNow(ctx context.Context, name string) (found Line, err error)
	// TrustView is what trusting dir source name records, as source trust
	// --dry-run shows it. It reads local files only.
	TrustView(ctx context.Context, name string) (*TrustView, error)
	// Trust trusts dir source name with the folder and remotes of v. When
	// they changed since v was read, it trusts nothing and returns them as
	// they are now.
	Trust(ctx context.Context, name string, v *TrustView) (fresh *TrustView, err error)
	// Download downloads the accepted commit of source name when this
	// machine doesn't have it, as source download does; done says what it
	// did, as source download says it.
	Download(ctx context.Context, name string) (done Line, err error)
	// RemoveSource removes source name, its lock entry and what r lists
	// from the config, as source remove does, when that is still what
	// removing it takes out. Otherwise it removes nothing and returns what
	// removing it takes out now.
	RemoveSource(ctx context.Context, name string, r *SourceRemoval) (fresh *SourceRemoval, err error)
	// SourceSkills reads the skills that source name offers, as source
	// skills lists them: at its accepted commit, or in its folder for a
	// dir source. It reads local files only.
	SourceSkills(ctx context.Context, name string) (*SourceOffer, error)
}

// SourcesData is Sources' part of the snapshot.
type SourcesData struct {
	Sources []Source
}

// Source is one row of Sources: a source of the config and what this
// machine knows of it.
type Source struct {
	// Name names the source in actions.
	Name string
	// Dir is set for a dir source, read live; otherwise it is a repo
	// source, read at accepted commits.
	Dir bool
	// Location is the repository or the folder, as the config has it.
	Location Line
	// Follows is what a repo source follows: a branch, a tag or a rev.
	Follows Line
	// Rev is set for a repo source at a rev, which has no update checks.
	Rev bool
	// Accepted is the accepted commit, short; empty for none.
	Accepted Line
	State    SourceState
	// Why says why the source isn't read: the CLI's words, with the
	// command that fixes it.
	Why Line
	// Checked is the last update check that worked; CheckErr is why the
	// last one failed, at CheckFailed.
	Checked     time.Time
	CheckErr    Line
	CheckFailed time.Time
	// Head is a commit that a check found and the user hasn't reviewed,
	// short; empty for none. HeadToken is the backend's own, for
	// DismissHead.
	Head      Line
	HeadToken any
	// Dismissed is the commit the user didn't accept, short; empty for
	// none.
	Dismissed Line
	// ChecksOff is set for check-updates: false.
	ChecksOff bool
	// Missing is set when the accepted commit isn't downloaded.
	Missing bool
	// Readable is set when ctxtra reads the source on this machine: s
	// lists its skills.
	Readable bool
	// CanCheck is set when c can check it now: a branch or a tag, on this
	// machine, without errors, with an accepted commit of what the config
	// says.
	CanCheck bool
	// Gives is what its manifest offers; Manifest is false without one.
	Gives    []Line
	Manifest bool
	// UsedBy are the bindings that name it, also through the config's
	// collections.
	UsedBy []Line
	// Removal is what removing it takes out of the config.
	Removal SourceRemoval
}

// SourceRemoval is what removing a source takes out of the config: the
// source, its lock entry, and the parts of the config that name it.
type SourceRemoval struct {
	// Location is the source's repository or folder; Dir is set for a dir
	// source, which has no lock entry.
	Location Line
	Dir      bool
	// Parts are the parts of the config that go, or lose entries, in the
	// order source remove lists them.
	Parts []RemovalPart
	// Token is the backend's own, for RemoveSource to compare.
	Token any
}

// RemovalPart is a part of the config that goes, or loses entries.
type RemovalPart struct {
	// What names the part, such as "binding go-repos".
	What Line
	// Why says why the whole part goes; empty when it stays.
	Why Line
	// Entries are the entries that go from a part that stays, such as
	// "instructions team-ctx:go.md".
	Entries []Line
}

// SourceState is a source's state on this machine, the one its row shows.
type SourceState int

const (
	// SourceUpToDate is a repo source whose accepted commit is the newest
	// that a check found.
	SourceUpToDate SourceState = iota
	// SourceUpdate is a commit that a check found and the user hasn't
	// reviewed.
	SourceUpdate
	// SourceToReview is a repo source with no accepted commit of what the
	// config says it follows: a new source, or one whose address, ref or
	// subdir changed.
	SourceToReview
	// SourceCheckFailed is an update check that failed.
	SourceCheckFailed
	// SourceNotDownloaded is an accepted commit that this machine doesn't
	// have.
	SourceNotDownloaded
	// SourceToTrust is a dir source in a repository with remotes that was
	// never trusted; SourceTrustAgain one whose remotes changed since.
	SourceToTrust
	SourceTrustAgain
	// SourceLive is a dir source that is read live.
	SourceLive
	// SourceNotHere is a source that isn't on this machine.
	SourceNotHere
	// SourceBroken is a source with errors; Doctor shows them.
	SourceBroken
	// SourceInactive is a source that isn't read for another reason; Why
	// says it.
	SourceInactive
)

// canReview reports whether enter fetches and reviews the source.
func (s *Source) canReview() bool {
	return !s.Dir && s.State != SourceBroken && s.State != SourceNotHere
}

func (s *Source) canTrust() bool {
	return s.State == SourceToTrust || s.State == SourceTrustAgain
}

// The keys of Sources.
var (
	keyReview   = key.NewBinding(key.WithKeys("enter", "r"), key.WithHelp("enter", "review"))
	keyCheckNow = key.NewBinding(key.WithKeys("c"), key.WithHelp("c", "check now"))
	keyTrust    = key.NewBinding(key.WithKeys("t"), key.WithHelp("t", "trust"))
	keyDownload = key.NewBinding(key.WithKeys("D"), key.WithHelp("D", "download"))
	keyRemove   = key.NewBinding(key.WithKeys("x"), key.WithHelp("x", "remove"))
	keySkills   = key.NewBinding(key.WithKeys("s"), key.WithHelp("s", "skills"))
)

// sourcesScreen is Sources: the sources, their updates and the review.
type sourcesScreen struct {
	a    *app
	data SourcesData
	sel  int
	// note is what the last action did, or why it failed.
	note   string
	failed bool
	// checking is the source that a check now runs for.
	checking string
}

func newSources(a *app) Screen { return &sourcesScreen{a: a} }

func (s *sourcesScreen) Load(snap *Snapshot) {
	name := ""
	if r := s.row(); r != nil {
		name = r.Name
	}
	s.data = snap.Sources
	s.sel = 0
	s.selectName(name)
}

// selectName selects the source called name, when there is one.
func (s *sourcesScreen) selectName(name string) bool {
	for i, r := range s.data.Sources {
		if r.Name == name {
			s.sel = i
			return true
		}
	}
	return false
}

// row is the selected source, nil for none.
func (s *sourcesScreen) row() *Source {
	if s.sel < 0 || s.sel >= len(s.data.Sources) {
		return nil
	}
	return &s.data.Sources[s.sel]
}

// sourceNoteMsg is what an action of Sources did, for the screen's note.
// The snapshot is read again after it.
type sourceNoteMsg struct {
	note   string
	failed bool
}

// checkedMsg is the end of a check now.
type checkedMsg struct {
	name  string
	found Line
	err   error
}

// trustViewMsg is the trust dialog's data, read in the background.
type trustViewMsg struct {
	name string
	view *TrustView
	err  error
}

// openSourceMsg selects source name on Sources and opens what it needs:
// the review of an update, the trust dialog, or only its row and card.
type openSourceMsg struct {
	name string
	open sourceTarget
}

// sourceTarget is where a Sources item is handled.
type sourceTarget int

const (
	targetRow sourceTarget = iota
	targetReview
	targetTrust
)

func (s *sourcesScreen) Update(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case sourceNoteMsg:
		s.note, s.failed = msg.note, msg.failed
		return reload, true
	case checkedMsg:
		if s.checking == msg.name {
			s.checking = ""
		}
		switch {
		case msg.err != nil:
			s.note, s.failed = "checking "+msg.name+" failed: "+msg.err.Error(), true
		case msg.found.Empty():
			s.note, s.failed = "checked "+msg.name, false
		default:
			s.note, s.failed = "checked "+msg.name+": its newest commit is "+msg.found.String(), false
		}
		return reload, true
	case trustViewMsg:
		if msg.err != nil {
			s.note, s.failed = msg.err.Error(), true
			return nil, true
		}
		return openDialog(&trustDialog{a: s.a, name: msg.name, view: msg.view}), true
	case openSourceMsg:
		if !s.selectName(msg.name) {
			return nil, true
		}
		switch msg.open {
		case targetReview:
			return s.review(s.row()), true
		case targetTrust:
			return s.trust(s.row()), true
		}
		return nil, true
	case tea.KeyPressMsg:
		return s.key(msg)
	}
	return nil, false
}

func (s *sourcesScreen) key(k tea.KeyPressMsg) (tea.Cmd, bool) {
	switch {
	case key.Matches(k, keyUp):
		s.sel = max(s.sel-1, 0)
		return nil, true
	case key.Matches(k, keyDown):
		s.sel = min(s.sel+1, max(len(s.data.Sources)-1, 0))
		return nil, true
	}
	r := s.row()
	if r == nil {
		return nil, false
	}
	b, ctx, name := s.a.backend, s.a.ctx, r.Name
	switch {
	case key.Matches(k, keyReview) && r.canReview():
		return s.review(r), true
	case key.Matches(k, keyCheckNow) && r.CanCheck:
		if s.checking != "" {
			return nil, true
		}
		s.checking, s.note, s.failed = name, "", false
		return func() tea.Msg {
			found, err := b.CheckNow(ctx, name)
			return checkedMsg{name, found, err}
		}, true
	case key.Matches(k, keyTrust) && r.canTrust():
		return s.trust(r), true
	case key.Matches(k, keyDownload) && r.Missing:
		s.note, s.failed = "downloading "+name+"…", false
		return s.a.write("downloading "+name, func() tea.Msg {
			done, err := b.Download(ctx, name)
			if err != nil {
				return sourceNoteMsg{"downloading " + name + " failed: " + NewLine(err.Error()).String(), true}
			}
			return sourceNoteMsg{done.String(), false}
		}), true
	case key.Matches(k, keySkills) && r.Readable:
		s.note = ""
		d := &offerDialog{name: name, src: *r, loading: true}
		return openDialogThen(d, func() tea.Msg {
			o, err := b.SourceSkills(ctx, name)
			return offerMsg{d, o, err}
		}), true
	case key.Matches(k, keyRemove):
		s.note = ""
		return openDialog(&removeDialog{a: s.a, name: r.Name, removal: r.Removal}), true
	}
	return nil, false
}

// review opens the review dialog of r, which starts its fetch.
func (s *sourcesScreen) review(r *Source) tea.Cmd {
	s.note = ""
	d := newReviewDialog(s.a, r.Name)
	return openDialogThen(d, d.fetch())
}

// trust reads what trusting r records, for its dialog.
func (s *sourcesScreen) trust(r *Source) tea.Cmd {
	s.note = ""
	b, ctx, name := s.a.backend, s.a.ctx, r.Name
	return func() tea.Msg {
		v, err := b.TrustView(ctx, name)
		return trustViewMsg{name, v, err}
	}
}

func (s *sourcesScreen) Keys() []key.Binding {
	ks := []key.Binding{keyMove}
	if r := s.row(); r != nil {
		for _, k := range []struct {
			b  key.Binding
			ok bool
		}{{keyReview, r.canReview()}, {keyCheckNow, r.CanCheck}, {keyTrust, r.canTrust()}, {keyDownload, r.Missing}, {keySkills, r.Readable}, {keyRemove, true}} {
			if k.ok {
				ks = append(ks, k.b)
			}
		}
	}
	return ks
}

func (s *sourcesScreen) Status(p theme.Palette) (string, string) {
	n := len(s.data.Sources)
	sub := "1 source"
	if n != 1 {
		sub = fmt.Sprintf("%d sources", n)
	}
	var last time.Time
	for _, r := range s.data.Sources {
		if r.Checked.After(last) {
			last = r.Checked
		}
	}
	if !last.IsZero() {
		sub += " · checked " + s.age(last) + " ago"
	}
	return theme.Paint(sub, p.Sub, p.Bg, false), theme.Paint("checks run in the background", p.Dim, p.Bg, false)
}

// age is how long ago t was.
func (s *sourcesScreen) age(t time.Time) string { return ago(max(s.a.now().Sub(t), 0)) }

func (s *sourcesScreen) View(p theme.Palette, w, h int) []string {
	bg := p.Bg
	text := func(t string, fg color.Color) []string {
		var out []string
		for _, l := range theme.Wrap(t, w-4) {
			out = append(out, theme.Row(w, bg, theme.Space(2, bg), theme.Paint(l, fg, bg, false)))
		}
		return out
	}
	if len(s.data.Sources) == 0 {
		out := text("No sources in the config.", p.Sub)
		return theme.Block(append(out, s.noteLines(p, w)...), w, h, bg)
	}
	below := append([]string{theme.Space(w, bg)}, s.card(p, w)...)
	below = append(below, s.noteLines(p, w)...)
	// The table keeps at least three rows; what is below it gives way.
	below = below[:min(len(below), max(h-2-min(len(s.data.Sources), 3), 0))]
	n := max(h-2-len(below), 1)
	top := min(max(s.sel-n+1, 0), max(len(s.data.Sources)-n, 0))
	return theme.Block(append(s.table(p, w, top, n), below...), w, h, bg)
}

// table is the sources' table, with rows top to top+n.
func (s *sourcesScreen) table(p theme.Palette, w, top, n int) []string {
	heads := []string{"", "NAME", "FOLLOWS", "ACCEPTED", "STATE", "BINDINGS", "CHECKED"}
	widths := []int{3, 15, 13, 9, 0, bindingsWidth, 7}
	wide := w >= 90
	if !wide {
		heads = []string{"", "NAME", "STATE", "BINDINGS", "CHECKED"}
		widths = []int{3, 15, 0, bindingsWidth, 7}
	}
	var rows [][]theme.Cell
	for _, r := range s.data.Sources[top:min(top+n, len(s.data.Sources))] {
		icon, state := s.stateCells(p, &r)
		checked := theme.Cell{C: p.Dim}
		if !r.Checked.IsZero() {
			checked.S = s.age(r.Checked)
		}
		row := []theme.Cell{icon, {S: r.Name, C: p.Text, Bold: true}}
		if wide {
			row = append(row, theme.Cell{S: r.Follows.String(), C: p.Sub}, theme.Cell{S: r.Accepted.String(), C: p.Detail})
		}
		rows = append(rows, append(row, state, theme.Cell{S: bindingsCell(r.UsedBy, bindingsWidth-1), C: p.Sub}, checked))
	}
	return p.Table(w, heads, widths, rows, s.sel-top)
}

// bindingsWidth is the width of the table's BINDINGS column.
const bindingsWidth = 13

// bindingsCell is the names joined with commas in at most w cells: the
// names that fit, then +N for the others. The card lists them all.
func bindingsCell(names []Line, w int) string {
	for k := len(names); k > 0; k-- {
		s := joinSep(names[:k], ", ")
		if k < len(names) {
			s += fmt.Sprintf(" +%d", len(names)-k)
		}
		if theme.Width(s) <= w {
			return s
		}
	}
	if len(names) == 0 {
		return ""
	}
	more := ""
	if len(names) > 1 {
		more = fmt.Sprintf(" +%d", len(names)-1)
	}
	return ansi.Truncate(names[0].String(), max(w-theme.Width(more), 1), "…") + more
}

// stateCells are the icon and the state of a row.
func (s *sourcesScreen) stateCells(p theme.Palette, r *Source) (icon, state theme.Cell) {
	warn := func(t string) (theme.Cell, theme.Cell) {
		return theme.Cell{S: "!", C: p.Warn, Bold: true}, theme.Cell{S: t, C: p.Warn}
	}
	if s.checking == r.Name {
		return theme.Cell{S: "…", C: p.Dim}, theme.Cell{S: "checking…", C: p.Dim}
	}
	switch r.State {
	case SourceUpdate:
		t := "new commit " + r.Head.String()
		if strings.HasPrefix(r.Follows.String(), "tag ") {
			t = "the tag moved to " + r.Head.String()
		}
		return theme.Cell{S: "●", C: p.Detail, Bold: true}, theme.Cell{S: t, C: p.Detail}
	case SourceToReview:
		return warn("review it to use it")
	case SourceCheckFailed:
		return theme.Cell{S: "✕", C: p.Err, Bold: true}, theme.Cell{S: "fetch failed", C: p.Err}
	case SourceNotDownloaded:
		return warn("not downloaded")
	case SourceToTrust:
		return warn("not trusted: trust it to read it")
	case SourceTrustAgain:
		return warn("remotes changed: trust it again")
	case SourceLive:
		return theme.Cell{S: "○", C: p.Dim, Bold: true}, theme.Cell{S: "read live, no review", C: p.Dim}
	case SourceNotHere:
		return theme.Cell{S: "○", C: p.Dim, Bold: true}, theme.Cell{S: "not on this machine", C: p.Dim}
	case SourceBroken:
		return theme.Cell{S: "✕", C: p.Err, Bold: true}, theme.Cell{S: "errors: see Doctor", C: p.Err}
	case SourceInactive:
		return warn("not read: see below")
	}
	ok := theme.Cell{S: "✓", C: p.Ok, Bold: true}
	switch {
	case r.Rev:
		return ok, theme.Cell{S: "changes only when you edit rev", C: p.Dim}
	case r.ChecksOff:
		return ok, theme.Cell{S: "update checks off", C: p.Dim}
	case !r.Dismissed.Empty():
		return ok, theme.Cell{S: "up to date · " + r.Dismissed.String() + " dismissed", C: p.Dim}
	}
	return ok, theme.Cell{S: "up to date", C: p.Dim}
}

// card is the selected source in full: where it is, what it gives, who
// uses it, and its update or what it needs.
func (s *sourcesScreen) card(p theme.Palette, w int) []string {
	r := s.row()
	if r == nil {
		return nil
	}
	c := p.Raised
	iw := w - 4
	var lines []string
	field := func(name, value string, fg color.Color) {
		for i, l := range theme.Wrap(value, iw-10) {
			label := ""
			if i == 0 {
				label = name
			}
			lines = append(lines, theme.Fit(theme.Paint(label, p.Dim, c, false), 10, c)+theme.Paint(l, fg, c, false))
		}
	}
	lines = append(lines, theme.Paint(r.Name, p.Text, c, true)+theme.Paint("   "+r.Location.String(), p.Dim, c, false), "")
	if !r.Dir {
		follows := "follows " + r.Follows.String()
		if !r.Accepted.Empty() {
			follows += " · accepted " + r.Accepted.String()
		}
		field("commit", follows, p.Sub)
	}
	gives := "no manifest: bindings take its files by path"
	if r.Manifest {
		gives = "nothing in its manifest"
		if len(r.Gives) > 0 {
			gives = joinSep(r.Gives, " · ")
		}
	}
	field("gives", gives, p.Sub)
	usedBy := "no binding uses it"
	if len(r.UsedBy) > 0 {
		usedBy = "bindings " + joinSep(r.UsedBy, ", ")
	}
	field("used by", usedBy, p.Sub)
	label, value, warn := s.stateField(r)
	fg := p.Sub
	switch {
	case r.State == SourceUpdate:
		fg = p.Detail
	case warn:
		fg = p.Warn
	}
	field(label, value, fg)
	if !r.CheckErr.Empty() {
		field("check", "the last check failed: "+r.CheckErr.String(), p.Err)
	}
	var bs []string
	for _, k := range s.Keys()[1:] {
		hl := k.Help()
		label := map[string]string{"review": "Review", "check now": "Check now", "trust": "Trust", "download": "Download", "skills": "Skills", "remove": "Remove"}[hl.Desc]
		if hl.Desc == "review" && r.State == SourceUpdate {
			label = "Review the update"
		}
		bs = append(bs, p.Button(hl.Key, label, len(bs) == 0, c))
	}
	if len(bs) > 0 {
		lines = append(lines, "")
	}
	// The buttons that don't fit go on the next line.
	row := ""
	for i, b := range bs {
		next := row + theme.Space(2, c) + b
		if i == 0 {
			next = b
		}
		if i > 0 && theme.Width(next) > iw {
			lines, next = append(lines, row), b
		}
		row = next
	}
	if row != "" {
		lines = append(lines, row)
	}
	return p.Card(w, lines...)
}

// stateField is the card's line about the source's state: its label, its
// text, and whether it needs the user.
func (s *sourcesScreen) stateField(r *Source) (label, value string, warn bool) {
	switch r.State {
	case SourceUpdate:
		v := r.Accepted.String() + " → " + r.Head.String()
		if !r.Checked.IsZero() {
			v += " · found " + s.age(r.Checked) + " ago"
		}
		return "update", v + "; review it to accept or dismiss it", true
	case SourceToReview, SourceNotDownloaded, SourceInactive, SourceBroken, SourceNotHere:
		return "state", r.Why.String(), r.State != SourceNotHere
	case SourceCheckFailed:
		v := "not known: the last check failed"
		if !r.CheckFailed.IsZero() {
			v += " " + s.age(r.CheckFailed) + " ago"
		}
		if !r.Checked.IsZero() {
			v += "; the last one that worked was " + s.age(r.Checked) + " ago"
		}
		return "update", v, true
	case SourceToTrust, SourceTrustAgain:
		return "trust", strings.TrimSuffix(r.Why.String(), ".") + ". Press t to trust it.", true
	case SourceLive:
		return "state", "read live: its changes apply without review", false
	}
	switch {
	case r.Rev:
		return "update", "it changes only when you edit rev in the config", false
	case r.ChecksOff:
		return "update", "background checks are off (check-updates: false); c checks it now", false
	}
	v := "up to date"
	if !r.Checked.IsZero() {
		v += ", checked " + s.age(r.Checked) + " ago"
	}
	if !r.Dismissed.Empty() {
		v += "; you dismissed " + r.Dismissed.String()
	}
	return "update", v, false
}

func joinSep(ls []Line, sep string) string {
	ss := make([]string, len(ls))
	for i, l := range ls {
		ss[i] = l.String()
	}
	return strings.Join(ss, sep)
}

// noteLines are the last action's note.
func (s *sourcesScreen) noteLines(p theme.Palette, w int) []string {
	if s.note == "" {
		return nil
	}
	bg := p.Bg
	icon, fg := "✓ ", p.Ok
	if s.failed {
		icon, fg = "✕ ", p.Err
	}
	out := []string{theme.Space(w, bg)}
	for i, l := range theme.Wrap(NewLine(s.note).String(), w-6) {
		if i > 0 {
			icon = "  "
		}
		out = append(out, theme.Row(w, bg, theme.Space(2, bg), theme.Paint(icon, fg, bg, true), theme.Paint(l, fg, bg, false)))
	}
	return out
}

// sourcesAttention is what needs the user on Sources: updates to review,
// sources to review before they are used, failed checks, dir sources to
// trust, and accepted commits that aren't downloaded.
func sourcesAttention(snap *Snapshot) []Item {
	var out []Item
	for i := range snap.Sources.Sources {
		for _, it := range sourceItems(&snap.Sources.Sources[i]) {
			out = append(out, it.item)
		}
	}
	return out
}

// sourceItem is a Sources item, with where enter on it opens: the review
// of an update or of a source to review, the trust dialog, or the row
// with its card, whose keys check now and download.
type sourceItem struct {
	item Item
	open openSourceMsg
}

// sourceItems are the items of source r, in the order sourcesAttention
// gives them.
func sourceItems(r *Source) []sourceItem {
	var out []sourceItem
	add := func(it Item, target sourceTarget) {
		open := openSourceMsg{r.Name, target}
		it.Screen = Sources
		it.Open = tea.Batch(goTo(Sources, FixNone, r.Name), func() tea.Msg { return open })
		out = append(out, sourceItem{it, open})
	}
	switch {
	case !r.Head.Empty():
		add(Item{Title: NewLine("Review update · " + r.Name), Detail: NewLine(r.Accepted.String() + " → " + r.Head.String()),
			Icon: "●", At: r.Checked, Source: r}, targetReview)
	case r.State == SourceToReview:
		add(Item{Title: NewLine("Review " + r.Name + " to use it"), Detail: NewLine("follows " + r.Follows.String()),
			Icon: "●", Source: r}, targetReview)
	}
	if !r.CheckErr.Empty() {
		add(Item{Title: NewLine("Fetch failed · " + r.Name), Detail: r.CheckErr, Icon: "✕", Err: true, At: r.CheckFailed}, targetRow)
	}
	switch r.State {
	case SourceToTrust:
		add(Item{Title: NewLine("Trust " + r.Name), Detail: NewLine("a dir source in a repository, never trusted here"), Icon: "!"}, targetTrust)
	case SourceTrustAgain:
		add(Item{Title: NewLine("Trust " + r.Name + " again"), Detail: NewLine("its remotes changed"), Icon: "!"}, targetTrust)
	}
	if r.Missing {
		add(Item{Title: NewLine("Download " + r.Name), Detail: NewLine("commit " + r.Accepted.String() + " isn't on this machine"), Icon: "↓"}, targetRow)
	}
	return out
}

// TrustView is what trusting a dir source records: its folder and the
// remotes of its repository.
type TrustView struct {
	// Dir is the folder as the config has it; Path the folder without
	// symlinks, with ~.
	Dir, Path Line
	Remotes   []Line
	// Real and URLs are the folder and the remotes as the trust records
	// them, for Trust to compare.
	Real string
	URLs []string
}

// trustDoneMsg is the end of a trust from d.
type trustDoneMsg struct {
	d     *trustDialog
	fresh *TrustView
	err   error
}

// trustDialog shows what trusting a dir source records, and records
// exactly that on t or enter, once all of it was shown: when it doesn't
// fit, t shows the rest first.
type trustDialog struct {
	a    *app
	name string
	view *TrustView
	busy bool
	// changed is set when the folder or its remotes changed since the
	// dialog showed them; err is a failed trust.
	changed bool
	err     error
	// off is the first row shown, page the rows at the last draw; seen is
	// set once the last row was shown.
	off, page int
	seen      bool
}

var keyTrustConfirm = key.NewBinding(key.WithKeys("t", "enter"), key.WithHelp("t", "trust"))

func (d *trustDialog) Title() string       { return "Trust " + d.name }
func (d *trustDialog) Width(w int) int     { return min(w-20, 76) }
func (d *trustDialog) Keys() []key.Binding { return []key.Binding{keyReviewScroll, keyTrustConfirm} }

// Busy is set while the trust is written.
func (d *trustDialog) Busy() bool { return d.busy }

func (d *trustDialog) Update(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case trustDoneMsg:
		if msg.d != d {
			return nil, false
		}
		d.busy = false
		switch {
		case msg.err != nil:
			d.err = msg.err
		case msg.fresh != nil:
			d.view, d.changed, d.err, d.off, d.seen = msg.fresh, true, nil, 0, false
		default:
			note := "trusted " + d.name + ": " + d.view.Dir.String() + " is read live while its repository has these remotes"
			return tea.Batch(closeDialog(d), func() tea.Msg { return sourceNoteMsg{note, false} }), true
		}
		return nil, true
	case tea.KeyPressMsg:
		switch {
		case d.busy:
			// The write runs to its end: esc doesn't leave it unseen.
			return nil, true
		case key.Matches(msg, keyUp):
			d.off--
			return nil, true
		case key.Matches(msg, keyDown):
			d.off++
			return nil, true
		case !key.Matches(msg, keyTrustConfirm):
			return nil, false
		case !d.seen:
			d.off += max(d.page-1, 1)
			return nil, true
		}
		d.busy = true
		b, ctx, name, v := d.a.backend, d.a.ctx, d.name, d.view
		return d.a.write("trusting "+name, func() tea.Msg {
			fresh, err := b.Trust(ctx, name, v)
			return trustDoneMsg{d, fresh, err}
		}), true
	}
	return nil, false
}

func (d *trustDialog) View(p theme.Palette, w, h int) []string {
	c := p.Panel
	var out []string
	para := func(s string, fg color.Color) {
		for _, l := range theme.Wrap(s, w) {
			out = append(out, theme.Row(w, c, theme.Paint(l, fg, c, false)))
		}
	}
	field := func(name string, values []string) {
		for i, v := range values {
			label := ""
			if i == 0 {
				label = name
			}
			// Every character, spaces too: it is what trust records.
			for j, l := range wrapCells(v, w-10) {
				if j > 0 {
					label = ""
				}
				out = append(out, theme.Row(w, c, theme.Fit(theme.Paint(label, p.Dim, c, false), 10, c), theme.Paint(l, p.Text, c, false)))
			}
		}
	}
	if d.changed {
		para("The folder or its remotes changed since this dialog opened: nothing was trusted. Check them again.", p.Warn)
		out = append(out, theme.Space(w, c))
	}
	field("folder", []string{d.view.Path.String()})
	if d.view.Dir.String() != d.view.Path.String() {
		field("config", []string{d.view.Dir.String()})
	}
	remotes := make([]string, len(d.view.Remotes))
	for i, r := range d.view.Remotes {
		remotes[i] = r.String()
	}
	field("remotes", remotes)
	out = append(out, theme.Space(w, c))
	para("Its files, servers and repo sets will be used as they are, without review, including other people's changes pulled into the folder.", p.Sub)
	para("When the remotes change, ctxtra stops reading it until you trust it again.", p.Dim)
	if d.err != nil {
		out = append(out, theme.Space(w, c))
		para("✕ "+NewLine(d.err.Error()).String(), p.Err)
	}
	page := max(h-2, 1)
	d.page = page
	d.off = max(min(d.off, len(out)-page), 0)
	end := min(d.off+page, len(out))
	d.seen = d.seen || end == len(out)
	where := ""
	if len(out) > page {
		where = theme.Paint(fmt.Sprintf("rows %d–%d of %d", d.off+1, end, len(out)), p.Dim, c, false)
	}
	out = append(out[d.off:end:end], theme.Space(w, c))
	label := "Trust"
	switch {
	case d.busy:
		label = "Trusting…"
	case !d.seen:
		label = "Show the rest"
	}
	bs := p.Button("t", label, true, c)
	if !d.busy {
		bs = p.Button("esc", "Cancel", false, c) + theme.Space(2, c) + bs
	}
	return append(out, theme.Split(where, bs, w, c))
}

// removeDoneMsg is the end of a remove from d.
type removeDoneMsg struct {
	d     *removeDialog
	fresh *SourceRemoval
	err   error
}

// removeDialog lists what removing a source takes out of the config, and
// removes exactly that on x or enter, once all of it was shown: when it
// doesn't fit, x shows the rest first.
type removeDialog struct {
	a       *app
	name    string
	removal SourceRemoval
	busy    bool
	// changed is set when what the remove takes out changed since the
	// dialog showed it; err is a failed remove.
	changed bool
	err     error
	// off is the first row shown, page the rows at the last draw; seen is
	// set once the last row was shown.
	off, page int
	seen      bool
}

var keyRemoveConfirm = key.NewBinding(key.WithKeys("x", "enter"), key.WithHelp("x", "remove"))

func (d *removeDialog) Title() string       { return "Remove " + d.name }
func (d *removeDialog) Width(w int) int     { return min(w-20, 76) }
func (d *removeDialog) Keys() []key.Binding { return []key.Binding{keyReviewScroll, keyRemoveConfirm} }

// Busy is set while the remove is written.
func (d *removeDialog) Busy() bool { return d.busy }

func (d *removeDialog) Update(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case removeDoneMsg:
		if msg.d != d {
			return nil, false
		}
		d.busy = false
		switch {
		case msg.err != nil:
			d.err = msg.err
		case msg.fresh != nil:
			d.removal, d.changed, d.err, d.off, d.seen = *msg.fresh, true, nil, 0, false
		default:
			note := "removed source " + d.name
			if len(d.removal.Parts) > 0 {
				note += " and every part of the config that named it"
			}
			return tea.Batch(closeDialog(d), func() tea.Msg { return sourceNoteMsg{note, false} }), true
		}
		return nil, true
	case tea.KeyPressMsg:
		switch {
		case d.busy:
			// The write runs to its end: esc doesn't leave it unseen.
			return nil, true
		case key.Matches(msg, keyUp):
			d.off--
			return nil, true
		case key.Matches(msg, keyDown):
			d.off++
			return nil, true
		case !key.Matches(msg, keyRemoveConfirm):
			return nil, false
		case !d.seen:
			d.off += max(d.page-1, 1)
			return nil, true
		}
		d.busy = true
		b, ctx, name, r := d.a.backend, d.a.ctx, d.name, d.removal
		return d.a.write("removing "+name, func() tea.Msg {
			fresh, err := b.RemoveSource(ctx, name, &r)
			return removeDoneMsg{d, fresh, err}
		}), true
	}
	return nil, false
}

func (d *removeDialog) View(p theme.Palette, w, h int) []string {
	c := p.Panel
	var out []string
	para := func(s string, fg color.Color) {
		for _, l := range theme.Wrap(s, w) {
			out = append(out, theme.Row(w, c, theme.Paint(l, fg, c, false)))
		}
	}
	if d.changed {
		para("The source or what names it changed since this dialog opened: nothing was removed. Check the list again.", p.Warn)
		out = append(out, theme.Space(w, c))
	}
	para("Removing "+d.name+" takes these out of the config:", p.Sub)
	out = append(out, theme.Space(w, c))
	type row struct {
		icon string
		gone bool
		what string
		text []string
	}
	rows := []row{{"✕", true, "source " + d.name, []string{d.removal.Location.String()}}}
	for _, pt := range d.removal.Parts {
		if !pt.Why.Empty() {
			rows = append(rows, row{"✕", true, pt.What.String(), []string{pt.Why.String()}})
			continue
		}
		var es []string
		for _, e := range pt.Entries {
			es = append(es, e.String())
		}
		rows = append(rows, row{"−", false, pt.What.String(), es})
	}
	lw := 0
	for _, r := range rows {
		lw = max(lw, theme.Width(r.what))
	}
	lw = min(lw+2, w/2)
	for _, r := range rows {
		icon, fg := theme.Paint(r.icon+" ", p.Warn, c, true), p.Sub
		if r.gone {
			icon = theme.Paint(r.icon+" ", p.Err, c, true)
		}
		label := theme.Fit(theme.Paint(ansi.Truncate(r.what, lw-1, "…"), p.Text, c, false), lw, c)
		first := true
		for _, t := range r.text {
			for _, l := range wrapCells(t, max(w-2-lw, 1)) {
				lead := theme.Space(2+lw, c)
				if first {
					lead, first = icon+label, false
				}
				out = append(out, theme.Row(w, c, lead, theme.Paint(l, fg, c, false)))
			}
		}
	}
	out = append(out, theme.Space(w, c))
	rest := "Its folder stays on disk. Other parts of the config stay as they are."
	if !d.removal.Dir {
		rest = "Its accepted commit goes from ctxtra.lock. Other parts of the config stay as they are."
	}
	para(rest, p.Dim)
	if d.err != nil {
		out = append(out, theme.Space(w, c))
		para("✕ "+NewLine(d.err.Error()).String(), p.Err)
	}
	page := max(h-2, 1)
	d.page = page
	d.off = max(min(d.off, len(out)-page), 0)
	end := min(d.off+page, len(out))
	d.seen = d.seen || end == len(out)
	where := ""
	if len(out) > page {
		where = theme.Paint(fmt.Sprintf("rows %d–%d of %d", d.off+1, end, len(out)), p.Dim, c, false)
	}
	out = append(out[d.off:end:end], theme.Space(w, c))
	label := "Remove"
	switch {
	case d.busy:
		label = "Removing…"
	case !d.seen:
		label = "Show the rest"
	}
	bs := p.Button("x", label, true, c)
	if !d.busy {
		bs = p.Button("esc", "Cancel", false, c) + theme.Space(2, c) + bs
	}
	return append(out, theme.Split(where, bs, w, c))
}
