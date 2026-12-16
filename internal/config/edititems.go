package config

import (
	"errors"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// RemoveItems removes the items of the list at path in the entry name of
// section s whose text is one of texts. path is the keys of nested maps,
// such as location and repo-sets. A list left empty goes with its key, and
// so does a map on the path that is left empty; the entry itself stays.
//
// It edits the text, as AppendTo does: a block list loses the item's
// lines, and a list or map in flow style on one line is written again in
// its place. In another layout the entry is written again as a whole.
func (e *Editor) RemoveItems(s Section, name string, path []string, texts []string) error {
	for {
		c, i, err := e.find(s, name)
		switch {
		case err != nil:
			return err
		case i < 0:
			return &NotFoundError{s, name}
		}
		// nodes are the entry and the values at path; keys[d] is the index
		// of the key path[d] in nodes[d].
		nodes, keys := []*yaml.Node{entryNode(c, s, i)}, []int(nil)
		for _, k := range path {
			j := pairIndex(nodes[len(nodes)-1], k)
			if j < 0 {
				return nil
			}
			keys = append(keys, j)
			nodes = append(nodes, nodes[len(nodes)-1].Content[j+1])
		}
		list := nodes[len(nodes)-1]
		if len(path) == 0 || list.Kind != yaml.SequenceNode {
			return nil
		}
		at := slices.IndexFunc(list.Content, func(n *yaml.Node) bool {
			return n.Kind == yaml.ScalarNode && slices.Contains(texts, n.Value)
		})
		if at < 0 {
			return nil
		}
		// depth is the map that loses a pair, -1 when the list keeps other
		// items and loses only this one.
		depth := -1
		if len(list.Content) == 1 {
			depth = len(keys) - 1
			for depth > 0 && len(nodes[depth].Content) == 2 {
				depth--
			}
		}
		drop := func(entry *yaml.Node) {
			n := entry
			for d := range keys {
				if d == depth {
					n.Content = slices.Delete(n.Content, keys[d], keys[d]+2)
					return
				}
				n = n.Content[keys[d]+1]
			}
			n.Content = slices.Delete(n.Content, at, at+1)
		}
		err = e.change(s, func(c *yaml.Node) { drop(entryNode(c, s, i)) }, func(sp []span, _ int) (int, int, string, error) {
			return e.cutText(s.list(), sp[i], nodes, keys, depth, at)
		})
		if err != nil {
			// A layout the text edit can't change: the entry is written
			// again.
			entry := clone(nodes[0])
			drop(entry)
			if s.list() {
				if j := pairIndex(entry, "name"); j >= 0 {
					entry.Content = slices.Delete(entry.Content, j, j+2)
				}
			}
			if rerr := e.Replace(s, name, entry); rerr != nil {
				return err
			}
		}
	}
}

// cutText is the text edit of RemoveItems: the lines to replace and their
// new text. sp is the entry's span, inList whether the entry is a binding.
func (e *Editor) cutText(inList bool, sp span, nodes []*yaml.Node, keys []int, depth, at int) (int, int, string, error) {
	lines := e.lines()
	// The node that changes: the list, or the map that loses a pair.
	changed := len(nodes) - 1
	if depth >= 0 {
		changed = depth
	}
	if f := slices.IndexFunc(nodes[:changed+1], func(n *yaml.Node) bool { return n.Style&yaml.FlowStyle != 0 }); f >= 0 {
		return e.flowText(lines, nodes, keys, f, depth, at)
	}
	// end is the line after the region of the value of keys[d]: up to the
	// next key of its map, or of a map above it, or the entry's end.
	end := func(d int) int {
		for ; d >= 0; d-- {
			if keys[d]+2 < len(nodes[d].Content) {
				return nodes[d].Content[keys[d]+2].Line - 1
			}
		}
		return sp.end
	}
	if depth < 0 {
		d := len(keys) - 1
		items, ok := e.entrySpans(lines, nodes[d+1], true, nodes[d].Content[keys[d]].Line-1, end(d))
		if !ok {
			return 0, 0, "", errors.New("the list's items can't be told apart")
		}
		from, to := cut(lines, items, at)
		return from, to, "", nil
	}
	m, j, lo := nodes[depth], keys[depth]/2, sp.start
	if depth > 0 {
		lo = nodes[depth-1].Content[keys[depth-1]].Line - 1
	} else if inList {
		// A binding's first key is on the line of its -, which isn't a line
		// of its own.
		if j == 0 {
			return 0, 0, "", errors.New("the key is on the line of the -")
		}
		m, j, lo = &yaml.Node{Kind: yaml.MappingNode, Content: m.Content[2:]}, j-1, m.Content[0].Line
	}
	pairs, ok := e.entrySpans(lines, m, false, lo, end(depth-1))
	if !ok {
		return 0, 0, "", errors.New("the keys can't be told apart")
	}
	from, to := cut(lines, pairs, j)
	return from, to, "", nil
}

// flowText removes the item or pair from the text of nodes[f], a flow list
// or map on one line, and with it the comma that sets it apart: the other
// characters of the line stay as they are.
func (e *Editor) flowText(lines []string, nodes []*yaml.Node, keys []int, f, depth, at int) (int, int, string, error) {
	n := nodes[f]
	if n.Line < 1 || n.Line > len(lines) || !oneLine(n, n.Line) {
		return 0, 0, "", errors.New("it is a flow list or map over several lines")
	}
	line := lines[n.Line-1]
	content := strings.TrimRight(line, "\r\n")
	body := strings.TrimRight(strings.TrimSuffix(content, lineComment(content)), " \t")
	r := []rune(body)
	bad := errors.New("its line can't be read")
	// back is i moved back over spaces.
	back := func(i int) int {
		for i > 0 && r[i-1] == ' ' {
			i--
		}
		return i
	}
	// after is the end of what comes before the sibling that starts at
	// i: before its comma and the spaces around it.
	after := func(i int) (int, error) {
		i = back(i)
		if i == 0 || r[i-1] != ',' {
			return 0, bad
		}
		return back(i - 1), nil
	}
	// closing is the index of the bracket that ends nodes[d].
	var closing func(d int) (int, error)
	closing = func(d int) (int, error) {
		i := len(r) - 1
		if d > f {
			p, j := nodes[d-1], keys[d-1]
			var err error
			if j+2 < len(p.Content) {
				i, err = after(p.Content[j+2].Column - 1)
			} else if i, err = closing(d - 1); err == nil {
				i = back(i)
			}
			if err != nil {
				return 0, err
			}
			i--
		}
		if i < 0 || i >= len(r) || r[i] != ']' && r[i] != '}' {
			return 0, bad
		}
		return i, nil
	}
	c, idx, size := len(nodes)-1, at, 1
	if depth >= 0 {
		c, idx, size = depth, keys[depth], 2
	}
	parent := nodes[c]
	// end is where the item or pair at index i of parent ends.
	end := func(i int) (int, error) {
		if i+size < len(parent.Content) {
			return after(parent.Content[i+size].Column - 1)
		}
		cl, err := closing(c)
		return back(cl), err
	}
	var from, to int
	var err error
	switch {
	case idx+size < len(parent.Content):
		from, to = parent.Content[idx].Column-1, parent.Content[idx+size].Column-1
	case idx > 0:
		if from, err = end(idx - size); err == nil {
			to, err = end(idx)
		}
	default:
		err = errors.New("it would leave the flow list or map empty")
	}
	if err != nil {
		return 0, 0, "", err
	}
	if from < 0 || to > len(r) || from > to {
		return 0, 0, "", bad
	}
	text := string(r[:from]) + string(r[to:]) + content[len(body):] + line[len(content):]
	return n.Line - 1, n.Line, text, nil
}

// oneLine reports whether n and all it holds are on line l.
func oneLine(n *yaml.Node, l int) bool {
	if n.Line != l {
		return false
	}
	for _, c := range n.Content {
		if !oneLine(c, l) {
			return false
		}
	}
	return true
}

// pairIndex is the index of key k in map m, -1 when m isn't a map or has
// no such key.
func pairIndex(m *yaml.Node, k string) int {
	if m.Kind != yaml.MappingNode {
		return -1
	}
	for j := 0; j+1 < len(m.Content); j += 2 {
		if m.Content[j].Value == k {
			return j
		}
	}
	return -1
}
