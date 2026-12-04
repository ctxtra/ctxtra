package config

import (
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
