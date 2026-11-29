package cli

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/ctxtra/ctxtra/internal/catalog"
	"github.com/ctxtra/ctxtra/internal/manifest"
	"github.com/ctxtra/ctxtra/internal/skillmap"
)

func (a *app) sourceSkillsCmd() *cobra.Command {
	var asJSON bool
	c := &cobra.Command{
		Use:   "skills NAME",
		Short: "List a source's skills and how to bind them",
		Long: `List the skills of a source, offline: of its accepted commit for a repo
source, as it is now for a dir source. Each skill has the name to write in
a binding's skills, such as team:deploy, and its folder. A skill that takes
no name, such as one whose name an earlier skill has or an internal one, is
a notice that says why; a skill that something is wrong with is a warning.
Bind those by folder with skill-dirs.`,
		Example: `  ctxtra source skills vercel
  ctxtra source skills vercel --json`,
		Args: exactly("NAME"),
		RunE: a.run(func(_ *cobra.Command, args []string) error {
			return code(newSources(a.IO).skills(args[0], asJSON))
		}),
	}
	c.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	return c
}

// sourceSkills is the data of source skills --json.
type sourceSkills struct {
	Source string        `json:"source"`
	Skills []sourceSkill `json:"skills"`
}

// sourceSkill is a skill in source skills --json.
type sourceSkill struct {
	Name        string `json:"name"`
	Dir         string `json:"dir"`
	Description string `json:"description"`
}

// skills is source skills: the skill map of source name.
func (s *sources) skills(name string, asJSON bool) int {
	const cmd = "source skills"
	env, err := s.load()
	if err != nil {
		return failEnv(s.IO, cmd, asJSON, err)
	}
	cs := env.Catalog.Source(name)
	if cs == nil {
		return s.fail(cmd, errors.New("no source named "+name))
	}
	if cs.State != catalog.Active {
		return s.fail(cmd, fmt.Errorf("source %s: %s", name, cs.Why))
	}
	m, err := env.Catalog.SkillMap(cs)
	if m == nil {
		return s.fail(cmd, err)
	}
	var diags []diagnostic
	if err != nil {
		diags = append(diags, diagnostic{skillmap.Error, err.Error()})
	}
	if m.Declared {
		diags = append(diags, diagnostic{skillmap.Notice, manifest.FileName + " lists the skills; the source isn't searched"})
	}
	for _, d := range m.Diagnostics {
		if d.Severity != skillmap.Error {
			diags = append(diags, diagnostic{d.Severity, d.String()})
		}
	}
	failed := 0
	if err != nil {
		failed = 1
	}
	skills := []sourceSkill{}
	for _, sk := range m.Skills {
		skills = append(skills, sourceSkill{sk.Name, sk.Dir, sk.Description})
	}
	if asJSON {
		writeJSON(s.Out, sourceSkills{name, skills}, diags)
		return failed
	}
	fmt.Fprintf(s.Out, "source %s: %s\n", name, plural(len(skills), "skill"))
	width := 0
	for _, sk := range skills {
		width = max(width, len(sk.Name))
	}
	for _, sk := range skills {
		fmt.Fprintf(s.Out, "  %-*s  %s\n", width, sk.Name, sk.Dir)
	}
	for _, d := range diags {
		fmt.Fprintf(s.Err, "%s: %s\n", d.Severity, d.Message)
	}
	return failed
}
