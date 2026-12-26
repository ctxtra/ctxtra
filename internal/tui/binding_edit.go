package tui

import (
	"fmt"
	"image/color"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/ctxtra/ctxtra/internal/tui/theme"
)

// maxBindingBytes is the largest edited binding the app reads.
const maxBindingBytes = 1 << 20

// editorCommand opens file in the user's editor: $VISUAL, then $EDITOR,
// then vi. The variable can have arguments, as in "code --wait", so a shell
// reads it, as git does.
func editorCommand(file string) *exec.Cmd {
	editor := "vi"
	for _, v := range []string{"VISUAL", "EDITOR"} {
		if s := strings.TrimSpace(os.Getenv(v)); s != "" {
			editor = s
			break
		}
	}
	return exec.Command("sh", "-c", editor+` "$@"`, editor, file)
}

// bindingEditedMsg is the end of the editor: body is what the user saved
// for binding name, which was was. from is the dialog that opened the
// editor, nil for the screen.
type bindingEditedMsg struct {
	from *bindingEditDialog
	name string
	was  BindingEdit
	body string
	err  error
}

// editBinding hands the terminal to the user's editor with body, alone in a
// temporary file.
func editBinding(from *bindingEditDialog, name string, was BindingEdit, body string) tea.Cmd {
	end := func(body string, err error) tea.Msg { return bindingEditedMsg{from, name, was, body, err} }
	dir, err := os.MkdirTemp("", "ctxtra-")
	if err != nil {
		return func() tea.Msg { return end("", err) }
	}
	file := filepath.Join(dir, "binding.yaml")
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		_ = os.RemoveAll(dir)
		return func() tea.Msg { return end("", err) }
	}
	return execProcess(editorCommand(file), func(err error) tea.Msg {
		defer func() { _ = os.RemoveAll(dir) }()
		if err != nil {
			return end("", fmt.Errorf("the editor failed: %w; nothing changed", err))
		}
		data, err := readEdited(file)
		if err != nil {
			return end("", fmt.Errorf("the edited binding can't be read: %w; nothing changed", err))
		}
		return end(string(data), nil)
	})
}

// readEdited is the text of file, at most maxBindingBytes.
func readEdited(file string) ([]byte, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxBindingBytes+1))
	if err == nil && len(data) > maxBindingBytes {
		err = fmt.Errorf("it has more than %d bytes", maxBindingBytes)
	}
	return data, err
}

// sameBody reports whether a and b are the same text, apart from the line
// breaks an editor may change.
func sameBody(a, b string) bool {
	clean := func(s string) string { return strings.TrimRight(strings.ReplaceAll(s, "\r\n", "\n"), "\n") }
	return clean(a) == clean(b)
}

// edited shows the change that the user made in the editor.
func (s *bindingsScreen) edited(msg bindingEditedMsg) (tea.Cmd, bool) {
	switch {
	case msg.from != nil:
		return nil, false
	case msg.err != nil:
		s.note, s.failed = msg.err.Error(), true
	case sameBody(msg.body, msg.was.Body):
		s.note, s.failed = "no change to binding "+msg.name, false
	default:
		d := &bindingEditDialog{a: s.a, name: msg.name}
		d.show(msg.was, msg.body)
		return openDialog(d), true
	}
	return nil, true
}

// bindingWrittenMsg is the end of a write from d.
type bindingWrittenMsg struct {
	d     *bindingEditDialog
	fresh *BindingEdit
	err   error
}

// bindingEditDialog shows the change that the user made to a binding, and
// writes it on enter, once all of it was shown. e opens the editor again
// with the user's text.
type bindingEditDialog struct {
	a    *app
	name string
	was  BindingEdit
	body string
	// lines are the change from was to body.
	lines []DefLine
	busy  bool
	// changed is set when the binding changed in the config since the
	// editor opened; err is a refused write or a failed editor.
	changed bool
	err     Text
	fullScroll
}

var (
	keyEditSave  = key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "write"))
	keyEditAgain = key.NewBinding(key.WithKeys("e"), key.WithHelp("e", "edit again"))
)

// show makes the change from was to body the one the dialog shows.
func (d *bindingEditDialog) show(was BindingEdit, body string) {
	d.was, d.body, d.err, d.fullScroll = was, body, Text{}, fullScroll{}
	d.lines = d.a.backend.BindingDiff(was.Body, body)
}

func (d *bindingEditDialog) Title() string   { return "Edit binding " + d.name }
func (d *bindingEditDialog) Width(w int) int { return min(w-8, 92) }
func (d *bindingEditDialog) Keys() []key.Binding {
	return []key.Binding{keyScrollLines, keyEditAgain, keyEditSave}
}

// Busy is set while the binding is written.
func (d *bindingEditDialog) Busy() bool { return d.busy }

// fail shows err above the change.
func (d *bindingEditDialog) fail(err error) {
	d.err = NewText(err.Error())
	d.to(0)
}

// done closes the dialog with a note on the screen.
func (d *bindingEditDialog) done(note string) tea.Cmd {
	return tea.Batch(closeDialog(d), func() tea.Msg { return bindingNoteMsg{note, d.name} })
}

func (d *bindingEditDialog) Update(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case bindingEditedMsg:
		switch {
		case msg.from != d:
			return nil, false
		case msg.err != nil:
			d.fail(msg.err)
		case sameBody(msg.body, msg.was.Body):
			return d.done("no change to binding " + d.name), true
		default:
			d.show(msg.was, msg.body)
		}
		return nil, true
	case bindingWrittenMsg:
		if msg.d != d {
			return nil, false
		}
		d.busy = false
		switch {
		case msg.err != nil:
			d.fail(msg.err)
		case msg.fresh != nil:
			d.show(*msg.fresh, d.body)
			d.changed = true
		default:
			return d.done("changed binding " + d.name + "; new sessions get it"), true
		}
		return nil, true
	case tea.KeyPressMsg:
		switch {
		case d.busy:
			// The write runs to its end: esc doesn't leave it unseen.
			return nil, true
		case d.move(msg):
			return nil, true
		case key.Matches(msg, keyEditAgain):
			return editBinding(d, d.name, d.was, d.body), true
		case !key.Matches(msg, keyEditSave):
			return nil, false
		case !d.seen:
			d.rest()
			return nil, true
		}
		d.busy, d.err = true, Text{}
		b, ctx, name, body, was := d.a.backend, d.a.ctx, d.name, d.body, d.was
		return d.a.write("changing binding "+name, func() tea.Msg {
			fresh, err := b.EditBinding(ctx, name, body, &was)
			return bindingWrittenMsg{d, fresh, err}
		}), true
	}
	return nil, false
}

func (d *bindingEditDialog) View(p theme.Palette, w, h int) []string {
	c := p.Panel
	var out []string
	para := func(s string, fg color.Color) {
		for _, l := range theme.Wrap(s, w) {
			out = append(out, theme.Row(w, c, theme.Paint(l, fg, c, false)))
		}
	}
	if d.changed {
		para("The binding changed in the config while you edited it: nothing was written. Below is the change from the binding as it is now. Check it again.", p.Warn)
		out = append(out, theme.Space(w, c))
	}
	if ls := d.err.Lines(); len(ls) > 0 {
		for i, l := range ls {
			if i == 0 {
				l = "✕ " + l
			}
			para(l, p.Err)
		}
		out = append(out, theme.Space(w, c))
	}
	para("Your change to "+d.name+":", p.Sub)
	out = append(out, theme.Space(w, c))
	out = append(out, defLines(p, w, d.lines)...)
	start, end := d.fit(w, len(out), max(h-2, 1))
	where := theme.Paint(d.where("rows"), p.Dim, c, false)
	out = append(out[start:end:end], theme.Space(w, c))
	label := "Write"
	switch {
	case d.busy:
		label = "Writing…"
	case !d.seen:
		label = "Show the rest"
	}
	bs := p.Button("enter", label, true, c)
	if !d.busy {
		bs = p.Button("esc", "Cancel", false, c) + theme.Space(2, c) + p.Button("e", "Edit again", false, c) + theme.Space(2, c) + bs
	}
	return append(out, theme.Split(where, bs, w, c))
}
