package resolve

import "github.com/ctxtra/ctxtra/internal/skillmap"

// maxSkillDesc limits a skill's description, in bytes, including the "…"
// added to a cut one.
const maxSkillDesc = 1024

// parseSkill reads name and description from a SKILL.md's YAML frontmatter,
// and returns the text after it as body.
func parseSkill(content string) (name, desc, body string, err error) {
	md, err := skillmap.ParseSkillMD(content)
	return md.Name, md.Description, md.Body, err
}
