package config

import (
	"bytes"
	"errors"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/ctxtra/ctxtra/internal/yamlx"
)

// BindingBody is the binding name as the file has it, without its name and
// the comments above it: the YAML that binding add --file takes. A binding
// whose name isn't on a line of its own is written anew, without its
// comments.
func (e *Editor) BindingBody(name string) (string, error) {
	n, sp, lines, err := e.entrySpan(Bindings, name)
	if err != nil {
		return "", err
	}
	rest := withoutName(n)
	if at := nameLine(n, sp, lines, name); at >= 0 {
		own := append([]string(nil), lines[sp.start:sp.end]...)
		own[0] = strings.Replace(own[0], "-", " ", 1)
		i := at - sp.start
		own = append(own[:i], own[i+1:]...)
		body := strings.ReplaceAll(dedent(own, n.Content[0].Column-1), "\r\n", "\n")
		// A binding with mistakes stays as written, for the user to fix.
		if d, perr := yamlx.ParseEntry([]byte(body)); perr != nil || yamlx.Identical(d.Root, rest) {
			return body, nil
		}
	}
	if len(rest.Content) == 0 {
		return "", nil
	}
	out, err := yamlx.Encode(rest)
	return string(out), err
}

// ReplaceBindingBody changes the binding name to body, YAML as BindingBody
// gives it, in its place. The text is written as it is, comments included,
// under the binding's name line. Text that doesn't fit there, such as a
// flow map, is an error.
func (e *Editor) ReplaceBindingBody(name, body string) error {
	body = strings.ReplaceAll(body, "\r\n", "\n")
	// NewEditor refuses a config with one.
	if strings.Contains(body, "\r") {
		return errors.New("the binding has line breaks written as a lone carriage return (\\r); save it with \\n or \\r\\n line breaks")
	}
	d, perr := yamlx.ParseEntry([]byte(body))
	if perr != nil {
		return perr
	}
	n, err := e.newEntry(Bindings, name, d.Root)
	if err != nil {
		return err
	}
	if d.Root.Style&yaml.FlowStyle != 0 {
		return errors.New("the binding is written as one flow map ({...}); write its keys in block style, one per line")
	}
	c, i, err := e.find(Bindings, name)
	switch {
	case err != nil:
		return err
	case i < 0:
		return &NotFoundError{Bindings, name}
	}
	old := c.Content[i]
	err = e.change(Bindings, func(c *yaml.Node) { c.Content[i] = n }, func(sp []span, _ int) (int, int, string, error) {
		lines := e.lines()
		text, err := underName(old, sp[i], lines, d.Root, name, body)
		return sp[i].start, sp[i].end, text, err
	})
	if err != nil {
		return err
	}
	e.changed = append(e.changed, yamlx.Part{Kind: Bindings.Kind(), Name: name})
	return nil
}

// underName is body, whose root is root, as the lines of the binding old at
// sp: its name first, then body's lines at the indentation of old's keys.
func underName(old *yaml.Node, sp span, lines []string, root *yaml.Node, name, body string) (string, error) {
	indent, head := sp.indent+2, ""
	if at := nameLine(old, sp, lines, name); at >= 0 {
		indent = old.Content[0].Column - 1
		head = strings.TrimRight(strings.TrimLeft(lines[at], " -"), "\r\n")
	} else {
		text, err := yamlx.Encode(yamlx.Text(name))
		if err != nil {
			return "", err
		}
		head = "name: " + string(bytes.TrimSpace(text))
	}
	own := 0
	if len(root.Content) > 0 {
		own = root.Content[0].Column - 1
	}
	var b strings.Builder
	b.WriteString(strings.Repeat(" ", sp.indent) + "-" + strings.Repeat(" ", indent-sp.indent-1) + head + "\n")
	body = strings.TrimRight(body, "\n") + "\n"
	for l := range strings.Lines(dedent(strings.SplitAfter(body, "\n"), own)) {
		if l != "\n" {
			b.WriteString(strings.Repeat(" ", indent))
		}
		b.WriteString(l)
	}
	if strings.HasSuffix(lines[sp.start], "\r\n") {
		return strings.ReplaceAll(b.String(), "\n", "\r\n"), nil
	}
	return b.String(), nil
}

// nameLine is the index in lines of the line that has only the name of
// binding n at sp, besides the binding's -, or -1 when there is none.
func nameLine(n *yaml.Node, sp span, lines []string, name string) int {
	if n.Kind != yaml.MappingNode || n.Style&yaml.FlowStyle != 0 {
		return -1
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value != "name" {
			continue
		}
		// YAML breaks lines at more characters than \n, which lines are
		// split at, and a name can go on over several lines: the line must
		// read as the whole name.
		at := n.Content[i].Line - 1
		if at < sp.start || at >= sp.end {
			return -1
		}
		d, err := yamlx.ParseEntry([]byte(strings.TrimLeft(lines[at], " -")))
		if err != nil || d.Root.Kind != yaml.MappingNode || len(d.Root.Content) != 2 ||
			d.Root.Content[0].Value != "name" || d.Root.Content[1].Value != name {
			return -1
		}
		return at
	}
	return -1
}

// withoutName is binding n as a block map without its name.
func withoutName(n *yaml.Node) *yaml.Node {
	n = clone(n)
	n.Style &^= yaml.FlowStyle
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == "name" {
			n.Content = append(n.Content[:i], n.Content[i+2:]...)
			break
		}
	}
	return n
}
