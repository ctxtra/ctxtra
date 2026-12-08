package cli

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"

	"github.com/ctxtra/ctxtra/internal/config"
	"github.com/ctxtra/ctxtra/internal/importline"
	"github.com/ctxtra/ctxtra/internal/skillmap"
	"github.com/ctxtra/ctxtra/internal/source"
)

// pluginImport is what a plugin import reads from the plugin's catalog.
type pluginImport struct {
	name    string
	catalog *importline.Line // the catalog's repository and ref
	entry   *importline.PluginEntry
	cat     planCatalog
	// start is the commit a new source starts at, "" for its branch's tip;
	// startFrom says where it comes from, for the plan. tip is the branch's
	// commit when the lookup has it.
	start, startFrom, tip string
	// onlyDefault: the plugin's skills are exactly its skills/*.
	onlyDefault bool
}

// planCatalog is what a plan records of a plugin's catalog.
type planCatalog struct {
	Repository string `json:"repository"`
	// Ref is the branch or tag the line names after #; "" for the default
	// branch.
	Ref    string `json:"ref"`
	Commit string `json:"commit"`
	File   string `json:"file"`
	Plugin string `json:"plugin"`
	// RenamedFrom is the name the line gave, when the catalog renamed it.
	RenamedFrom string `json:"renamed_from"`
	Folder      string `json:"folder"`
	// Parts are the plugin's parts that aren't skills.
	Parts []string `json:"parts"`
	// Follows says why the source follows its branch; Notes where it
	// starts.
	Follows string   `json:"follows"`
	Notes   []string `json:"notes"`
}

// catalogData is a plugin's catalog in --dry-run --json.
type catalogData struct {
	Repository  string `json:"repository"`
	Ref         string `json:"ref"`
	Commit      string `json:"commit"`
	File        string `json:"file"`
	Plugin      string `json:"plugin"`
	RenamedFrom string `json:"renamed_from"`
	Folder      string `json:"folder"`
}

// show prints the plugin's part of the terminal plan.
func (c *planCatalog) show(w io.Writer) {
	name := source.Sanitize(c.Plugin)
	if c.RenamedFrom != "" {
		name += ", renamed from " + source.Sanitize(c.RenamedFrom) + " in the catalog"
	}
	at := "commit " + source.Short(c.Commit)
	if c.Ref != "" {
		at += " of " + source.Sanitize(c.Ref)
	}
	fmt.Fprintf(w, "Plugin:     %s\n", name)
	fmt.Fprintf(w, "Catalog:    %s in %s, at %s; ctxtra reads it only now\n", c.File, source.Sanitize(c.Repository), at)
	fmt.Fprintf(w, "Folder:     %s\n", source.Sanitize(c.Folder))
	if len(c.Parts) > 0 {
		fmt.Fprintf(w, "Not added:  its %s: ctxtra imports only a plugin's skills\n", strings.Join(c.Parts, ", "))
	}
}

// runImportPlugin is ctxtra import plugin NAME@CATALOG: it reads the
// catalog once to find the plugin's repository, folder and commit, and
// imports the plugin's skills from there as a pasted line does.
func runImportPlugin(stdio IO, prompts bool, o importOpts, spec string, skills []string, all bool) int {
	name, cat, err := importline.ParsePlugin(spec)
	switch {
	case err != nil:
		fmt.Fprintf(stdio.Err, "ctxtra import plugin: %v\n", err)
		return 2
	case all && len(skills) > 0:
		fmt.Fprintln(stdio.Err, "ctxtra import plugin: --all or --skill, not both")
		return 2
	case o.json && !o.dryRun:
		fmt.Fprintln(stdio.Err, "ctxtra import plugin: --json goes with --dry-run")
		return 2
	case !prompts && !o.dryRun:
		fmt.Fprintf(stdio.Err, "ctxtra import plugin: without a terminal, an import writes only a saved plan; nothing changed. "+
			"Plan with ctxtra import plugin %s --dry-run, then apply it with ctxtra import --plan ID --bind CHOICE\n", shellLine([]string{spec}))
		return 1
	}
	words := []string{"plugin", spec}
	for _, s := range skills {
		words = append(words, "--skill", s)
	}
	if all {
		words = append(words, "--all")
	}
	l := &importline.Line{Installer: importline.Plugin, Skills: skills, All: all}
	im := &lineImport{sources: newSources(stdio), o: o, prompts: prompts, words: words, line: l,
		plugin: &pluginImport{name: name, catalog: cat}}
	return im.exit(im.run())
}

// lookupPlugin reads the catalog at its ref and finds the plugin's entry:
// the repository, folder and version of the plugin's source, and the commit
// a new source starts at.
func (im *lineImport) lookupPlugin() error {
	pl := im.plugin
	catRepo, catAddr, catDef, err := im.connect(pl.catalog)
	if err != nil {
		return err
	}
	pl.cat = planCatalog{Repository: catAddr, Plugin: pl.name}
	catRef := config.Ref{Kind: config.Branch, Name: catDef}
	if pl.catalog.Ref != "" {
		branches, tags, err := catRepo.RemoteRefs(im.ctx)
		if err != nil {
			return err
		}
		ref, ok := refOf(pl.catalog.Ref, branches, tags)
		if !ok {
			return fmt.Errorf("#%s is no branch, tag or full commit ID of %s", source.Sanitize(pl.catalog.Ref), catAddr)
		}
		catRef, pl.cat.Ref = ref, pl.catalog.Ref
	}
	commit, err := fetchRef(im.ctx, catRepo, catRef)
	if err != nil {
		return err
	}
	if err := catRepo.Validate(im.ctx, commit); err != nil {
		return err
	}
	snap, err := catRepo.Snapshot(im.ctx, commit, "")
	if err != nil {
		return err
	}
	pl.cat.Commit = commit
	e, err := importline.FindPlugin(skillmap.CaseExact(snap), pl.name)
	var nf *importline.NotFoundError
	switch {
	case errors.As(err, &nf):
		names := im.foundNames(nf.Found[:min(len(nf.Found), maxOthersListed)])
		if len(nf.Found) > maxOthersListed {
			names += fmt.Sprintf(" and %d more", len(nf.Found)-maxOthersListed)
		}
		return fmt.Errorf("the catalog of %s lists no plugin %s; it lists %s", catAddr, source.Sanitize(pl.name), names)
	case err != nil:
		return fmt.Errorf("the catalog of %s: %s", catAddr, source.Sanitize(err.Error()))
	}
	e.SelfReference(catAddr)
	pl.entry = e
	pl.cat.File, pl.cat.Folder = e.File, e.Folder
	if e.Asked != "" {
		pl.cat.Plugin, pl.cat.RenamedFrom = e.Name, e.Asked
	}
	if e.Repo == "" {
		return im.inCatalog(catRepo, catAddr, catDef, catRef, commit)
	}
	im.line.Repo, im.line.GitHub = e.Repo, e.GitHub
	if im.repo, im.address, im.def, err = im.connect(im.line); err != nil {
		return err
	}
	im.ref = config.Ref{Kind: config.Branch, Name: im.def}
	pl.cat.Follows = "the default branch of the plugin's repository"
	if e.Ref != "" {
		if err := im.entryRef(); err != nil {
			return err
		}
	}
	if e.Sha != "" {
		pl.start, pl.startFrom = e.Sha, "the commit the catalog pins"
	}
	return nil
}

// inCatalog makes the catalog's repository the plugin's source: it starts
// at the catalog's commit, and follows the catalog's branch.
func (im *lineImport) inCatalog(repo *source.Repo, address, def string, ref config.Ref, commit string) error {
	pl := im.plugin
	im.line.Repo, im.line.GitHub = pl.catalog.Repo, pl.catalog.GitHub
	im.repo, im.address, im.def = repo, address, def
	pl.start, pl.startFrom = commit, "the catalog's commit"
	switch {
	case ref.Kind == config.Branch && ref.Name == def:
		im.ref, pl.tip = ref, commit
		pl.cat.Follows = "the default branch of the catalog's repository"
	case ref.Kind == config.Branch:
		im.ref, pl.tip = ref, commit
		pl.cat.Follows = "the catalog's branch"
	default:
		im.ref = config.Ref{Kind: config.Branch, Name: def}
		pl.cat.Follows = "the default branch of the catalog's repository"
		pl.cat.Notes = append(pl.cat.Notes, fmt.Sprintf("The line reads the catalog at %s; the source starts there and follows the default branch.", source.Sanitize(ref.Name)))
	}
	return nil
}

// entryRef turns the entry's ref into what the source follows: a branch is
// followed; a tag or a commit is where the source starts, when the entry
// pins no commit, and the source follows the default branch.
func (im *lineImport) entryRef() error {
	pl := im.plugin
	e := pl.entry
	branches, tags, err := im.repo.RemoteRefs(im.ctx)
	if err != nil {
		return err
	}
	ref, ok := refOf(e.Ref, branches, tags)
	switch {
	case ok && ref.Kind == config.Branch:
		im.ref = ref
		if ref.Name != im.def {
			pl.cat.Follows = "the branch the catalog's entry names"
		}
	case ok && ref.Kind == config.Tag:
		pl.cat.Notes = append(pl.cat.Notes, fmt.Sprintf("The catalog's entry names the tag %s: the source starts there and follows the default branch.", source.Sanitize(e.Ref)))
		if e.Sha == "" {
			c, err := im.repo.FetchTag(im.ctx, e.Ref)
			if err != nil {
				return err
			}
			pl.start, pl.startFrom = c, "the tag "+e.Ref
		}
	case ok:
		if e.Sha == "" {
			pl.start, pl.startFrom = ref.Name, "the commit the catalog names"
		}
	case e.Sha == "":
		return fmt.Errorf("the catalog's entry for %s names %s, which is no branch, tag or full commit ID of %s", source.Sanitize(e.Name), source.Sanitize(e.Ref), im.address)
	default:
		pl.cat.Notes = append(pl.cat.Notes, fmt.Sprintf("The catalog's entry names %s, which %s doesn't have: the source follows the default branch.", source.Sanitize(e.Ref), im.address))
	}
	return nil
}

// fetchPluginStart fetches the commit a new source of the plugin starts
// at, and the branch's tip to say how the two relate.
func (im *lineImport) fetchPluginStart() (start, tip string, err error) {
	pl := im.plugin
	tip = pl.tip
	if tip == "" {
		if tip, err = fetchRef(im.ctx, im.repo, im.ref); err != nil {
			return "", "", err
		}
	}
	if pl.start == "" || pl.start == tip {
		return tip, tip, nil
	}
	if err := im.repo.FetchCommit(im.ctx, pl.start); err != nil {
		return "", "", fmt.Errorf("%s: %w", pl.startFrom, err)
	}
	from, branch := pl.startFrom+" "+source.Short(pl.start), source.Sanitize(im.ref.Name)
	if im.repo.IsAncestor(im.ctx, pl.start, tip) {
		pl.cat.Notes = append(pl.cat.Notes, fmt.Sprintf("It starts at %s; %s is ahead, at %s: ctxtra source update reviews the rest.", from, branch, source.Short(tip)))
	} else {
		pl.cat.Notes = append(pl.cat.Notes, fmt.Sprintf("It starts at %s, which isn't on %s (at %s): ctxtra source update reviews %s and warns that it doesn't continue this commit.",
			from, branch, source.Short(tip), branch))
	}
	return pl.start, tip, nil
}

// selectPlugin finds the plugin's skills at the planned commit, and the
// ones --skill or --all select; in a terminal it asks which ones when the
// line names none and there are several.
func (im *lineImport) selectPlugin() error {
	pl := im.plugin
	e := pl.entry
	fsys := skillmap.CaseExact(im.snap)
	if im.reused != nil {
		// Where a new source would start doesn't matter.
		pl.cat.Notes = nil
		if pl.start != "" && pl.start != im.commit {
			pl.cat.Notes = append(pl.cat.Notes, fmt.Sprintf("The source %s is added already: the plan uses its accepted commit, not %s %s.",
				im.srcName, pl.startFrom, source.Short(pl.start)))
		}
	}
	if fi, err := fs.Stat(fsys, e.Folder); err != nil || !fi.IsDir() {
		return im.notAtCommit(fmt.Sprintf("the plugin's folder %s", source.Sanitize(e.Folder)))
	}
	dirs, onlyDefault := importline.PluginSkills(fsys, e)
	pl.onlyDefault = onlyDefault
	pl.cat.Parts = importline.PluginParts(fsys, e)
	if len(dirs) == 0 {
		has := "nothing else"
		if len(pl.cat.Parts) > 0 {
			has = strings.Join(pl.cat.Parts, ", ")
		}
		return fmt.Errorf("the plugin %s has no skills (it has %s): ctxtra imports only a plugin's skills; nothing changed", source.Sanitize(e.Name), has)
	}
	for _, d := range dirs {
		im.found = append(im.found, importline.PluginSkill(fsys, d))
	}
	switch {
	case im.line.All:
		im.selected = im.found
	case len(im.line.Skills) > 0:
		in := map[string]bool{}
		for _, want := range im.line.Skills {
			m := importline.MatchPlugin(im.found, want)
			if len(m) == 0 && im.reused != nil {
				return im.notAtCommit(source.Sanitize(want))
			}
			if len(m) == 0 {
				return fmt.Errorf("the plugin %s has no skill %s; its skills: %s", source.Sanitize(e.Name), source.Sanitize(want), im.foundNames(im.found))
			}
			for _, s := range m {
				in[s.Dir] = true
			}
		}
		for _, s := range im.found {
			if in[s.Dir] {
				im.selected = append(im.selected, s)
			}
		}
	case len(im.found) == 1:
		im.selected = im.found
	case !im.o.dryRun:
		return im.pick()
	}
	return nil
}

// notAtCommit says that what of the plugin isn't at the planned commit: a
// reused source's accepted commit, or the commit the new source starts at.
func (im *lineImport) notAtCommit(what string) error {
	if im.reused != nil {
		return fmt.Errorf("%s isn't at the accepted commit %s of the source %s; to review newer commits, run ctxtra source update %s, then import again",
			what, source.Short(im.commit), im.srcName, im.srcName)
	}
	return fmt.Errorf("%s isn't in %s at %s", what, im.address, source.Short(im.commit))
}

// pluginWarnings are the plan's notes about the plugin: the parts it
// doesn't add, where the source starts, and skills that name the plugin's
// folder, which no session sets.
func (im *lineImport) pluginWarnings() {
	pl := im.plugin
	if len(pl.cat.Parts) > 0 {
		im.diags = append(im.diags, planDiag{Severity: "notice", Code: "plugin_parts_left_out",
			Message: fmt.Sprintf("the plugin's %s are not added: ctxtra imports only its skills", strings.Join(pl.cat.Parts, ", "))})
	}
	for _, n := range pl.cat.Notes {
		im.diags = append(im.diags, planDiag{Severity: "notice", Code: "plugin_start", Message: n})
	}
	for _, s := range im.selected {
		for _, f := range im.inventory[s.Dir].Files {
			data, ok := read(im.snap, f)
			if ok && (strings.Contains(string(data), "${CLAUDE_PLUGIN_ROOT}") || strings.Contains(string(data), "${PLUGIN_ROOT}")) {
				im.diags = append(im.diags, planDiag{Severity: "warning", Code: "plugin_root",
					Message: fmt.Sprintf("%s: %s names the plugin's folder (${CLAUDE_PLUGIN_ROOT}), which ctxtra doesn't set: the skill may not work", source.Sanitize(s.Name), source.Sanitize(f))})
				break
			}
		}
	}
}
