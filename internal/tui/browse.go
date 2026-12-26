package tui

import (
	"context"
	"fmt"
	"image/color"
	"slices"
	"strings"
	"unicode"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ctxtra/ctxtra/internal/tui/theme"
)

// BrowseBackend is what Browse does through the backend.
type BrowseBackend interface {
	// Browse lists what the sources that this machine can read offer. It
	// reads local files only.
	Browse(ctx context.Context) (*BrowseData, error)
	// BrowseFile reads the start of it's file for a preview: a file, or a
	// skill's SKILL.md.
	BrowseFile(ctx context.Context, it BrowseItem) (FilePreview, error)
	// AddToBinding adds it to binding name: an entry at the end of the
	// binding's list for its kind. Only the binding's text changes in the
	// config.
	AddToBinding(ctx context.Context, name string, it BrowseItem) error
}

// BrowseData is what the sources on this machine offer.
type BrowseData struct {
	// Items are by source, in the config's order: each source's
	// collections, skills, servers and repo sets, then its files.
	Items []BrowseItem
	// Capped are the sources with more files than Items lists; Limit is
	// how many files of a source it lists at most.
	Capped []Line
	Limit  int
}

// BrowseItem is a file, a skill, a server, a collection or a repo set of a
// source.
type BrowseItem struct {
	Kind   EntryKind
	Source Line
	// Name is a file's path in its source, or the name of the others.
	Name Line
	// Path is a skill's folder in its source; empty for the others.
	Path Line
	// Title is a file's first heading, a skill's description or a server's
	// notes.
	Title Line
	// Preview is the first lines of a file with text, or a collection as
	// its manifest writes it.
	Preview Text
	// About says more: what a collection adds, where a server runs, a repo
	// set's repositories.
	About Line
	// Hidden is a file that the source's repository keeps for itself, such
	// as its readme. It is listed on request.
	Hidden bool
	// UsedBy are the bindings that add it; for a repo set, the bindings
	// that name it.
	UsedBy []Line
	// Unapproved is a server that a binding can't add before it is
	// approved on this machine.
	Unapproved bool
	// Ref names it for the backend: SOURCE:PATH or SOURCE:NAME.
	Ref string
}

// browsePreviewLines are the lines of a preview that the card shows.
const browsePreviewLines = 3

// browseKinds are what t shows in turn: everything, then one kind.
var browseKinds = []struct {
	name string
	kind EntryKind
}{{"all", -1}, {"instructions", Instruction}, {"skills", Skill}, {"servers", Server}, {"collections", Collection}, {"repo sets", RepoSet}}

// The keys of Browse.
var (
	keySearch      = key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "search"))
	keyBrowseKind  = key.NewBinding(key.WithKeys("t"), key.WithHelp("t", "kind"))
	keyBrowseShow  = key.NewBinding(key.WithKeys("h"), key.WithHelp("h", "repo files"))
	keyBrowseOpen  = key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "preview"))
	keyBrowseAdd   = key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "add to binding"))
	keyBrowseMove  = key.NewBinding(key.WithKeys("up", "down", "k", "j", "ctrl+d", "ctrl+u"), key.WithHelp("↑↓", "move"))
	keySearchDone  = key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "done"))
	keySearchClear = key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "clear"))
	keySearchMove  = key.NewBinding(key.WithKeys("up", "down"), key.WithHelp("↑↓", "move"))
)

// browseScreen is Browse: what all sources offer, searchable, with a card
// of the selected item.
type browseScreen struct {
	a        *app
	data     BrowseData
	bindings []Binding
	// opened is set once the screen was shown: from then on each snapshot
	// reads the sources again. seq numbers the reads; a read's answer for
	// an older one is dropped.
	opened, loading bool
	seq             int
	err             error
	// query is the search; typing is set while keys go to it.
	query  []rune
	typing bool
	kind   int
	hidden bool
	// shown are the items that match, as indexes into data.Items; sel is
	// the selected one among them, top the first row drawn and page the
	// rows at the last draw.
	shown          []int
	sel, top, page int
	note           string
	failed         bool
}

func newBrowse(a *app) Screen { return &browseScreen{a: a} }

func browseAttention(*Snapshot) []Item { return nil }

func (s *browseScreen) Load(snap *Snapshot) { s.bindings = snap.Bindings.Bindings }

// Open reads the sources the first time the screen shows.
func (s *browseScreen) Open() tea.Cmd {
	if s.opened {
		return nil
	}
	s.opened = true
	return s.read()
}

// Refresh reads the sources again after a snapshot, once they were read.
func (s *browseScreen) Refresh() tea.Cmd {
	if !s.opened {
		return nil
	}
	return s.read()
}

type browseMsg struct {
	seq  int
	data *BrowseData
	err  error
}

// browseNoteMsg is what an add did, for the screen's note. The snapshot
// is read again after it.
type browseNoteMsg struct{ note string }

func (s *browseScreen) read() tea.Cmd {
	s.seq++
	s.loading = true
	seq, b, ctx := s.seq, s.a.backend, s.a.ctx
	return func() tea.Msg {
		d, err := b.Browse(ctx)
		return browseMsg{seq, d, err}
	}
}

func (s *browseScreen) Update(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case browseMsg:
		if msg.seq != s.seq {
			return nil, true
		}
		var was BrowseItem
		if it := s.item(); it != nil {
			was = *it
		}
		s.loading, s.err = false, msg.err
		if msg.data != nil {
			s.data = *msg.data
		}
		s.filter()
		s.sel = max(slices.IndexFunc(s.shown, func(i int) bool {
			it := s.data.Items[i]
			return it.Kind == was.Kind && it.Ref == was.Ref
		}), 0)
		return nil, true
	case browseNoteMsg:
		s.note, s.failed = msg.note, false
		return reload, true
	case tea.PasteMsg:
		if s.typing {
			s.typed(strings.Join(strings.Fields(msg.Content), " "))
			return nil, true
		}
	case tea.KeyPressMsg:
		if s.typing {
			return s.typeKey(msg), true
		}
		return s.key(msg)
	}
	return nil, false
}

// typeKey is a key while the search has the keyboard: every key but ctrl+c
// stays here, so that letters such as q are text.
func (s *browseScreen) typeKey(k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "enter":
		s.typing = false
	case "esc":
		s.typing, s.query = false, nil
		s.refilter()
	case "up":
		s.selectRow(s.sel - 1)
	case "down":
		s.selectRow(s.sel + 1)
	case "backspace":
		if n := len(s.query); n > 0 {
			s.query = s.query[:n-1]
			s.refilter()
		}
	case "ctrl+u":
		s.query = nil
		s.refilter()
	default:
		if k.Text != "" {
			s.typed(k.Text)
		}
	}
	return nil
}

// typed adds text to the search, without control characters.
func (s *browseScreen) typed(text string) {
	for _, r := range text {
		if unicode.IsPrint(r) {
			s.query = append(s.query, r)
		}
	}
	s.refilter()
}

func (s *browseScreen) key(k tea.KeyPressMsg) (tea.Cmd, bool) {
	switch {
	case key.Matches(k, keySearch):
		s.typing, s.note = true, ""
	case key.Matches(k, keyUp):
		s.selectRow(s.sel - 1)
	case key.Matches(k, keyDown):
		s.selectRow(s.sel + 1)
	case key.Matches(k, keyHalfUp):
		s.selectRow(s.sel - max(s.page/2, 1))
	case key.Matches(k, keyHalfDown):
		s.selectRow(s.sel + max(s.page/2, 1))
	case key.Matches(k, keyBrowseKind):
		s.kind = (s.kind + 1) % len(browseKinds)
		s.refilter()
	case key.Matches(k, keyBrowseShow):
		s.hidden = !s.hidden
		s.refilter()
	case key.Matches(k, keyBack) && len(s.query) > 0:
		s.query = nil
		s.refilter()
	case key.Matches(k, keyBrowseOpen):
		it := s.item()
		if it == nil || !it.previewed() {
			return nil, true
		}
		e := ContextEntry{Kind: it.Kind, Name: it.Name, Source: it.Source}
		if it.Kind == Collection {
			text := strings.Join(it.Preview.Lines(), "\n")
			return openDialog(&contextFileDialog{entry: e, file: FilePreview{Text: it.Preview, Bytes: int64(len(text))}}), true
		}
		d := &contextFileDialog{entry: e, loading: true}
		b, ctx, item := s.a.backend, s.a.ctx, *it
		return openDialogThen(d, func() tea.Msg {
			file, err := b.BrowseFile(ctx, item)
			return contextFileMsg{d, file, err}
		}), true
	case key.Matches(k, keyBrowseAdd):
		it := s.item()
		if it == nil || it.Kind == RepoSet {
			return nil, true
		}
		s.note = ""
		return openDialog(newBrowseAddDialog(s.a, *it, s.bindings)), true
	default:
		return nil, false
	}
	return nil, true
}

// previewed reports whether enter shows it in full: a file, a skill's
// SKILL.md or a collection's text.
func (it *BrowseItem) previewed() bool {
	return it.Kind == Instruction || it.Kind == Skill || it.Kind == Collection && len(it.Preview.Lines()) > 0
}

// item is the selected item, nil for none.
func (s *browseScreen) item() *BrowseItem {
	if s.sel < 0 || s.sel >= len(s.shown) {
		return nil
	}
	return &s.data.Items[s.shown[s.sel]]
}

func (s *browseScreen) selectRow(i int) {
	s.sel = min(max(i, 0), max(len(s.shown)-1, 0))
}

// refilter filters again and selects the first match.
func (s *browseScreen) refilter() {
	s.filter()
	s.sel, s.top = 0, 0
}

// filter keeps the items of the chosen kind that match every word of the
// search in their name, path, title or source, in any case. Hidden files
// stay out unless h shows them. Items that match without their title come
// first: a long description matches short words by chance.
func (s *browseScreen) filter() {
	words := strings.Fields(strings.ToLower(string(s.query)))
	kind := browseKinds[s.kind].kind
	all := func(text string) bool {
		return !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) })
	}
	var byTitle []int
	s.shown = s.shown[:0]
	for i, it := range s.data.Items {
		if kind >= 0 && it.Kind != kind || it.Hidden && !s.hidden {
			continue
		}
		text := strings.ToLower(strings.Join([]string{it.Name.String(), it.Path.String(), it.Source.String()}, "\n"))
		switch {
		case all(text):
			s.shown = append(s.shown, i)
		case all(text + "\n" + strings.ToLower(it.Title.String())):
			byTitle = append(byTitle, i)
		}
	}
	s.shown = append(s.shown, byTitle...)
}

func (s *browseScreen) Keys() []key.Binding {
	if s.typing {
		return []key.Binding{keySearchMove, keySearchDone, keySearchClear}
	}
	ks := []key.Binding{keyBrowseMove, keySearch}
	if it := s.item(); it != nil {
		if it.previewed() {
			ks = append(ks, keyBrowseOpen)
		}
		if it.Kind != RepoSet {
			ks = append(ks, keyBrowseAdd)
		}
	}
	return append(ks, keyBrowseKind, keyBrowseShow)
}

func (s *browseScreen) Status(p theme.Palette) (string, string) {
	bg := p.Bg
	if !s.opened || s.loading && len(s.data.Items) == 0 {
		return "", theme.Paint("reading…", p.Dim, bg, false)
	}
	all := 0
	for _, it := range s.data.Items {
		if !it.Hidden || s.hidden {
			all++
		}
	}
	sub := commas(all) + " items"
	if all == 1 {
		sub = "1 item"
	}
	if len(s.shown) != all {
		sub = commas(len(s.shown)) + " of " + sub
	}
	right := ""
	if len(s.data.Capped) > 0 {
		right = fmt.Sprintf("%s: first %s files only", joinLines(s.data.Capped), commas(s.data.Limit))
	}
	return theme.Paint(sub, p.Sub, bg, false), theme.Paint(right, p.Dim, bg, false)
}

func (s *browseScreen) View(p theme.Palette, w, h int) []string {
	bg := p.Bg
	out := []string{theme.Row(w, bg, theme.Space(2, bg), theme.Paint("Find what your sources offer and add it to your bindings.", p.Sub, bg, false)),
		theme.Space(w, bg), s.searchRow(p, w), theme.Space(w, bg)}
	para := func(text string, fg color.Color) {
		for _, l := range theme.Wrap(text, w-4) {
			out = append(out, theme.Row(w, bg, theme.Space(2, bg), theme.Paint(l, fg, bg, false)))
		}
	}
	switch {
	case s.err != nil:
		para("✕ Can't read the sources: "+NewLine(s.err.Error()).String(), p.Err)
	case s.loading && len(s.data.Items) == 0:
		para("Reading the sources…", p.Dim)
	case len(s.data.Items) == 0:
		para("The sources on this machine offer nothing yet. Add a source with ctxtra source add, or download one on Sources.", p.Sub)
	case len(s.shown) == 0:
		para("Nothing matches.", p.Sub)
		hints := []string{}
		if len(s.query) > 0 {
			hints = append(hints, "esc clears the search")
		}
		if s.kind != 0 {
			hints = append(hints, "t shows other kinds")
		}
		if !s.hidden {
			hints = append(hints, "h shows the repositories' own files, such as readmes")
		}
		para(strings.Join(hints, "; ")+".", p.Dim)
	}
	note := noteLines(p, w, s.note, s.failed)
	if len(s.shown) == 0 {
		return theme.Block(append(out, note...), w, h, bg)
	}

	// On a short terminal the description and the gaps go, so that the
	// card shows in full.
	card, gap := s.card(p, w, false), []string{theme.Space(w, bg)}
	if h-len(out)-2-len(gap)-len(card)-len(note) < 3 {
		out, card, gap = out[2:], s.card(p, w, true), nil
	}
	rows := max(h-len(out)-2-len(gap)-len(card)-len(note), 3)
	s.page = rows
	s.top = min(max(s.top, s.sel-rows+1), s.sel)
	s.top = max(min(s.top, len(s.shown)-rows), 0)
	out = append(out, s.table(p, w, rows)...)
	out = append(out, gap...)
	out = append(out, card...)
	return theme.Block(append(out, note...), w, h, bg)
}

// searchRow is the search field, the kind shown and whether repositories'
// own files show.
func (s *browseScreen) searchRow(p theme.Palette, w int) string {
	bg := p.Bg
	kind := chip(p, "kind", browseKinds[s.kind].name)
	files := "repo files hidden"
	if s.hidden {
		files = "repo files shown"
	}
	right := kind + theme.Space(1, bg) + theme.Paint(" "+files+" ", p.Dim, bg, false)
	fw := max(w-2-theme.Width(right)-4, 10)
	in := p.Sunken
	text := NewLine(string(s.query)).String()
	var field string
	switch {
	case s.typing:
		if theme.Width(text) > fw-3 {
			text = "…" + ansi.TruncateLeft(text, theme.Width(text)-fw+4, "")
		}
		cursor := theme.Paint(" ", nil, p.Accent, false)
		if p.Plain {
			cursor = theme.Reverse(" ")
		}
		field = theme.Paint(" / ", p.Detail, in, true) + theme.Paint(text, p.Text, in, false) + cursor
	case text != "":
		field = theme.Paint(" / ", p.Detail, in, true) + theme.Paint(ansi.Truncate(text, fw-4, "…"), p.Text, in, false)
	default:
		field = theme.Paint(" / ", p.Detail, in, true) + theme.Paint("search names and titles", p.Dim, in, false)
	}
	return theme.Row(w, bg, theme.Space(2, bg), theme.Fit(field, fw, in), theme.Space(4, bg), right)
}

// kindIcon is the icon and color of a kind, as Context shows them.
func kindIcon(p theme.Palette, k EntryKind) (string, color.Color) {
	switch k {
	case Skill:
		return "✦", p.Skill
	case Server:
		return "◇", p.Server
	case Collection:
		return "▦", p.Detail
	case RepoSet:
		return "◎", p.Sub
	}
	return "▤", p.Instruction()
}

// table is the matching items, n rows from s.top.
func (s *browseScreen) table(p theme.Palette, w, n int) []string {
	widths := []int{3, 0, 16, 22}
	nameW := w - 2 - 3 - 16 - 22
	var rows [][]theme.Cell
	end := min(s.top+n, len(s.shown))
	for _, i := range s.shown[s.top:end] {
		it := s.data.Items[i]
		icon, ic := kindIcon(p, it.Kind)
		// A long path keeps its end, where paths differ.
		name := theme.Cell{S: cutStart(it.Name.String(), nameW-1)}
		if it.Hidden {
			name.C = p.Sub
		}
		if t := it.Title.String(); t != "" && t != it.Name.String() {
			name.More = "  " + t
		}
		rows = append(rows, []theme.Cell{{S: icon, C: ic}, name, {S: it.Source.String(), C: p.Sub}, {S: joinLines(it.UsedBy), C: p.Sub}})
	}
	return p.Table(w, []string{"", "NAME", "SOURCE", "USED BY"}, widths, rows, s.sel-s.top)
}

// kindWord is the kind in a sentence.
func kindWord(k EntryKind) string {
	return map[EntryKind]string{Instruction: "instruction", Skill: "skill", Server: "MCP server", Collection: "collection", RepoSet: "repo set"}[k]
}

// card is the selected item in full: its name and a preview, then labeled
// rows that say what it is, where it comes from and who uses it. compact
// leaves out the gap between them and shows less of a collection.
func (s *browseScreen) card(p theme.Palette, w int, compact bool) []string {
	it := s.item()
	if it == nil {
		return nil
	}
	c := p.Raised
	iw := w - 4
	icon, ic := kindIcon(p, it.Kind)
	lines := []string{theme.Paint(icon+" ", ic, c, true) + theme.Paint(ansi.Truncate(it.Name.String(), max(iw-2, 4), "…"), p.Text, c, true)}
	preview := it.Preview.Lines()
	most := browsePreviewLines
	switch {
	case it.Kind == Collection && !compact:
		most = 8
	case len(preview) == 0 && !it.Title.Empty():
		preview = theme.Wrap(it.Title.String(), iw)
	}
	switch {
	case len(preview) <= most:
	case it.Kind == Collection:
		more := fmt.Sprintf("… %d more lines: enter shows all", len(preview)-most+1)
		preview = append(preview[:most-1:most-1], more)
	default:
		preview = append(preview[:most-1:most-1], strings.Join(preview[most-1:], " "))
	}
	for _, l := range preview {
		// Every space stays: it is the file's or the manifest's text.
		lines = append(lines, theme.Paint(ansi.Truncate(l, iw, "…"), p.Sub, c, false))
	}
	if !compact {
		lines = append(lines, "")
	}
	const lw = 10
	field := func(name, value string, fg color.Color) {
		ls := theme.Wrap(value, iw-lw)
		if len(ls) > 2 {
			ls = append(ls[:1], ansi.Truncate(strings.Join(ls[1:], " "), iw-lw, "…"))
		}
		for i, l := range ls {
			label := ""
			if i == 0 {
				label = name
			}
			lines = append(lines, theme.Fit(theme.Paint(label, p.Dim, c, false), lw, c)+theme.Paint(l, fg, c, false))
		}
	}
	field("type", kindWord(it.Kind), ic)
	field("source", it.Source.String(), p.Text)
	if !it.Path.Empty() {
		field("folder", it.Path.String(), p.Text)
	}
	if !it.About.Empty() {
		label := map[EntryKind]string{Server: "runs", RepoSet: "repos"}[it.Kind]
		field(label, it.About.String(), p.Text)
	}
	used, label := "no binding uses it", "used by"
	if it.Kind == RepoSet {
		used, label = "no binding names it", "named by"
	}
	if len(it.UsedBy) > 0 {
		used = joinLines(it.UsedBy)
	}
	field(label, used, p.Text)
	switch {
	case it.Hidden:
		field("note", "the repository keeps this file for itself, such as a readme", p.Sub)
	case it.Kind == RepoSet:
		field("note", "a repo set says where a binding applies: add it in the config", p.Sub)
	case it.Unapproved:
		field("approval", "not approved on this machine", p.Warn)
	}
	return p.Card(w, lines...)
}

// newBrowseAddDialog is the dialog that adds it to one of bindings.
func newBrowseAddDialog(a *app, it BrowseItem, bindings []Binding) *browseAddDialog {
	d := &browseAddDialog{a: a, item: it}
	for _, b := range bindings {
		if !b.editable() {
			continue
		}
		d.names = append(d.names, b.Name)
		if slices.Contains(it.UsedBy, NewLine(b.Name)) {
			d.uses = append(d.uses, b.Name)
		}
	}
	// The first binding that doesn't add it yet.
	d.sel = max(slices.IndexFunc(d.names, func(n string) bool { return !slices.Contains(d.uses, n) }), 0)
	return d
}

// browseAddDialog lists the bindings to add an item to, and adds it to the
// selected one on enter. A server that isn't approved goes to its approval
// on MCP servers instead.
type browseAddDialog struct {
	a     *app
	item  BrowseItem
	names []string
	// uses are the bindings that already add the item.
	uses []string
	sel  int
	busy bool
	err  Text
}

// browseAddedMsg is the end of an add from d.
type browseAddedMsg struct {
	d    *browseAddDialog
	name string
	err  error
}

var (
	keyAddBinding = key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "add"))
	keyGoApprove  = key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "approve on MCP servers"))
)

func (d *browseAddDialog) Title() string {
	return "Add " + kindWord(d.item.Kind) + " " + d.item.Name.String()
}
func (d *browseAddDialog) Width(w int) int { return min(w-12, 76) }
func (d *browseAddDialog) Keys() []key.Binding {
	switch {
	case d.item.Unapproved:
		return []key.Binding{keyGoApprove}
	case len(d.names) == 0:
		return nil
	}
	return []key.Binding{keyMove, keyAddBinding}
}

// Busy is set while the add is written.
func (d *browseAddDialog) Busy() bool { return d.busy }

func (d *browseAddDialog) Update(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case browseAddedMsg:
		if msg.d != d {
			return nil, false
		}
		d.busy = false
		if msg.err != nil {
			d.err = NewText(msg.err.Error())
			return nil, true
		}
		note := "added " + NewLine(d.item.Ref).String() + " to " + msg.name
		return tea.Batch(closeDialog(d), func() tea.Msg { return browseNoteMsg{note} }), true
	case tea.KeyPressMsg:
		switch {
		case d.busy:
			// The write runs to its end: esc doesn't leave it unseen.
			return nil, true
		case d.item.Unapproved && key.Matches(msg, keyGoApprove):
			return tea.Batch(closeDialog(d), goTo(MCP, FixApprove, d.item.Ref)), true
		case d.item.Unapproved || len(d.names) == 0:
			return nil, false
		case key.Matches(msg, keyUp):
			d.sel, d.err = max(d.sel-1, 0), Text{}
		case key.Matches(msg, keyDown):
			d.sel, d.err = min(d.sel+1, len(d.names)-1), Text{}
		case key.Matches(msg, keyAddBinding):
			name := d.names[d.sel]
			if slices.Contains(d.uses, name) {
				return nil, true
			}
			d.busy, d.err = true, Text{}
			b, ctx, it := d.a.backend, d.a.ctx, d.item
			return d.a.write("adding "+NewLine(it.Ref).String()+" to "+name, func() tea.Msg {
				return browseAddedMsg{d, name, b.AddToBinding(ctx, name, it)}
			}), true
		default:
			return nil, false
		}
		return nil, true
	}
	return nil, false
}

// listKey is the binding's list that an item of kind k goes to.
func listKey(k EntryKind) string {
	return map[EntryKind]string{Instruction: "instructions", Skill: "skills", Server: "mcp-servers", Collection: "collections"}[k]
}

func (d *browseAddDialog) View(p theme.Palette, w, h int) []string {
	bg := p.Panel
	var out []string
	para := func(text string, fg color.Color) {
		for _, l := range theme.Wrap(text, w) {
			out = append(out, theme.Row(w, bg, theme.Paint(l, fg, bg, false)))
		}
	}
	switch {
	case d.item.Unapproved:
		para(NewLine(d.item.Ref).String()+" isn't approved on this machine, so a binding can't add it yet. Approve it on MCP servers first: the approval shows its definition.", p.Sub)
		out = append(out, theme.Space(w, bg), buttons(p, w, p.Button("enter", "Approve on MCP servers", true, bg), p.Button("esc", "Cancel", false, bg)))
		return out
	case len(d.names) == 0:
		para("The config has no binding that the app can change. Add one with ctxtra binding add.", p.Sub)
		out = append(out, theme.Space(w, bg), buttons(p, w, p.Button("esc", "Close", true, bg)))
		return out
	}
	para(fmt.Sprintf("Add %s to the end of a binding's %s. The rest of the config stays as written.", NewLine(d.item.Ref), listKey(d.item.Kind)), p.Sub)
	out = append(out, theme.Space(w, bg))
	// The list keeps room for the text, the error and the buttons.
	rows := max(h-len(out)-3-len(d.err.Lines()), 1)
	top := min(max(d.sel-rows+1, 0), max(len(d.names)-rows, 0))
	for i, name := range d.names[top:min(top+rows, len(d.names))] {
		i += top
		b := bg
		bar := theme.Space(2, b)
		if i == d.sel {
			b = p.Sel
			bar = theme.Paint("▌ ", p.Accent, b, true)
		}
		fg, more := p.Text, ""
		if slices.Contains(d.uses, name) {
			fg, more = p.Dim, "already adds it"
		}
		row := theme.Row(w, b, bar, theme.Fit(theme.Paint(name, fg, b, i == d.sel), w/2, b), theme.Paint(more, p.Dim, b, false))
		if p.Plain && i == d.sel {
			row = theme.Reverse(row)
		}
		out = append(out, row)
	}
	out = append(out, theme.Space(w, bg))
	for _, l := range d.err.Lines() {
		para("✕ "+l, p.Err)
	}
	label := "Add"
	if d.busy {
		label = "Adding…"
	}
	return append(out, buttons(p, w, p.Button("enter", label, true, bg), p.Button("esc", "Cancel", false, bg)))
}
