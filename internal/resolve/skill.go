package resolve

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ctxtra/ctxtra/internal/catalog"
	"github.com/ctxtra/ctxtra/internal/config"
	"github.com/ctxtra/ctxtra/internal/fix"
	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/skillmap"
	"github.com/ctxtra/ctxtra/internal/yamlx"
)

// SkillOrigin names the config entry that supplied a skill.
func (h Hit) SkillOrigin() string {
	if h.Origin == "" {
		return config.SystemSkillsKey
	}
	return "binding " + h.Origin
}

// SkillOrigins lists the bindings that added skills, with an empty origin
// for skills added by system-skills.
func (r *Result) SkillOrigins() []string {
	var origins []string
	for _, h := range r.Skills {
		if !slices.Contains(origins, h.Origin) {
			origins = append(origins, h.Origin)
		}
	}
	return origins
}

// SkillOriginsLabel describes the origins returned by SkillOrigins.
func SkillOriginsLabel(origins []string) string {
	var labels, bindings []string
	for _, origin := range origins {
		if origin == "" {
			labels = append(labels, config.SystemSkillsKey)
		} else {
			bindings = append(bindings, origin)
		}
	}
	if len(bindings) > 0 {
		labels = append(labels, "bindings "+strings.Join(bindings, ", "))
	}
	return strings.Join(labels, " and ")
}

func (r *session) addSystemSkills() {
	for _, name := range r.env.Config.SystemSkills {
		_, err := r.addSkill(catalog.Item{Path: paths.SkillDir(name)}, Hit{Global: true})
		if err == nil {
			continue
		}
		msg := fmt.Sprintf("%s: %v", name, err)
		var f fix.Fix
		if errors.Is(err, fs.ErrNotExist) {
			msg += "; run ctxtra skill install " + name
			f = fix.Fix{Kind: fix.SkillInstall, Arg: name}
		}
		mistake := yamlx.UnreadableFile
		if catalog.IsUntrusted(err) {
			mistake = yamlx.UntrustedFile
		}
		r.res.Errors = append(r.res.Errors, &catalog.Error{File: r.env.Path, Err: &yamlx.Error{
			Part: yamlx.Part{Kind: "key", Name: config.SystemSkillsKey}, Mistake: mistake, Msg: msg, Fix: f,
		}})
	}
}

func (r *session) addSkill(it catalog.Item, h Hit) (string, error) {
	md := it.Child("SKILL.md")
	content, real, err := r.env.Catalog.Read(md, r.rd)
	switch {
	case catalog.IsUntrusted(err):
		return "", err
	case err != nil:
		return "", fmt.Errorf("%s can't be read: %w", md.Ref(), err)
	case r.skills[real]:
		return "", nil
	}
	r.skills[real] = true
	name, desc, body, err := parseSkill(string(content))
	if err != nil {
		return "", fmt.Errorf("%s: %w", md.Ref(), err)
	}
	if name == "" {
		name = filepath.Base(it.Path)
		if it.Source != "" && it.Rel == "." {
			// The top of a source in the store is named for its commit ID.
			name = it.Source
		}
	}
	h.Path, h.Name, h.Description, h.Content = real, name, desc, body
	if i := slices.IndexFunc(r.res.Skills, func(o Hit) bool { return o.Name == name }); i >= 0 {
		r.res.SameSkills = append(r.res.SameSkills, SameSkill{Name: name, First: r.res.Skills[i], Other: h})
	}
	r.res.Skills = append(r.res.Skills, h)
	return real, nil
}

// maxSkillDesc limits a skill's description, in bytes, including the "…"
// added to a cut one.
const maxSkillDesc = 1024

// parseSkill reads name and description from a SKILL.md's YAML frontmatter,
// and returns the text after it as body.
func parseSkill(content string) (name, desc, body string, err error) {
	md, err := skillmap.ParseSkillMD(content)
	return md.Name, md.Description, md.Body, err
}
