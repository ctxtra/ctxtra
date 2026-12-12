package cli

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ctxtra/ctxtra"
	"github.com/ctxtra/ctxtra/internal/agent/registry"
	"github.com/ctxtra/ctxtra/internal/config"
	"github.com/ctxtra/ctxtra/internal/edit"
	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/resolve"
	"github.com/ctxtra/ctxtra/internal/skill"
	"github.com/ctxtra/ctxtra/internal/term"
	"github.com/ctxtra/ctxtra/internal/yamlx"
)

// topic is a docs page that ctxtra help shows: a file, or one section of it.
type topic struct {
	name, file, section, about string
}

var topics = []topic{
	{"config", "docs/spec.md", "", "the config format and its rules: conditions, sources, trust, updates, limits"},
	{"scenarios", "docs/scenarios.md", "", "use cases step by step, and what ctxtra protects you from"},
	{"agents", "docs/guide.md", "## Limits", "what differs between agents: size limits, resumed sessions, subagents"},
}

func findTopic(name string) (topic, bool) {
	i := slices.IndexFunc(topics, func(t topic) bool { return t.name == name })
	if i < 0 {
		return topic{}, false
	}
	return topics[i], true
}

// read returns the topic's text: the file, or its section up to the next
// heading of the same level.
func (t topic) read() (string, error) {
	b, err := ctxtra.Doc(t.file)
	if err != nil {
		return "", err
	}
	text := string(b)
	if t.section == "" {
		return text, nil
	}
	_, rest, ok := strings.Cut(text, "\n"+t.section+"\n")
	if !ok {
		return "", fmt.Errorf("%s has no section %q", t.file, t.section)
	}
	level := t.section[:strings.Index(t.section, " ")+1]
	if i := strings.Index(rest, "\n"+level); i >= 0 {
		rest = rest[:i+1]
	}
	return t.section + "\n" + rest, nil
}

// checkSkill fails unless name is one of ctxtra's skills.
func checkSkill(stdio IO, cmd, name string) bool {
	if ctxtra.Skill(name) == nil {
		fmt.Fprintf(stdio.Err, "ctxtra %s: no skill %q; skills: %s\n", cmd, name, skillNames())
		return false
	}
	return true
}

// skillInfo is a skill in the output of skill list.
type skillInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Installed   bool   `json:"installed"`
	Enabled     bool   `json:"enabled"`
}

// skillList is skill list.
func skillList(stdio IO, asJSON bool) int {
	env := loadEnv()
	problems := errorTexts(env.Errors)
	out := []skillInfo{}
	for _, name := range ctxtra.SkillNames() {
		i := skillInfo{Name: name, Description: description(name)}
		i.Installed = skillInstalled(name)
		i.Enabled = slices.Contains(env.Config.SystemSkills, name)
		out = append(out, i)
	}
	if asJSON {
		writeJSON(stdio.Out, out, diagnostics("error", problems))
		if len(problems) > 0 {
			return 1
		}
		return 0
	}
	for _, i := range out {
		state := "not installed"
		switch {
		case i.Installed && i.Enabled:
			state = "installed; enabled for every session"
		case i.Installed:
			state = "installed; absent from system-skills"
		case i.Enabled:
			state = "not installed; run ctxtra skill install " + i.Name
		}
		fmt.Fprintf(stdio.Out, "%s: %s\n  %s\n", i.Name, state, i.Description)
	}
	for _, p := range problems {
		fmt.Fprintf(stdio.Err, "error: %s\n", p)
	}
	if len(problems) > 0 {
		return 1
	}
	return 0
}

// description is the description in the front matter of a skill's
// SKILL.md.
func description(name string) string {
	b, err := fs.ReadFile(ctxtra.Skill(name), "SKILL.md")
	if err != nil {
		return ""
	}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		if d, ok := strings.CutPrefix(sc.Text(), "description:"); ok {
			return strings.Trim(strings.TrimSpace(d), `"'`)
		}
	}
	return ""
}

// skillShow is skill show: SKILL.md of the skill, then each other file of
// it after a line that names it, so that the output pasted into an agent is
// the whole skill.
func skillShow(stdio IO, name string) int {
	if !checkSkill(stdio, "skill show", name) {
		return 1
	}
	if err := printSkill(stdio.Out, name); err != nil {
		fmt.Fprintf(stdio.Err, "ctxtra skill show: %v\n", err)
		return 1
	}
	return 0
}

func printSkill(w io.Writer, name string) error {
	src := ctxtra.Skill(name)
	b, err := fs.ReadFile(src, "SKILL.md")
	if err != nil {
		return err
	}
	w.Write(b)
	return fs.WalkDir(src, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || p == "SKILL.md" {
			return err
		}
		b, err := fs.ReadFile(src, p)
		if err != nil {
			return err
		}
		fmt.Fprintf(w, "\n<!-- ctxtra skill file: %s -->\n\n", p)
		w.Write(b)
		return nil
	})
}

// skillInstall enables a bundled skill and installs its files under the same
// write lock, so both changes can be rolled back together.
func skillInstall(stdio IO, name string, dryRun bool) int {
	if !checkSkill(stdio, "skill install", name) {
		return 1
	}
	fail := func(err error) int {
		fmt.Fprintf(stdio.Err, "ctxtra skill install: %v\n", err)
		return 1
	}
	staged, remove, err := skill.Stage(name)
	if err != nil {
		return fail(err)
	}
	defer remove()
	s := newSources(stdio)
	dir := paths.Tilde(paths.SkillDir(name))
	if dryRun {
		data, err := readConfig(s.file)
		if err != nil {
			return fail(err)
		}
		ed, err := config.NewEditor(data)
		if err != nil {
			return fail(err)
		}
		added, err := planSkill(s.file, ed, name, staged)
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(stdio.Out, "would write the %s skill to %s\n", name, dir)
		if added {
			fmt.Fprintf(stdio.Out, "would add %s to system-skills\n", name)
		}
		fmt.Fprintln(stdio.Out, "nothing changed (--dry-run)")
		return 0
	}
	changed, added, err := installStaged(s, name, staged)
	if err != nil {
		return fail(err)
	}
	if changed {
		term.Fprintf(stdio.Out, term.Green, "Installed to %s\n", dir)
	} else {
		fmt.Fprintf(stdio.Out, "The %s skill in %s is up to date.\n", name, dir)
	}
	if added {
		term.Fprintf(stdio.Out, term.Green, "Added %s to system-skills in %s\n", name, paths.Tilde(s.file))
	}
	ready := "The skill is ready for new agent sessions in any folder."
	if name == skill.Base {
		ready += " Ask your agent to help you get started with ctxtra."
	}
	fmt.Fprintln(stdio.Out, ready)
	return 0
}

// installSkill writes the files of ctxtra's skill name and adds the name to
// system-skills, as skill install does. changed is false when the files
// were up to date, and added when the name was in the list already.
func installSkill(s *sources, name string) (changed, added bool, err error) {
	staged, remove, err := skill.Stage(name)
	if err != nil {
		return false, false, err
	}
	defer remove()
	return installStaged(s, name, staged)
}

// installStaged is installSkill with the skill's files staged in staged:
// they and the config are written under the same lock, so that both can be
// rolled back together.
func installStaged(s *sources, name, staged string) (changed, added bool, err error) {
	err = s.writeCommit(func(tx *edit.Tx) (err error) {
		added, err = planSkill(s.file, tx.Config, name, staged)
		return err
	}, func(write func() error) (err error) {
		changed, err = skill.Install(name, write)
		return err
	})
	return changed, added, err
}

func planSkill(file string, ed *config.Editor, name, staged string) (bool, error) {
	added, err := ed.AddSystemSkill(name)
	if err != nil {
		return false, err
	}
	agents := registry.Names()
	if err := ed.Check(config.Options{Agents: agents}); err != nil {
		return false, fmt.Errorf("nothing changed: %w", err)
	}
	env := resolve.LoadData(file, ed.Bytes(), agents)
	if err := env.Fatal(); err != nil {
		return false, err
	}
	// Only the bundled skills are required in every session. Check whether
	// they fit even without user bindings.
	env.Config.Bindings = nil
	dir := paths.SkillDir(name)
	env.Catalog, err = env.Catalog.WithOverlay(dir, staged)
	if err != nil {
		return false, fmt.Errorf("nothing changed: %w", err)
	}
	wd, _ := os.Getwd()
	res := env.Resolve(resolve.Input{Dir: wd})
	want := filepath.Join(paths.Real(filepath.Dir(dir)), filepath.Base(dir), "SKILL.md")
	if !slices.ContainsFunc(res.Skills, func(h resolve.Hit) bool { return h.Path == want }) {
		return false, fmt.Errorf("sessions wouldn't get %s from system-skills; see ctxtra doctor; nothing changed", name)
	}
	for _, e := range res.Errors {
		if e.Err.Mistake == yamlx.OverCapacity {
			return false, fmt.Errorf("nothing changed: %w", e)
		}
	}
	if problems := (report{}).capacityErrors(res); len(problems) > 0 {
		return false, fmt.Errorf("nothing changed:\n  %s", strings.Join(problems, "\n  "))
	}
	return added, nil
}

func skillInstalled(name string) bool {
	info, err := os.Stat(filepath.Join(paths.SkillDir(name), "SKILL.md"))
	return err == nil && info.Mode().IsRegular()
}

func systemSkillReady(name string) bool {
	return systemSkillEnabled(name) && skillInstalled(name)
}

func systemSkillEnabled(name string) bool {
	return slices.Contains(loadEnv().Config.SystemSkills, name)
}
