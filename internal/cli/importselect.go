package cli

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/ctxtra/ctxtra/internal/catalog"
	"github.com/ctxtra/ctxtra/internal/importline"
	"github.com/ctxtra/ctxtra/internal/skillmap"
	"github.com/ctxtra/ctxtra/internal/source"
	"github.com/ctxtra/ctxtra/internal/term"
)

// selectSkills finds the skills the installer selects, and asks which ones
// when the line names none and there are several.
func (im *lineImport) selectSkills() error {
	if im.plugin != nil {
		return im.selectPlugin()
	}
	sel := importline.SelectNpx
	if im.line.Installer == importline.Gh {
		sel = importline.SelectGh
	}
	found, selected, err := sel(im.snap, im.line)
	tool := im.line.Installer.Tool()
	var nf *importline.NotFoundError
	switch {
	case errors.As(err, &nf) && im.reused != nil:
		return im.notAtCommit(source.Sanitize(nf.Name))
	case errors.Is(err, importline.ErrNoPath) && im.reused != nil:
		return im.notAtCommit(source.Sanitize(im.line.Path))
	case errors.As(err, &nf) && im.line.Installer == importline.Gh && importline.IsGhPath(nf.Name):
		return fmt.Errorf("%s isn't a skill's folder in %s at %s", source.Sanitize(nf.Name), im.address, source.Short(im.commit))
	case errors.As(err, &nf):
		return fmt.Errorf("%s finds no skill %s in %s; it finds %s", tool, source.Sanitize(nf.Name), im.address, im.foundNames(nf.Found))
	case errors.Is(err, importline.ErrNoPath):
		return fmt.Errorf("%v at %s", err, source.Short(im.commit))
	case err != nil:
		return errors.New(source.Sanitize(err.Error()))
	case len(found) == 0 && len(selected) == 0:
		return fmt.Errorf("%s finds no skill in %s at %s", tool, im.address, source.Short(im.commit))
	}
	im.found, im.selected = found, selected
	if selected != nil || im.o.dryRun {
		return nil
	}
	return im.pick()
}

// listFound lists the skills the installer finds, numbered.
func (im *lineImport) listFound() {
	if im.plugin != nil {
		fmt.Fprintf(im.Out, "The line names no skill; the plugin %s has %s, in %s at %s:\n",
			source.Sanitize(im.plugin.name), term.Plural(len(im.found), "skill"), im.address, source.Short(im.commit))
	} else {
		fmt.Fprintf(im.Out, "The line names no skill; %s finds %s in %s at %s:\n",
			im.line.Installer.Tool(), term.Plural(len(im.found), "skill"), im.address, source.Short(im.commit))
	}
	for i, s := range im.found {
		fmt.Fprintf(im.Out, "  %d) %s  in %s\n", i+1, source.Sanitize(im.selector(im.found, s)), source.Sanitize(s.Dir))
	}
}

// showListing is --dry-run's answer to a line without a skill: the skills
// to choose from, with the selector to add to the line, and no plan.
func (im *lineImport) showListing() {
	if im.o.json {
		p := im.makePlan()
		writeJSON(im.Out, p.data(im.sourceYAML(p), nil), p.diagnostics())
		return
	}
	im.listFound()
	switch im.line.Installer {
	case importline.Gh:
		fmt.Fprintln(im.Out, "To import one, put it after the repository in the line, as listed. Nothing changed (--dry-run)")
	case importline.Plugin:
		fmt.Fprintln(im.Out, "To import some, add --skill NAME to the line for each, or --all for every one. Nothing changed (--dry-run)")
	default:
		fmt.Fprintln(im.Out, "To import some, add --skill NAME to the line for each. Nothing changed (--dry-run)")
	}
}

// foundNames lists skills as the line would select them.
func (im *lineImport) foundNames(skills []importline.Skill) string {
	if len(skills) == 0 {
		return "none"
	}
	var names []string
	for _, s := range skills {
		names = append(names, source.Sanitize(im.selector(skills, s)))
	}
	return strings.Join(names, ", ")
}

// selector is what the line takes to select s out of found: its name for
// npx, what gh or --skill of a plugin selects it alone by.
func (im *lineImport) selector(found []importline.Skill, s importline.Skill) string {
	switch im.line.Installer {
	case importline.Gh:
		return importline.GhSelector(found, s)
	case importline.Plugin:
		return importline.PluginSelector(found, s)
	}
	return s.Name
}

// againWords are the words after ctxtra import --dry-run that plan this
// import again: --name, the line, and the skills picked at the question
// as the line selects them. nil when no line selects them: gh takes one
// skill, or all.
func (im *lineImport) againWords() []string {
	var w []string
	if im.o.name != "" {
		w = append(w, "--name", im.o.name)
	}
	w = append(w, im.words...)
	// Options go before a -- in the line, after which every word is an
	// argument.
	flags := func(f ...string) []string {
		i := slices.Index(w, "--")
		if i < 0 {
			i = len(w)
		}
		return slices.Insert(w, i, f...)
	}
	switch {
	case !im.picked:
		return w
	case im.line.Installer == importline.Gh && len(im.selected) == len(im.found):
		return flags("--all")
	case im.line.Installer == importline.Gh && len(im.selected) == 1:
		return append(w, importline.GhSelector(im.found, im.selected[0]))
	case im.line.Installer == importline.Gh:
		return nil
	}
	var f []string
	for _, s := range im.selected {
		f = append(f, "--skill", im.selector(im.found, s))
	}
	return flags(f...)
}

// pick lists the skills the installer finds and, in a terminal, asks which
// ones to import.
func (im *lineImport) pick() error {
	im.listFound()
	term.Fprintf(im.Err, term.Bold, "Which skills? Numbers, or all: ")
	answer, err := im.in.ReadString('\n')
	if err != nil {
		fmt.Fprintln(im.Err)
		return errors.New("no answer; nothing changed")
	}
	answer = strings.TrimSpace(answer)
	if answer == "" {
		fmt.Fprintln(im.Out, "nothing chosen; nothing changed")
		return nil
	}
	im.picked = true
	if strings.EqualFold(answer, "all") {
		im.selected = im.found
		return im.checkPicked()
	}
	chosen := map[int]bool{}
	for _, f := range strings.FieldsFunc(answer, func(r rune) bool { return r == ',' || r == ' ' }) {
		n, err := strconv.Atoi(f)
		if err != nil || n < 1 || n > len(im.found) {
			return fmt.Errorf("%q is not a number from 1 to %d; nothing changed", f, len(im.found))
		}
		chosen[n-1] = true
	}
	for i, s := range im.found {
		if chosen[i] {
			im.selected = append(im.selected, s)
		}
	}
	return im.checkPicked()
}

// checkPicked refuses picked skills that gh refuses to install together.
func (im *lineImport) checkPicked() error {
	if im.line.Installer != importline.Gh {
		return nil
	}
	if err := importline.GhCollisions(im.selected); err != nil {
		return fmt.Errorf("%s; nothing changed", source.Sanitize(err.Error()))
	}
	return nil
}

// nameSkills turns the selected folders into the binding's entries: a name
// when the source's map gives that folder the name, else the folder.
func (im *lineImport) nameSkills() {
	e := importEntries{why: map[string]string{}}
	im.named = map[string]string{}
	src := im.srcName
	if im.plugin != nil && im.line.All && im.plugin.onlyDefault {
		// The plugin's skills folder, so that a skill the plugin adds there
		// comes with the next reviewed update.
		entry := src + ":" + catalog.EscapeMeta(path.Join(im.plugin.entry.Folder, "skills")) + "/*"
		e.skillDirs = []string{entry}
		for _, s := range im.selected {
			im.named[s.Dir] = entry
		}
		im.entries = e
		return
	}
	// gh installs the skills it finds now; the skills CLI's --all is every
	// skill, which the source's map gives as the source grows.
	if im.line.Installer == importline.Npx && im.line.All && im.line.Path == "" && im.skills.Failed() == "" && sameDirs(im.skills.Skills, im.selected) {
		e.skills = []string{src + ":*"}
		for _, s := range im.selected {
			im.named[s.Dir] = src + ":*"
		}
		im.entries = e
		return
	}
	if im.line.Installer == importline.Npx && im.line.All && im.line.Path != "" {
		if pattern, ok := dirsPattern(skillmap.CaseExact(im.snap), im.line.Path, im.selected); ok {
			entry := src + ":" + pattern
			e.skillDirs = []string{entry}
			for _, s := range im.selected {
				im.named[s.Dir] = entry
			}
			im.entries = e
			return
		}
	}
	for _, s := range im.selected {
		if sk := skillAt(im.skills, s.Dir); sk != nil {
			e.skills = append(e.skills, src+":"+sk.Name)
			im.named[s.Dir] = src + ":" + sk.Name
			continue
		}
		// The entry is a pattern: the folder's own glob characters are
		// literal.
		entry := src + ":" + catalog.EscapeMeta(s.Dir)
		e.skillDirs = append(e.skillDirs, entry)
		im.named[s.Dir] = entry
		e.why[s.Dir] = whyNoName(im.skills, s.Dir)
	}
	im.entries = e
}

// skillAt is the skill of map m whose folder is dir, nil when none is.
func skillAt(m *skillmap.Map, dir string) *skillmap.Skill {
	for i := range m.Skills {
		if m.Skills[i].Dir == dir {
			return &m.Skills[i]
		}
	}
	return nil
}

// whyNoName says why the map names no skill in dir.
func whyNoName(m *skillmap.Map, dir string) string {
	if f := m.Failed(); f != "" {
		return "the source offers no skill names: " + f
	}
	for _, d := range m.Diagnostics {
		if d.Dir == dir {
			return d.Message
		}
	}
	return "ctxtra's search of the source doesn't find it"
}

// sameDirs reports whether skills and selected are the same folders.
func sameDirs(skills []skillmap.Skill, selected []importline.Skill) bool {
	if len(skills) != len(selected) {
		return false
	}
	dirs := map[string]bool{}
	for _, s := range skills {
		dirs[s.Dir] = true
	}
	return !slices.ContainsFunc(selected, func(s importline.Skill) bool { return !dirs[s.Dir] })
}
