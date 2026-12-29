package cli

import (
	"fmt"
	"os"
	"slices"

	"github.com/ctxtra/ctxtra/internal/catalog"
	"github.com/ctxtra/ctxtra/internal/config"
	"github.com/ctxtra/ctxtra/internal/gitrepo"
	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/profile"
)

// importPlace is a place the skills can apply: an answer to the question.
type importPlace struct {
	Choice string `json:"bind"` // a value of --bind
	Label  string `json:"label"`
	// Where the binding applies: none of them for everywhere.
	Repo    string `json:"repo"`
	Dir     string `json:"dir"`
	Profile string `json:"profile"`
}

// places are the places the question offers here: this repository when the
// folder is in one with a remote, this folder outside the home folder, a
// profile when exactly one is active.
func (im *lineImport) places() []importPlace {
	wd, _ := os.Getwd()
	var out []importPlace
	if _, remote, err := gitrepo.MainRemote(wd); err == nil && remote != "" {
		out = append(out, importPlace{Choice: "repo", Label: fmt.Sprintf("This repository (%s, every clone)", remote), Repo: remote})
	}
	if home, err := os.UserHomeDir(); err == nil && !sameFile(home, wd) {
		dir := catalog.EscapeMeta(paths.Tilde(wd)) + "/**"
		out = append(out, importPlace{Choice: "dir", Label: fmt.Sprintf("This folder (%s)", dir), Dir: dir})
	}
	out = append(out, importPlace{Choice: "everywhere", Label: "Everywhere"})
	if active := profile.Current(); len(active.Names) == 1 {
		out = append(out, importPlace{Choice: "profile", Label: fmt.Sprintf("Profile %q", active.Names[0]), Profile: active.Names[0]})
	}
	return append(out, importPlace{Choice: "none", Label: "Nowhere yet: add the source only"})
}

// matches reports whether binding b applies exactly at p, with no other
// condition.
func (p *importPlace) matches(b *config.Binding) bool {
	if len(b.Agents) > 0 || !sameEntries(b.Profiles, p.Profile) {
		return false
	}
	if b.Location == nil {
		return p.Repo == "" && p.Dir == ""
	}
	l := b.Location
	if len(l.RepoSets) > 0 {
		return false
	}
	if p.Repo != "" {
		return len(l.Dirs) == 0 && len(l.Repos) == 1 && !l.Repos[0].Not && l.Repos[0].Subdirs == nil && config.RepoID(l.Repos[0].Repo) == p.Repo
	}
	return p.Dir != "" && len(l.Repos) == 0 && len(l.Dirs) == 1 && !l.Dirs[0].Not && l.Dirs[0].Value == p.Dir
}

func (p *importPlace) matchingBindings(cfg *config.Config) []*config.Binding {
	if p.Choice == "none" {
		return nil
	}
	var bindings []*config.Binding
	for _, b := range cfg.Bindings {
		if !b.Broken() && p.matches(b) {
			bindings = append(bindings, b)
		}
	}
	return bindings
}

// sameEntries reports whether list is exactly one plain entry value, or
// empty when value is "".
func sameEntries(list []config.Entry, value string) bool {
	if value == "" {
		return len(list) == 0
	}
	return len(list) == 1 && !list[0].Not && list[0].Value == value
}

// everywhereBinding is the source's binding for everywhere that an import
// for everywhere adds to: one with only its name and plain entries of the
// source in skills and skill-dirs. "" when there is none.
func (im *lineImport) everywhereBinding(cfg *config.Config) string {
	for _, b := range cfg.Bindings {
		if extendable(b, im.srcName) {
			return b.Name
		}
	}
	return ""
}

func extendable(b *config.Binding, src string) bool {
	if b.Broken() || b.Location != nil || b.Profiles != nil || b.Agents != nil ||
		len(slices.Concat(b.Collections, b.Instructions, b.MCPServers)) > 0 || len(b.Skills)+len(b.SkillDirs) == 0 {
		return false
	}
	return !slices.ContainsFunc(slices.Concat(b.Skills, b.SkillDirs), func(e config.Entry) bool {
		return e.Not || !e.InSource || e.Source != src
	})
}

// binding is the new binding for entries at p.
func (p *importPlace) binding(e importEntries) newBinding {
	b := newBinding{Skills: e.skills, SkillDirs: e.skillDirs}
	switch {
	case p.Repo != "":
		b.Repos = []string{p.Repo}
	case p.Dir != "":
		b.Dirs = []string{p.Dir}
	case p.Profile != "":
		b.Profiles = []string{p.Profile}
	}
	return b
}

// samePlace checks that this folder gives the place the plan recorded for
// c: the same remote for repo, the same folder for dir, the same single
// active profile for profile.
func (im *lineImport) samePlace(p *importPlan, c *planChoice) error {
	if c.Repo == "" && c.Dir == "" && c.Profile == "" {
		return nil
	}
	for _, now := range im.places() {
		if now.Choice == c.Choice && now.Repo == c.Repo && now.Dir == c.Dir && now.Profile == c.Profile {
			return nil
		}
	}
	return fmt.Errorf("the plan no longer holds: this folder doesn't give the place the plan has for --bind %s (%s); nothing changed. Plan again here: %s",
		c.Choice, c.place(), p.again())
}
