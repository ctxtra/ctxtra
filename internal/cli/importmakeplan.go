package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ctxtra/ctxtra/internal/config"
	"github.com/ctxtra/ctxtra/internal/fsutil"
	"github.com/ctxtra/ctxtra/internal/importline"
	"github.com/ctxtra/ctxtra/internal/resolve"
	"github.com/ctxtra/ctxtra/internal/skillmap"
	"github.com/ctxtra/ctxtra/internal/source"
)

func (im *lineImport) collectInventory() error {
	left := fsutil.MaxTraversalEntries
	im.inventory = make(map[string]source.Inventory, len(im.selected))
	for _, skill := range im.selected {
		if _, ok := im.inventory[skill.Dir]; ok {
			continue
		}
		files, err := im.snap.Inventory(skill.Dir, &left, true)
		if err != nil {
			return fmt.Errorf("listing selected skill files: %w", err)
		}
		im.inventory[skill.Dir] = files
	}
	return nil
}

// collectWarnings gathers what the plan warns about before the question:
// links and submodules that the store leaves out of a selected folder,
// skills that another of the same name hides, and the content warnings of
// the selected files.
func (im *lineImport) collectWarnings() {
	add := func(code, format string, a ...any) {
		im.diags = append(im.diags, planDiag{Severity: "warning", Code: code, Message: fmt.Sprintf(format, a...)})
	}
	for _, s := range im.selected {
		for _, sk := range im.inventory[s.Dir].Skipped {
			add(sk.Kind+"_left_out", "%s: %s is a %s; ctxtra leaves it out, so the skill may miss it",
				source.Sanitize(s.Name), source.Sanitize(sk.Path), sk.Kind)
		}
	}
	for _, s := range im.selected {
		if sk := skillAt(im.skills, s.Dir); sk != nil {
			var hidden []string
			for _, d := range im.skills.Hidden(sk.Name) {
				hidden = append(hidden, d.Dir)
			}
			if len(hidden) > 0 {
				add("hidden_duplicate", "%s: %s has the name; it hides the skills of that name in %s", source.Sanitize(sk.Name), source.Sanitize(sk.Dir), source.Sanitize(strings.Join(hidden, ", ")))
			}
		}
	}
	c := im.contentCheck(im.srcName)
	for _, s := range im.selected {
		for _, p := range im.inventory[s.Dir].Files {
			data, ok := read(im.snap, p)
			if !ok {
				continue
			}
			shown, n := c.scan(p, data, nil)
			for _, f := range shown {
				// Agents get the place and the check, not the text.
				msg := fmt.Sprintf("%s:%d: %s", source.Sanitize(p), f.Line, f.Check)
				im.diags = append(im.diags, planDiag{Severity: "warning", Code: "content_warning", Message: msg,
					Text: msg + ": " + source.Sanitize(f.Text)})
			}
			if n > maxWarnings {
				add("content_warnings_cut", "%s: %d content warnings; the first %d are shown", source.Sanitize(p), n, maxWarnings)
			}
		}
	}
	if im.plugin != nil {
		im.pluginWarnings()
	}
}

// follows says what a source of the plan follows.
func (p *importPlan) follows() string {
	switch p.Ref.Kind {
	case config.Tag:
		return "the tag " + p.Ref.Name + ": a moved tag is reviewed"
	case config.Rev:
		if p.Pinned {
			return "nothing: it stays at this commit, as gh keeps a pinned skill"
		}
		return "nothing: it stays at this commit"
	case config.Branch:
		switch {
		case p.Catalog != nil:
			return "the branch " + p.Ref.Name + ", " + p.Catalog.Follows
		case p.Ref.Name != p.Default:
		case p.Form == string(importline.Gh):
			return "the branch " + p.Ref.Name + ": gh itself would install the newest release, if the repository has one; " +
				"ctxtra follows the default branch until it can follow releases"
		default:
			return "the branch " + p.Ref.Name + ": npx installs from the default branch"
		}
	}
	return "the branch " + p.Ref.Name
}

// makePlan gathers what the import writes, with the binding for each place
// this folder offers.
func (im *lineImport) makePlan() *importPlan {
	p := &importPlan{
		Line: im.againWords(), Form: string(im.line.Installer), Pinned: im.line.RefFrom == importline.Pin,
		Repository: im.address, Fetch: im.repo.URL, Stored: im.address,
		Ref: im.ref, Default: im.def, Commit: im.commit, Date: im.date,
		Source: im.srcName, Reused: im.reused != nil,
		SkillsKey: im.entries.skills, DirsKey: im.entries.skillDirs,
	}
	if im.reused == nil && im.ref.Kind != config.Rev {
		p.Head, p.Fetched = im.head, im.started.UTC()
	}
	if im.accepted != nil {
		p.Stored = resolve.RemoteOf(&config.Source{Repo: im.accepted.Repo})
		p.ReusedRepo = im.reused.Repo
	}
	p.AllNamed = len(p.SkillsKey) == 1 && strings.HasSuffix(p.SkillsKey[0], ":*")
	if im.plugin != nil {
		c := im.plugin.cat
		p.Catalog = &c
	}
	selected := map[string]bool{}
	for _, s := range im.selected {
		selected[s.Dir] = true
		key := "skills"
		if slices.Contains(im.entries.skillDirs, im.named[s.Dir]) {
			key = "skill-dirs"
		}
		var files []string
		for _, f := range im.inventory[s.Dir].Files {
			files = append(files, strings.TrimPrefix(f, s.Dir+"/"))
		}
		p.Skills = append(p.Skills, importSkill{Name: s.Name, Dir: s.Dir, Entry: im.named[s.Dir], ConfigKey: key,
			Files: files, Why: im.entries.why[s.Dir]})
	}
	for _, s := range im.found {
		if !selected[s.Dir] {
			p.Others = append(p.Others, planOther{Name: s.Name, Dir: s.Dir, Selector: im.otherSelector(s)})
		}
	}
	if im.skills != nil {
		for _, s := range im.skills.Skills {
			if !selected[s.Dir] {
				p.MoreNames = append(p.MoreNames, s.Name)
			}
		}
	}
	p.Diags = im.diags
	for _, s := range p.Skills {
		if s.Why != "" {
			// The reason can quote the skill's files, as a parser's error
			// does: agents get only that the folder has no name.
			msg := fmt.Sprintf("%s: bound by its folder, %s: ctxtra's map of the source gives the folder no skill name", source.Sanitize(s.Name), source.Sanitize(s.Entry))
			p.Diags = append(p.Diags, planDiag{Severity: "notice", Code: "bound_by_folder", Message: msg,
				Text: fmt.Sprintf("%s: bound by its folder, %s: %s", source.Sanitize(s.Name), source.Sanitize(s.Entry), source.Sanitize(s.Why))})
		}
	}
	if len(p.Skills) == 0 {
		return p
	}
	taken := map[string]bool{}
	for _, b := range im.env.Config.Bindings {
		taken[b.Name] = true
	}
	name := importline.BindingName(p.Source, func(n string) bool { return taken[n] })
	extend := im.everywhereBinding(im.env.Config)
	folders := sourceFolders{fsys: skillmap.CaseExact(im.snap), m: im.skills, src: p.Source}
	dirs := p.skillFolders()
	for _, place := range im.places() {
		c := planChoice{importPlace: place, Binding: name}
		has := folders.coveringBinding(place.matchingBindings(im.env.Config), dirs)
		switch {
		case place.Choice == "none":
			c.Binding = ""
		case has != "":
			c.Binding, c.AlreadyAdded = has, true
		case place.Choice == "everywhere" && extend != "":
			c.Binding, c.Extend = extend, true
			for _, b := range im.env.Config.Bindings {
				if b.Name == extend {
					c.HeldSkills, c.HeldDirs = entryTexts(b.Skills), entryTexts(b.SkillDirs)
				}
			}
		}
		p.Choices = append(p.Choices, c)
	}
	return p
}

// otherSelector is what the line takes to select s as well: --skill NAME
// for npx; for gh, the word after the repository, in place of the one there.
func (im *lineImport) otherSelector(s importline.Skill) string {
	if im.line.Installer == importline.Gh {
		return shellLine([]string{importline.GhSelector(im.found, s)})
	}
	return shellLine([]string{"--skill", im.selector(im.found, s)})
}

func choiceNames(p *importPlan) []string {
	var out []string
	for _, c := range p.Choices {
		out = append(out, c.Choice)
	}
	return out
}
