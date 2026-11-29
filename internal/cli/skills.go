package cli

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/ctxtra/ctxtra/internal/catalog"
	"github.com/ctxtra/ctxtra/internal/skillmap"
)

func (a *app) sourceSkillsCmd() *cobra.Command {
	var asJSON bool
	c := &cobra.Command{
		Use:   "skills NAME",
		Short: "List a source's skills and how to bind them",
		Long: `List the skills of a source, offline: of its accepted commit for a repo
source, as it is now for a dir source. Each skill has the reference to write
in a binding's skills, such as team:deploy. Skills that take no name, such as
one hidden behind an earlier skill with the same name or an internal one,
are listed with the reason and the skill-dirs entry that binds them by folder.`,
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

// sourceSkill is a skill in source skills --json.
type sourceSkill struct {
	Name string `json:"name,omitempty"`
	// Written is the SKILL.md name when it isn't Name.
	Written     string `json:"written,omitempty"`
	Folder      string `json:"folder"`
	Description string `json:"description,omitempty"`
	// Origin is found or declared.
	Origin string `json:"origin"`
	Found  string `json:"found"`
	Plugin string `json:"plugin,omitempty"`
	// Ref is what a binding's skills holds for it; SkillDir what its
	// skill-dirs holds for one that takes no name.
	Ref      string `json:"ref,omitempty"`
	Reason   string `json:"reason,omitempty"`
	Detail   string `json:"detail,omitempty"`
	HiddenBy string `json:"hidden_by,omitempty"`
	SkillDir string `json:"skill_dir,omitempty"`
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
	var named, other []sourceSkill
	for _, sk := range m.Skills {
		i := sourceSkill{Name: sk.Name, Written: sk.Written, Folder: sk.Dir, Description: sk.Description, Origin: "found",
			Found: sk.Found, Plugin: sk.Plugin, Reason: sk.Reason, Detail: sk.Detail, HiddenBy: sk.HiddenBy}
		if sk.Found == skillmap.Declared {
			i.Origin = "declared"
		}
		if sk.Named() && err == nil {
			i.Ref = name + ":" + sk.Name
			named = append(named, i)
			continue
		}
		if sk.Reason != skillmap.Broken {
			i.SkillDir = name + ":" + sk.Dir
		}
		other = append(other, i)
	}
	var problems []string
	if err != nil {
		problems = append(problems, err.Error())
	}
	problems = append(problems, m.Errors...)
	if asJSON {
		if named == nil {
			named = []sourceSkill{}
		}
		if other == nil {
			other = []sourceSkill{}
		}
		writeJSON(s.Out, map[string]any{"source": name, "declared": m.Declared, "skills": named, "other": other},
			diagnostics("error", problems))
		return min(len(problems), 1)
	}
	how := "found by the search"
	if m.Declared {
		how = "declared in its manifest"
	}
	fmt.Fprintf(s.Out, "source %s: %s, %s\n", name, plural(len(named), "skill"), how)
	for _, i := range named {
		line := "  " + i.Ref + "  " + i.Folder
		if i.Written != "" {
			line += "  (SKILL.md name: " + i.Written + ")"
		}
		fmt.Fprintln(s.Out, line)
		if i.Description != "" {
			fmt.Fprintf(s.Out, "      %s\n", cut(i.Description, 100))
		}
	}
	if len(other) > 0 {
		fmt.Fprintln(s.Out, "skills that take no name:")
	}
	for _, i := range other {
		why := i.Detail
		if i.Reason == skillmap.Hidden {
			why = "hidden behind " + i.HiddenBy + ", which has the name " + i.Name
		}
		fmt.Fprintf(s.Out, "  %s: %s\n", i.Folder, why)
		if i.SkillDir != "" {
			fmt.Fprintf(s.Out, "      bind it by folder: skill-dirs: ['%s']\n", i.SkillDir)
		}
	}
	for _, p := range problems {
		fmt.Fprintf(s.Out, "error: %s\n", p)
	}
	return min(len(problems), 1)
}
