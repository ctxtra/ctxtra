package config

import (
	"errors"
	"fmt"
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/ctxtra/ctxtra"
	"github.com/ctxtra/ctxtra/internal/yamlx"
)

func decodeSystemSkills(d *yamlx.Doc, p yamlx.Pair) ([]string, []*yamlx.Error) {
	items, err := TopList(d, p)
	if err != nil {
		return nil, errList(err)
	}
	part := keyPart(p.Key)
	r := yamlx.NewReader(d, part, yamlx.BadValue)
	known := ctxtra.SkillNames()
	var names []string
	for _, n := range items {
		if err := d.CheckNode(part, n); err != nil {
			r.Errs = append(r.Errs, err)
			continue
		}
		if name, ok := r.Text(n, p.Key+" entry"); ok {
			switch {
			case !slices.Contains(known, name):
				r.Fail(n, "unknown bundled skill %q", name)
			case !slices.Contains(names, name):
				names = append(names, name)
			}
		}
	}
	for _, err := range r.Errs {
		err.Mistake = yamlx.BrokenEntry
	}
	return names, r.Errs
}

// AddSystemSkill enables a bundled skill and preserves the existing list's text.
func (e *Editor) AddSystemSkill(name string) (bool, error) {
	const section = Section(SystemSkillsKey)
	if ctxtra.Skill(name) == nil {
		return false, fmt.Errorf("unknown bundled skill %q", name)
	}
	at, list, err := e.section(e.doc.Root, section)
	if err != nil {
		return false, err
	}
	if list != nil && slices.ContainsFunc(list.Content, func(n *yaml.Node) bool {
		return n.Kind == yaml.ScalarNode && n.ShortTag() == "!!str" && n.Value == name
	}) {
		return false, nil
	}
	v := yamlx.Text(name)
	lines := e.lines()
	if list != nil && list.Style&yaml.FlowStyle != 0 && e.doc.Root.Style&yaml.FlowStyle == 0 {
		from, to, text, err := appendFlow(lines, list, v)
		if err != nil {
			return false, fmt.Errorf("can't change %s in the config: %w; nothing changed", section, err)
		}
		want := clone(e.doc.Root)
		dst := want.Content[2*at+1]
		dst.Content = append(dst.Content, v)
		if err := e.keep(section, splice(lines, from, to, text), want); err != nil {
			return false, err
		}
	} else if err := e.change(section, func(c *yaml.Node) {
		c.Content = append(c.Content, v)
	}, func(sp []span, indent int) (int, int, string, error) {
		end := sp[len(sp)-1].end
		text, err := renderNode(&yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{v}}, indent, "")
		return end, end, text, err
	}); err != nil {
		return false, err
	}
	e.changed = append(e.changed, keyPart(SystemSkillsKey))
	return true, nil
}

// RemoveSystemSkill disables a bundled skill: it removes name from
// system-skills, and the key with its last name, as config unset removes a
// setting. Comments and the other lines stay as written. removed is false
// when the list doesn't have name; then nothing changes.
func (e *Editor) RemoveSystemSkill(name string) (removed bool, err error) {
	data, doc := e.data, e.doc
	defer func() {
		if err != nil {
			e.data, e.doc = data, doc
		}
	}()
	// A name listed twice is enabled once; disabling removes each.
	for {
		_, list, err := e.section(e.doc.Root, Section(SystemSkillsKey))
		if err != nil {
			return false, err
		}
		i := -1
		if list != nil {
			i = slices.IndexFunc(list.Content, func(n *yaml.Node) bool {
				return n.Kind == yaml.ScalarNode && n.ShortTag() == "!!str" && n.Value == name
			})
		}
		if i < 0 {
			return removed, nil
		}
		if err := e.removeSystemSkill(list, i); err != nil {
			return false, err
		}
		removed = true
	}
}

// removeSystemSkill removes item i of list, the value of system-skills.
func (e *Editor) removeSystemSkill(list *yaml.Node, i int) error {
	const section = Section(SystemSkillsKey)
	switch {
	case len(list.Content) == 1:
		return e.change(section, nil, nil)
	case list.Style&yaml.FlowStyle != 0 && e.doc.Root.Style&yaml.FlowStyle == 0:
		lines := e.lines()
		from, to, text, err := removeFlow(lines, list, i)
		if err != nil {
			return fmt.Errorf("can't change %s in the config: %w; nothing changed", section, err)
		}
		want := clone(e.doc.Root)
		at, _, err := e.section(want, section)
		if err != nil {
			return err
		}
		dst := want.Content[2*at+1]
		dst.Content = slices.Delete(dst.Content, i, i+1)
		return e.keep(section, splice(lines, from, to, text), want)
	}
	return e.change(section, func(c *yaml.Node) {
		c.Content = slices.Delete(c.Content, i, i+1)
	}, func(sp []span, _ int) (int, int, string, error) {
		from, to := cut(e.lines(), sp, i)
		return from, to, "", nil
	})
}

// removeFlow removes item i of list, a flow list on one line of two items
// or more, with the comma that sets it apart.
func removeFlow(lines []string, list *yaml.Node, i int) (int, int, string, error) {
	at := list.Line - 1
	for _, n := range list.Content {
		if n.Line != list.Line {
			return 0, 0, "", errors.New("it is a flow list over several lines")
		}
	}
	// YAML breaks lines at more characters than \n, which the lines are
	// split at: positions it gives may not be on the line.
	if at < 0 || at >= len(lines) {
		return 0, 0, "", errors.New("its line can't be found")
	}
	r := []rune(lines[at])
	for _, n := range list.Content {
		if n.Column < 2 || n.Column > len(r) {
			return 0, 0, "", errors.New("its items can't be told apart")
		}
	}
	col := func(j int) int { return list.Content[j].Column - 1 }
	var from, to int
	if i+1 < len(list.Content) {
		from, to = col(i), col(i+1)
	} else {
		from = col(i) - 1
		for from > 0 && r[from] != ',' {
			from--
		}
		if r[from] != ',' {
			return 0, 0, "", errors.New("its items can't be told apart")
		}
		to = col(i)
		for to < len(r) && r[to] != ']' {
			to++
		}
		for to > col(i) && (r[to-1] == ' ' || r[to-1] == '\t') {
			to--
		}
	}
	if from >= to {
		return 0, 0, "", errors.New("its items can't be told apart")
	}
	return at, at + 1, string(r[:from]) + string(r[to:]), nil
}
