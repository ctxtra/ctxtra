package skillmap

import (
	"errors"
	"fmt"
	"strings"

	"go.yaml.in/yaml/v3"
)

// maxDescription limits a skill's description, in bytes, including the "…"
// added to a cut one.
const maxDescription = 1024

const ellipsis = "…"

// SkillMD is what ctxtra reads from a SKILL.md file.
type SkillMD struct {
	// Name is the frontmatter's name as written, trimmed; "" when there is
	// none.
	Name string
	// Description has its runs of white space joined, and is cut to 1,024
	// bytes.
	Description string
	// Body is the text after the frontmatter.
	Body string
	// Internal: metadata.internal is true, "true" or "1": the author marks
	// the skill as a tool for working on its own repository.
	Internal bool
}

// ParseSkillMD reads a SKILL.md as sessions do: YAML frontmatter with a
// description. Unknown keys are ignored: skills are written for other
// tools too. Without a description, the error comes with the name.
func ParseSkillMD(content string) (SkillMD, error) {
	content = strings.TrimPrefix(content, "\ufeff")
	rest, ok := strings.CutPrefix(strings.ReplaceAll(content, "\r\n", "\n"), "---\n")
	if !ok {
		return SkillMD{}, errors.New("no YAML frontmatter (a SKILL.md starts with ---)")
	}
	front, body, ok := frontmatter(rest)
	if !ok {
		return SkillMD{}, errors.New("frontmatter is not closed with a --- line")
	}
	var meta struct {
		Name        string    `yaml:"name"`
		Description string    `yaml:"description"`
		Metadata    yaml.Node `yaml:"metadata"`
	}
	if err := yaml.Unmarshal([]byte(front), &meta); err != nil {
		return SkillMD{}, fmt.Errorf("bad frontmatter: %s", strings.Join(strings.Fields(err.Error()), " "))
	}
	desc := strings.Join(strings.Fields(meta.Description), " ")
	if desc == "" {
		return SkillMD{Name: strings.TrimSpace(meta.Name)}, errors.New("frontmatter has no description")
	}
	if len(desc) > maxDescription {
		desc = truncate(desc, maxDescription-len(ellipsis)) + ellipsis
	}
	return SkillMD{Name: strings.TrimSpace(meta.Name), Description: desc, Body: strings.TrimSpace(body),
		Internal: internal(&meta.Metadata)}, nil
}

// internal reports whether metadata, a YAML map, has internal set to true,
// "true" or "1", as the skills CLI reads it.
func internal(metadata *yaml.Node) bool {
	metadata = unalias(metadata)
	if metadata.Kind != yaml.MappingNode {
		return false
	}
	for i := 0; i+1 < len(metadata.Content); i += 2 {
		k, v := unalias(metadata.Content[i]), unalias(metadata.Content[i+1])
		if k.Value != "internal" || v.Kind != yaml.ScalarNode {
			continue
		}
		switch v.ShortTag() {
		case "!!bool":
			var b bool
			return v.Decode(&b) == nil && b
		case "!!str":
			return v.Value == "true" || v.Value == "1"
		}
		return false
	}
	return false
}

// unalias is the node that n, a YAML alias, stands for; n itself when it
// isn't one.
func unalias(n *yaml.Node) *yaml.Node {
	for i := 0; n.Kind == yaml.AliasNode && n.Alias != nil && i < 100; i++ {
		n = n.Alias
	}
	return n
}

// frontmatter splits s at the first line that is exactly "---" (trailing
// spaces allowed) into the lines before and after it, and reports whether
// there is one.
func frontmatter(s string) (front, rest string, ok bool) {
	n := 0
	for line := range strings.Lines(s) {
		if strings.TrimRight(line, " \t\n") == "---" {
			return s[:n], s[n+len(line):], true
		}
		n += len(line)
	}
	return "", "", false
}

// truncate cuts s to at most n bytes without splitting a UTF-8 character.
func truncate(s string, n int) string {
	for n > 0 && n < len(s) && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n]
}
