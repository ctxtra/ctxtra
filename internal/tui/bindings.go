package tui

import (
	"context"
	"fmt"
	"image/color"
	"strings"
	"unicode"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ctxtra/ctxtra/internal/tui/theme"
)

// BindingsBackend is what Bindings does through the backend. A binding is
// named by its name in the config.
type BindingsBackend interface {
	// RemoveBinding removes binding name from the config, as binding remove
	// does, when its text is still the one r shows. Otherwise it removes
	// nothing and returns the binding as it is now.
	RemoveBinding(ctx context.Context, name string, r *BindingRemoval) (fresh *BindingRemoval, err error)
	// RenameBinding gives binding name the name to. Only the name's text
	// changes in the config.
	RenameBinding(ctx context.Context, name, to string) error
	// EditBinding writes body as the YAML of binding name, as binding add
	// --replace --file does, when the binding's text is still the one was
	// has. Otherwise it writes nothing and returns the binding as it is now.
	EditBinding(ctx context.Context, name, body string, was *BindingEdit) (fresh *BindingEdit, err error)
	// BindingDiff is the change from the YAML old to new, line by line.
	BindingDiff(old, new string) []DefLine
}

// BindingsData is Bindings' part of the snapshot: the config's bindings,
// in order.
type BindingsData struct {
	Bindings []Binding
}

// Binding is one binding of the config: as written, and what it resolves
// to in a session where its conditions hold.
type Binding struct {
	// Name names the binding in actions; "" for a binding without a name.
	Name string
	// Broken is set when an error leaves out the binding.
	Broken bool
	// Errors are the binding's errors, its entries' included; Warnings
	// say why something it names isn't in what it adds.
	Errors   []Line
	Warnings []Line
	// Sources are the sources it uses, also through the config's
	// collections, skills and servers.
	Sources []Line
	// YAML is the binding as the config has it. NoYAML says why there is
	// none: then it can't be removed or renamed here.
	YAML   Text
	NoYAML Line
	// Where are its conditions: location, profiles and agents, with the
	// entries of the repo sets it links to. None applies everywhere.
	Where []WhereRow
	// Files, Skills and Servers are what it adds.
	Files, Skills, Servers []BindingItem
	// Removal is what removing it takes out of the config.
	Removal BindingRemoval
	// Edit is what the user's editor opens; nil when it can't be edited
	// here.
	Edit *BindingEdit
}

// WhereRow is one entry of a binding's conditions.
type WhereRow struct {
	// Key is the condition, such as "folders" or "repos"; the rows of one
	// key follow each other.
	Key string
	// Text is the entry without its !; Not is set for a ! entry.
	Text Line
	Not  bool
	// Depth is 1 for an entry of a repo set or a repository's folder.
	Depth int
}

// BindingItem is a file, a skill or a server that a binding adds.
type BindingItem struct {
	Name Line
	// Source is the source it comes from; empty for a file on disk or a
	// server of the config.
	Source Line
	// Note is said after it, such as "not approved".
	Note Line
}

// BindingRemoval is the binding that a remove takes out of the config.
type BindingRemoval struct {
	YAML Text
	// Token is the backend's own, for RemoveBinding to compare.
	Token any
}

// BindingEdit is a binding as the user edits it.
type BindingEdit struct {
	// Body is its YAML without the name, as written: it goes to a file, not
	// to the screen.
	Body string
	// Token is the backend's own, for EditBinding to compare.
	Token any
}

// The keys of Bindings.
var (
	keyEditBind   = key.NewBinding(key.WithKeys("e"), key.WithHelp("e", "edit"))
	keyCardScroll = key.NewBinding(key.WithKeys("ctrl+d", "ctrl+u"), key.WithHelp("^d/^u", "scroll the card"))
	keyRemoveBind = key.NewBinding(key.WithKeys("x"), key.WithHelp("x", "remove"))
	keyRenameBind = key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "rename"))
)

// bindingsScreen is Bindings: the config's bindings and the card of the
// selected one.
type bindingsScreen struct {
	a    *app
	data BindingsData
	sel  int
	// scroll is the card's.
	scroll
	// note is what the last action did, or why it failed.
	note   string
	failed bool
	// want is the binding to select in the next snapshot, after a rename.
	want string
}

func newBindings(a *app) Screen { return &bindingsScreen{a: a} }

func (s *bindingsScreen) Load(snap *Snapshot) {
	name := s.want
	if b := s.row(); b != nil && name == "" {
		name = b.Name
	}
	s.want = ""
	s.data, s.sel = snap.Bindings, 0
	for i, b := range s.data.Bindings {
		if b.Name == name && name != "" {
			s.sel = i
			break
		}
	}
}

// row is the selected binding, nil for none.
func (s *bindingsScreen) row() *Binding {
	if s.sel < 0 || s.sel >= len(s.data.Bindings) {
		return nil
	}
	return &s.data.Bindings[s.sel]
}

// bindingNoteMsg is what an action of Bindings did, for the screen's note,
// and the binding to select after it. The snapshot is read again after it.
type bindingNoteMsg struct{ note, sel string }

func (s *bindingsScreen) Update(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case bindingNoteMsg:
		s.note, s.failed = msg.note, false
		s.want = msg.sel
		return reload, true
	case bindingEditedMsg:
		return s.edited(msg)
	case tea.KeyPressMsg:
		return s.key(msg)
	}
	return nil, false
}

func (s *bindingsScreen) key(k tea.KeyPressMsg) (tea.Cmd, bool) {
	switch {
	case key.Matches(k, keyUp):
		s.selectRow(s.sel - 1)
		return nil, true
	case key.Matches(k, keyDown):
		s.selectRow(s.sel + 1)
		return nil, true
	case s.move(k):
		return nil, true
	}
	b := s.row()
	if b == nil || !b.editable() {
		return nil, false
	}
	switch {
	case key.Matches(k, keyEditBind) && b.Edit != nil:
		s.note = ""
		return editBinding(nil, b.Name, *b.Edit, b.Edit.Body), true
	case key.Matches(k, keyRemoveBind):
		s.note = ""
		return openDialog(&bindingRemoveDialog{a: s.a, name: b.Name, removal: b.Removal}), true
	case key.Matches(k, keyRenameBind):
		s.note = ""
		return openDialog(&bindingRenameDialog{a: s.a, name: b.Name, field: []rune(b.Name)}), true
	}
	return nil, false
}

// editable reports whether the binding can be removed or renamed here: it
// has a name, and its text was found in the config.
func (b *Binding) editable() bool { return b.Name != "" && len(b.YAML.Lines()) > 0 }

// selectRow selects row i, within the table, and shows its card from the
// top.
func (s *bindingsScreen) selectRow(i int) {
	i = min(max(i, 0), max(len(s.data.Bindings)-1, 0))
	if i != s.sel {
		s.sel, s.off = i, 0
	}
}

func (s *bindingsScreen) Keys() []key.Binding {
	ks := []key.Binding{keyMove, keyCardScroll}
	if b := s.row(); b != nil && b.editable() {
		if b.Edit != nil {
			ks = append(ks, keyEditBind)
		}
		ks = append(ks, keyRenameBind, keyRemoveBind)
	}
	return ks
}

func (s *bindingsScreen) Status(p theme.Palette) (string, string) {
	n := len(s.data.Bindings)
	sub := "1 binding"
	if n != 1 {
		sub = fmt.Sprintf("%d bindings", n)
	}
	return theme.Paint(sub, p.Sub, p.Bg, false), theme.Paint("in config order: the order of their text in a session", p.Dim, p.Bg, false)
}

func (s *bindingsScreen) View(p theme.Palette, w, h int) []string {
	bg := p.Bg
	if len(s.data.Bindings) == 0 {
		out := []string{theme.Row(w, bg, theme.Space(2, bg), theme.Paint("No bindings in the config.", p.Sub, bg, false))}
		return theme.Block(append(out, noteLines(p, w, s.note, s.failed)...), w, h, bg)
	}
	note := noteLines(p, w, s.note, s.failed)
	// The table keeps at most a third of the screen and at least three
	// rows; the card scrolls in the rest.
	rows := min(len(s.data.Bindings), max(h/3-2, 3))
	table := s.table(p, w, rows)
	cardH := max(h-len(table)-1-len(note), 3)
	out := append(table, theme.Space(w, bg))
	out = append(out, s.card(p, w, cardH)...)
	return theme.Block(append(out, note...), w, h, bg)
}

// table is the bindings' table with n rows, scrolled to the selection.
func (s *bindingsScreen) table(p theme.Palette, w, n int) []string {
	name := theme.Width("NAME")
	for _, b := range s.data.Bindings {
		name = max(name, theme.Width(bindingName(&b)))
	}
	name = min(name+2, max(w/3, 15))
	const num = 9
	sources := max(w-2-3-name-3*num, 1)
	top := min(max(s.sel-n+1, 0), max(len(s.data.Bindings)-n, 0))
	var rows [][]theme.Cell
	for _, b := range s.data.Bindings[top:min(top+n, len(s.data.Bindings))] {
		count := func(items []BindingItem) theme.Cell {
			if b.Broken {
				return theme.Cell{S: "—", C: p.Dim}
			}
			c := theme.Cell{S: fmt.Sprint(len(items)), C: p.Sub}
			if len(items) == 0 {
				c.C = p.Dim
			}
			return c
		}
		rows = append(rows, []theme.Cell{bindingIcon(p, &b), {S: bindingName(&b), C: p.Text, Bold: true},
			count(b.Files), count(b.Skills), count(b.Servers), {S: bindingsCell(b.Sources, sources-1), C: p.Sub}})
	}
	return p.Table(w, []string{"", "NAME", "FILES", "SKILLS", "SERVERS", "SOURCES"}, []int{3, name, num, num, num, 0}, rows, s.sel-top)
}

// bindingName is the binding's name, or what stands for a missing one.
func bindingName(b *Binding) string {
	if b.Name == "" {
		return "(no name)"
	}
	return b.Name
}

// bindingIcon is a row's state: left out by an error, with errors, or
// fine.
func bindingIcon(p theme.Palette, b *Binding) theme.Cell {
	switch {
	case b.Broken:
		return theme.Cell{S: "✕", C: p.Err, Bold: true}
	case len(b.Errors)+len(b.Warnings) > 0:
		return theme.Cell{S: "!", C: p.Warn, Bold: true}
	}
	return theme.Cell{S: "✓", C: p.Dim, Bold: true}
}

// card is the selected binding in full, h lines high with its frame:
// errors, the YAML, where it applies and what it adds. It scrolls.
func (s *bindingsScreen) card(p theme.Palette, w, h int) []string {
	b := s.row()
	if b == nil {
		return nil
	}
	lines := bindingCard(p, b, w-4)
	// The card's frame takes two lines; its title stays.
	title, body := lines[0], lines[1:]
	start, end := s.fit(len(body), max(h-3, 1))
	body = body[start:end]
	c := p.Raised
	if where := s.where("lines"); where != "" {
		title = theme.Split(title, theme.Paint(where+" · ^d ^u", p.Dim, c, false), w-4, c)
	}
	return p.Card(w, append([]string{title}, body...)...)
}

// bindingCard is the card's lines, w cells wide, its title first.
func bindingCard(p theme.Palette, b *Binding, w int) []string {
	c := p.Raised
	out := []string{theme.Paint(bindingName(b), p.Text, c, true)}
	head := func(s string) { out = append(out, "", theme.Paint(s, p.Dim, c, true)) }
	for _, e := range b.Errors {
		for i, l := range theme.Wrap(e.String(), w-2) {
			icon := "  "
			if i == 0 {
				icon = "✕ "
			}
			out = append(out, theme.Paint(icon, p.Err, c, true)+theme.Paint(l, p.Err, c, false))
		}
	}
	for _, e := range b.Warnings {
		for i, l := range theme.Wrap(e.String(), w-2) {
			icon := "  "
			if i == 0 {
				icon = "! "
			}
			out = append(out, theme.Paint(icon, p.Warn, c, true)+theme.Paint(l, p.Warn, c, false))
		}
	}
	if b.Broken {
		out = append(out, theme.Paint("  Sessions don't get it until the errors are fixed.", p.Sub, c, false))
	}

	head("Raw YAML:")
	if !b.NoYAML.Empty() {
		for _, l := range theme.Wrap("its text can't be shown: "+b.NoYAML.String(), w) {
			out = append(out, theme.Paint(l, p.Dim, c, false))
		}
	}
	for _, l := range b.YAML.Lines() {
		// Every space stays: it is YAML.
		for _, part := range wrapCells(l, w) {
			out = append(out, theme.Paint(part, p.Sub, c, false))
		}
	}

	head("Targets:")
	if len(b.Where) == 0 {
		out = append(out, theme.Paint("in every session", p.Sub, c, false))
	}
	const lw = 11
	for i, r := range b.Where {
		label := ""
		if i == 0 || b.Where[i-1].Key != r.Key {
			label = r.Key
		}
		lead := theme.Fit(theme.Paint(label, p.Dim, c, false), lw, c) + theme.Space(2*r.Depth, c)
		text, fg := r.Text.String(), p.Sub
		if r.Depth == 0 && !r.Not {
			fg = p.Text
		}
		if r.Not {
			text = "except " + text
		}
		for j, l := range wrapCells(text, max(w-lw-2*r.Depth, 4)) {
			if j > 0 {
				lead = theme.Space(lw+2*r.Depth, c)
			}
			out = append(out, lead+theme.Paint(l, fg, c, false))
		}
	}

	head("Context:")
	if b.Broken {
		out = append(out, theme.Paint("nothing while it has errors", p.Dim, c, false))
	} else if len(b.Files)+len(b.Skills)+len(b.Servers) == 0 {
		out = append(out, theme.Paint("nothing", p.Dim, c, false))
	}
	items := func(kind string, fg color.Color, list []BindingItem) {
		nw := 0
		for _, it := range list {
			nw = max(nw, theme.Width(it.Name.String()))
		}
		nw = min(nw+2, max((w-lw)*2/3, 10))
		for i, it := range list {
			label := ""
			if i == 0 {
				label = kind
			}
			from := it.Source.String()
			if !it.Note.Empty() {
				from = strings.TrimPrefix(from+" · "+it.Note.String(), " · ")
			}
			name := theme.Fit(theme.Paint(ansi.Truncate(it.Name.String(), nw-1, "…"), fg, c, false), nw, c)
			out = append(out, theme.Fit(theme.Paint(label, p.Dim, c, false), lw, c)+name+
				theme.Paint(ansi.Truncate(from, max(w-lw-nw, 1), "…"), p.Dim, c, false))
		}
	}
	if !b.Broken {
		items("files", p.Instruction(), b.Files)
		items("skills", p.Skill, b.Skills)
		items("servers", p.Server, b.Servers)
	}
	return out
}

// noteLines are an action's note, below a screen's body.
func noteLines(p theme.Palette, w int, note string, failed bool) []string {
	if note == "" {
		return nil
	}
	bg := p.Bg
	icon, fg := "✓ ", p.Ok
	if failed {
		icon, fg = "✕ ", p.Err
	}
	out := []string{theme.Space(w, bg)}
	for i, l := range theme.Wrap(NewLine(note).String(), w-6) {
		if i > 0 {
			icon = "  "
		}
		out = append(out, theme.Row(w, bg, theme.Space(2, bg), theme.Paint(icon, fg, bg, true), theme.Paint(l, fg, bg, false)))
	}
	return out
}

func bindingsAttention(*Snapshot) []Item { return nil }

// bindingRemoveDoneMsg is the end of a remove from d.
type bindingRemoveDoneMsg struct {
	d     *bindingRemoveDialog
	fresh *BindingRemoval
	err   error
}

// bindingRemoveDialog shows the binding that a remove takes out of the
// config, and removes exactly that on x or enter, once all of it was
// shown: when it doesn't fit, x shows the rest first.
type bindingRemoveDialog struct {
	a       *app
	name    string
	removal BindingRemoval
	busy    bool
	// changed is set when the binding changed since the dialog showed it;
	// err is a failed remove.
	changed bool
	err     error
	fullScroll
}

func (d *bindingRemoveDialog) Title() string   { return "Remove binding " + d.name }
func (d *bindingRemoveDialog) Width(w int) int { return min(w-20, 76) }
func (d *bindingRemoveDialog) Keys() []key.Binding {
	return []key.Binding{keyScrollLines, keyRemoveConfirm}
}

// Busy is set while the remove is written.
func (d *bindingRemoveDialog) Busy() bool { return d.busy }

func (d *bindingRemoveDialog) Update(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case bindingRemoveDoneMsg:
		if msg.d != d {
			return nil, false
		}
		d.busy = false
		switch {
		case msg.err != nil:
			d.err = msg.err
		case msg.fresh != nil:
			d.removal, d.changed, d.err, d.fullScroll = *msg.fresh, true, nil, fullScroll{}
		default:
			note := "removed binding " + d.name
			return tea.Batch(closeDialog(d), func() tea.Msg { return bindingNoteMsg{note: note} }), true
		}
		return nil, true
	case tea.KeyPressMsg:
		switch {
		case d.busy:
			// The write runs to its end: esc doesn't leave it unseen.
			return nil, true
		case d.move(msg):
			return nil, true
		case !key.Matches(msg, keyRemoveConfirm):
			return nil, false
		case !d.seen:
			d.rest()
			return nil, true
		}
		d.busy = true
		b, ctx, name, r := d.a.backend, d.a.ctx, d.name, d.removal
		return d.a.write("removing binding "+name, func() tea.Msg {
			fresh, err := b.RemoveBinding(ctx, name, &r)
			return bindingRemoveDoneMsg{d, fresh, err}
		}), true
	}
	return nil, false
}

func (d *bindingRemoveDialog) View(p theme.Palette, w, h int) []string {
	c := p.Panel
	var out []string
	para := func(s string, fg color.Color) {
		for _, l := range theme.Wrap(s, w) {
			out = append(out, theme.Row(w, c, theme.Paint(l, fg, c, false)))
		}
	}
	if d.changed {
		para("The binding changed since this dialog opened: nothing was removed. Check it again.", p.Warn)
		out = append(out, theme.Space(w, c))
	}
	para("Removing "+d.name+" takes this out of the config:", p.Sub)
	out = append(out, theme.Space(w, c))
	for _, l := range d.removal.YAML.Lines() {
		for _, part := range wrapCells(l, w-2) {
			out = append(out, theme.Row(w, c, theme.Space(2, c), theme.Paint(part, p.Text, c, false)))
		}
	}
	out = append(out, theme.Space(w, c))
	para("Sessions no longer get what it adds. Its sources and files stay; other parts of the config stay as they are.", p.Dim)
	if d.err != nil {
		out = append(out, theme.Space(w, c))
		para("✕ "+NewLine(d.err.Error()).String(), p.Err)
	}
	start, end := d.fit(w, len(out), max(h-2, 1))
	where := theme.Paint(d.where("rows"), p.Dim, c, false)
	out = append(out[start:end:end], theme.Space(w, c))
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

// bindingRenameDialog asks for a binding's new name, and renames it on
// enter.
type bindingRenameDialog struct {
	a    *app
	name string
	// field is what the user typed.
	field []rune
	busy  bool
	err   Text
}

// bindingRenamedMsg is the end of a rename from d.
type bindingRenamedMsg struct {
	d   *bindingRenameDialog
	to  string
	err error
}

var keyRenameSave = key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "rename"))

func (d *bindingRenameDialog) Title() string       { return "Rename binding " + d.name }
func (d *bindingRenameDialog) Width(w int) int     { return min(w-8, 72) }
func (d *bindingRenameDialog) Keys() []key.Binding { return []key.Binding{keyRenameSave} }

// Busy is set while the rename is written.
func (d *bindingRenameDialog) Busy() bool { return d.busy }

func (d *bindingRenameDialog) Update(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case bindingRenamedMsg:
		if msg.d != d {
			return nil, false
		}
		if msg.err != nil {
			d.busy, d.err = false, NewText(msg.err.Error())
			return nil, true
		}
		note := "renamed binding " + d.name + " to " + msg.to
		to := msg.to
		return tea.Batch(closeDialog(d), func() tea.Msg { return bindingNoteMsg{note, to} }), true
	case tea.PasteMsg:
		if !d.busy {
			d.typed(strings.Join(strings.Fields(msg.Content), ""))
		}
		return nil, true
	case tea.KeyPressMsg:
		switch {
		case d.busy:
			// The write runs to its end: esc doesn't leave it unseen.
			return nil, true
		case key.Matches(msg, keyRenameSave):
			to := string(d.field)
			if to == d.name {
				return closeDialog(d), true
			}
			d.busy, d.err = true, Text{}
			b, ctx, name := d.a.backend, d.a.ctx, d.name
			return d.a.write("renaming binding "+name, func() tea.Msg {
				return bindingRenamedMsg{d, to, b.RenameBinding(ctx, name, to)}
			}), true
		case msg.String() == "backspace":
			if n := len(d.field); n > 0 {
				d.field = d.field[:n-1]
			}
			return nil, true
		case msg.String() == "ctrl+u":
			d.field = nil
			return nil, true
		case msg.Text != "":
			d.typed(msg.Text)
			return nil, true
		}
	}
	return nil, false
}

// typed adds text to the field, without control characters.
func (d *bindingRenameDialog) typed(text string) {
	for _, r := range text {
		if unicode.IsPrint(r) {
			d.field = append(d.field, r)
		}
	}
}

func (d *bindingRenameDialog) View(p theme.Palette, w, h int) []string {
	bg := p.Panel
	var out []string
	para := func(text string, fg color.Color) {
		for _, l := range theme.Wrap(text, w) {
			out = append(out, theme.Row(w, bg, theme.Paint(l, fg, bg, false)))
		}
	}
	para("The new name of "+d.name+". Only the name changes in the config.", p.Sub)
	para("Names are 1 to 64 letters, digits, ., _ and -, starting with a letter or a digit.", p.Dim)
	out = append(out, theme.Space(w, bg))
	field := NewLine(string(d.field)).String()
	if fw := w - 4; theme.Width(field) > fw {
		field = "…" + ansi.TruncateLeft(field, theme.Width(field)-fw+1, "")
	}
	cursor := theme.Paint(" ", nil, p.Accent, false)
	if p.Plain {
		cursor = theme.Reverse(" ")
	}
	in := p.Sunken
	out = append(out, theme.Space(2, bg)+theme.Fit(theme.Paint(field, p.Text, in, true)+cursor, w-4, in)+theme.Space(2, bg))
	out = append(out, theme.Space(w, bg))
	for _, l := range d.err.Lines() {
		para("✕ "+l, p.Err)
	}
	if len(d.err.Lines()) > 0 {
		out = append(out, theme.Space(w, bg))
	}
	label := "Rename"
	if d.busy {
		label = "Renaming…"
	}
	out = append(out, buttons(p, w, p.Button("enter", label, true, bg), p.Button("esc", "Cancel", false, bg)))
	if len(out) > h {
		out = append(out[:h-1], out[len(out)-1])
	}
	return out
}
