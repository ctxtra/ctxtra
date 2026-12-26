package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/ctxtra/ctxtra/internal/agent/registry"
	"github.com/ctxtra/ctxtra/internal/catalog"
	"github.com/ctxtra/ctxtra/internal/config"
	"github.com/ctxtra/ctxtra/internal/edit"
	"github.com/ctxtra/ctxtra/internal/fsutil"
	"github.com/ctxtra/ctxtra/internal/gitrepo"
	"github.com/ctxtra/ctxtra/internal/importline"
	"github.com/ctxtra/ctxtra/internal/lock"
	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/profile"
	"github.com/ctxtra/ctxtra/internal/resolve"
	"github.com/ctxtra/ctxtra/internal/skillmap"
	"github.com/ctxtra/ctxtra/internal/source"
	"github.com/ctxtra/ctxtra/internal/state"
	"github.com/ctxtra/ctxtra/internal/term"
	"github.com/ctxtra/ctxtra/internal/update"
	"github.com/ctxtra/ctxtra/internal/yamlx"
)

// importOpts are import's own options for a pasted line or a saved plan.
type importOpts struct {
	dryRun, json     bool
	bind, name, plan string
}

// importOwnFlags are import's options, which go before the line.
var importOwnFlags = []string{"dry-run", "bind", "name", "json", "plan"}

// bindChoices are the places --bind names, in the order the question
// offers them.
var bindChoices = []string{"repo", "dir", "everywhere", "profile", "none"}

// lineNote says what ctxtra does with a pasted line, on every run.
const lineNote = "ctxtra reads this line as a shortcut for a skill install. It runs nothing in it: it fetches the repository with git."

// lineImport is one run of ctxtra import with a pasted line.
type lineImport struct {
	*sources
	o       importOpts
	prompts bool
	words   []string
	line    *importline.Line

	repo    *source.Repo
	address string // the repository as the source writes it
	ref     config.Ref
	def     string // the default branch
	commit  string
	date    string
	// head is the commit of the branch or tag that a new source follows,
	// as fetched for the plan at started.
	head    string
	started time.Time

	srcName string
	reused  *config.Source // the source the import reuses; nil for a new one
	// accepted is the reused source's lock entry.
	accepted *lock.Entry
	env      *resolve.Env
	snap     *source.Snapshot
	skills   *skillmap.Map

	found, selected []importline.Skill
	// picked: the user picked the selected skills at the question.
	picked  bool
	entries importEntries
	// named are the selected skills' entries, by folder.
	named     map[string]string
	diags     []planDiag
	inventory map[string]source.Inventory

	// plugin is a plugin import's catalog lookup; nil for a pasted line.
	plugin *pluginImport
}

// importEntries are what a binding gets for the selected skills.
type importEntries struct {
	skills, skillDirs []string
	// why says, by folder, why a skill is bound by its folder.
	why map[string]string
}

func (e importEntries) all() []string { return slices.Concat(e.skills, e.skillDirs) }

// runImportLine is ctxtra import npx or gh: words is the line from npx or
// gh on.
func runImportLine(stdio IO, prompts bool, o importOpts, words []string) int {
	fmt.Fprintln(stdio.Err, lineNote)
	parse := importline.ParseNpx
	if words[0] == string(importline.Gh) {
		parse = importline.ParseGh
	}
	l, err := parse(words[1:], importOwnFlags)
	if err != nil {
		fmt.Fprintf(stdio.Err, "ctxtra import: %v\n", err)
		return 2
	}
	if o.json && !o.dryRun {
		fmt.Fprintln(stdio.Err, "ctxtra import: --json goes with --dry-run, or with --plan")
		return 2
	}
	if !prompts && !o.dryRun {
		fmt.Fprintf(stdio.Err, "ctxtra import: without a terminal, an import writes only a saved plan; nothing changed. "+
			"Plan with ctxtra import --dry-run %s …, then apply it with ctxtra import --plan ID --bind CHOICE\n", l.Installer)
		return 1
	}
	im := &lineImport{sources: newSources(stdio), o: o, prompts: prompts, words: words, line: l}
	return im.exit(im.run())
}

// exit reports err and returns the exit code: 2 for a line ctxtra doesn't
// read, 1 for another error.
func (im *lineImport) exit(err error) int {
	var r *importline.Refusal
	var x exitCode
	switch {
	case err == nil:
		return 0
	case errors.As(err, &r):
		fmt.Fprintf(im.Err, "ctxtra import: %v\n", err)
		return 2
	case errors.As(err, &x):
		return int(x)
	case im.o.json:
		writeJSON(im.Out, nil, []diagnostic{{Severity: "error", Message: err.Error()}})
		return 1
	}
	return im.fail("import", err)
}

func (im *lineImport) run() error {
	im.started = time.Now()
	var err error
	if im.env, err = im.load(); err != nil {
		return err
	}
	resolve := im.resolveVersion
	if im.plugin != nil {
		resolve = im.lookupPlugin
	}
	if err := resolve(); err != nil {
		return err
	}
	if err := im.chooseSource(); err != nil {
		return err
	}
	if err := im.fetch(); err != nil {
		return err
	}
	if err := im.selectSkills(); err != nil {
		return err
	}
	if im.selected == nil {
		if im.o.dryRun {
			im.showListing()
		}
		return nil
	}
	im.nameSkills()
	if err := im.collectInventory(); err != nil {
		return err
	}
	im.collectWarnings()
	p := im.makePlan()
	if im.o.dryRun {
		if err := p.save(); err != nil {
			return fmt.Errorf("can't save the plan: %w", err)
		}
		if im.o.json {
			writeJSON(im.Out, p.data(im.sourceYAML(p), im.choiceYAML(p)), p.diagnostics())
			return nil
		}
		im.showPlan(p)
		fmt.Fprintf(im.Out, "\nSaved as plan %s, until %s. To apply it where you are now: ctxtra import --plan %s --bind %s\n",
			p.ID, p.Expires.Local().Format("2006-01-02 15:04"), p.ID, strings.Join(choiceNames(p), "|"))
		fmt.Fprintln(im.Out, "nothing changed (--dry-run)")
		return nil
	}
	im.showPlan(p)
	c, err := im.choose(p)
	if err != nil || c == nil {
		return err
	}
	_, err = im.apply(p, c, false)
	return err
}

// open returns the repository at address, l's or its ssh address; a
// github.com address that ctxtra wrote from a shorthand asks for no
// credentials, so that ssh can be tried instead.
func open(l *importline.Line, address string) *source.Repo {
	r := source.Open(address)
	r.NoPrompt = address == l.Repo && l.GitHubSSH() != "" && strings.HasPrefix(address, "https://")
	return r
}

// reCredentials matches git's messages when a remote wants credentials it
// doesn't get: a private repository over https.
var reCredentials = regexp.MustCompile(`(?i)could not read (username|password)|authentication failed|terminal prompts disabled|repository .* not found|returned error: 40[13]`)

// connect reads the default branch of l's repository: over https, then
// over ssh for a github.com repository that needs credentials. address is
// the one that worked.
func (im *lineImport) connect(l *importline.Line) (repo *source.Repo, address, def string, err error) {
	address = l.Repo
	if err := source.CheckURL(address); err != nil {
		return nil, "", "", &importline.Refusal{Msg: err.Error()}
	}
	repo = open(l, address)
	def, err = repo.DefaultBranch(im.ctx)
	if err != nil && l.GitHubSSH() != "" && strings.HasPrefix(address, "https://") && reCredentials.MatchString(err.Error()) {
		ssh := l.GitHubSSH()
		r := open(l, ssh)
		d, sshErr := r.DefaultBranch(im.ctx)
		if sshErr != nil {
			return nil, "", "", fmt.Errorf("%v; over ssh too: %v", err, sshErr)
		}
		fmt.Fprintf(im.Err, "%s needs credentials over https; ssh works, so ctxtra uses %s\n", address, ssh)
		return r, ssh, d, nil
	}
	return repo, address, def, err
}

// resolveVersion reads the default branch and turns the line's version
// into what the source follows.
func (im *lineImport) resolveVersion() error {
	var err error
	if im.repo, im.address, im.def, err = im.connect(im.line); err != nil {
		return err
	}
	l := im.line
	switch {
	case l.Tree != nil:
		return im.resolveTree()
	case l.RefFrom == importline.At && importline.FullCommit.MatchString(l.Ref):
		im.ref = config.Ref{Kind: config.Rev, Name: l.Ref}
	case l.RefFrom == importline.At:
		im.ref = config.Ref{Kind: config.Tag, Name: l.Ref}
	case l.RefFrom == importline.Pin:
		return im.resolvePin()
	case l.RefFrom == importline.Fragment:
		branches, tags, err := im.repo.RemoteRefs(im.ctx)
		if err != nil {
			return err
		}
		ref, ok := refOf(l.Ref, branches, tags)
		if !ok {
			return fmt.Errorf("#%s is no branch, tag or full commit ID of %s", l.Ref, im.address)
		}
		im.ref = ref
	default:
		im.ref = config.Ref{Kind: config.Branch, Name: im.def}
	}
	return nil
}

// resolveTree splits the parts after /tree/ into the version and the path:
// the longest start that is a branch or tag, else the first part.
func (im *lineImport) resolveTree() error {
	branches, tags, err := im.repo.RemoteRefs(im.ctx)
	if err != nil {
		return err
	}
	parts := im.line.Tree
	for n := len(parts); n > 0; n-- {
		if ref, ok := refOf(strings.Join(parts[:n], "/"), branches, tags); ok && ref.Kind != config.Rev {
			im.ref, im.line.Path = ref, strings.Join(parts[n:], "/")
			return nil
		}
	}
	ref, ok := refOf(parts[0], branches, tags)
	if !ok {
		return fmt.Errorf("%s is no branch, tag or full commit ID of %s", parts[0], im.address)
	}
	im.ref, im.line.Path = ref, strings.Join(parts[1:], "/")
	return nil
}

// resolvePin turns gh's pin into the source's version, as gh resolves it: a
// qualified ref, else a branch, a tag, then a commit ID, also a short one. A
// tag stays a tag; a branch or a commit becomes the commit, since gh keeps a
// pinned skill where it is.
func (im *lineImport) resolvePin() error {
	pin := im.line.Ref
	branches, tags, err := im.repo.RemoteRefs(im.ctx)
	if err != nil {
		return err
	}
	tag, isTag := strings.CutPrefix(pin, "refs/tags/")
	branch, isBranch := strings.CutPrefix(pin, "refs/heads/")
	switch {
	case isTag && slices.Contains(tags, tag):
		im.ref = config.Ref{Kind: config.Tag, Name: tag}
		return nil
	case isBranch && slices.Contains(branches, branch):
	case isTag || isBranch:
		return fmt.Errorf("%s has no %s", im.address, pin)
	case slices.Contains(branches, pin):
		branch = pin
	case slices.Contains(tags, pin):
		im.ref = config.Ref{Kind: config.Tag, Name: pin}
		return nil
	case reHex.MatchString(pin):
		// gh asks for the commit only once no branch or tag has the pin's
		// name, in its own case.
		c, err := im.repo.ResolveCommitID(im.ctx, pin)
		if err != nil {
			return fmt.Errorf("%s is no branch, tag or commit of %s: %w", pin, im.address, err)
		}
		im.ref = config.Ref{Kind: config.Rev, Name: c}
		return nil
	default:
		return fmt.Errorf("%s is no branch, tag or commit of %s", pin, im.address)
	}
	// The remote's branch names are git's, wider than the ones a source can
	// follow: the pin needs only the commit.
	c, err := im.repo.BranchHead(im.ctx, branch)
	if err != nil {
		return err
	}
	im.ref = config.Ref{Kind: config.Rev, Name: c}
	return nil
}

// reHex is a commit ID, or the start of one, as gh takes it.
var reHex = regexp.MustCompile(`^[0-9a-fA-F]{4,40}$`)

// refOf is what name is in the remote: a branch, a tag, or a full commit ID.
func refOf(name string, branches, tags []string) (config.Ref, bool) {
	switch {
	case slices.Contains(branches, name):
		return config.Ref{Kind: config.Branch, Name: name}, true
	case slices.Contains(tags, name):
		return config.Ref{Kind: config.Tag, Name: name}, true
	case importline.FullCommit.MatchString(name):
		return config.Ref{Kind: config.Rev, Name: name}, true
	}
	return config.Ref{}, false
}

// chooseSource finds the source to reuse, one for the same repository and
// version without subdir, or names a new one.
func (im *lineImport) chooseSource() error {
	id := config.RepoID(im.address)
	for _, src := range im.env.Config.Sources {
		if src.Repo != "" && config.RepoID(src.Repo) == id && src.Ref == im.ref && config.CleanSubdir(src.Subdir) == "" {
			im.reused, im.srcName = src, src.Name
			return nil
		}
	}
	name := im.o.name
	if name == "" {
		name = importline.SourceName(id, im.ref, im.def)
	}
	where := " before " + string(im.line.Installer)
	if im.plugin != nil {
		where = ""
	}
	if err := config.CheckName(name); err != nil {
		return fmt.Errorf("%v; choose the source's name with --name%s", err, where)
	}
	if old := im.env.Config.Source(name); old != nil {
		return fmt.Errorf("the name %s is taken by the source for %s; choose another name with --name%s", name, describeEntry(old), where)
	}
	im.srcName = name
	return nil
}

// fetch gets the commit to plan with into the cache: the branch's or tag's
// commit for a new source, the accepted one for a reused source.
func (im *lineImport) fetch() error {
	var err error
	if im.reused != nil {
		e := im.env.Lock.Entry(im.reused.Name)
		if e == nil || !lock.Compare(e, im.reused).Same() {
			return fmt.Errorf("the source %s has no commit accepted for its address and version; review one with ctxtra source update %s, then import again", im.srcName, im.srcName)
		}
		im.repo, im.commit, im.accepted = source.Open(resolve.RemoteOf(im.reused)), e.Commit, e
		err = im.repo.FetchCommit(im.ctx, im.commit)
	} else if im.plugin != nil {
		im.commit, im.head, err = im.fetchPluginStart()
	} else {
		im.commit, err = fetchRef(im.ctx, im.repo, im.ref)
		im.head = im.commit
	}
	if err != nil {
		return err
	}
	if err := im.repo.Validate(im.ctx, im.commit); err != nil {
		return err
	}
	if im.snap, err = im.repo.Snapshot(im.ctx, im.commit, ""); err != nil {
		return err
	}
	im.date, _ = im.repo.CommitDate(im.ctx, im.commit)
	im.skills = skillmap.Search(skillmap.CaseExact(im.snap), skillmap.Options{})
	return nil
}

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

// sourceYAML is the new source's config text; "" for a reused source.
func (im *lineImport) sourceYAML(p *importPlan) string {
	if p.Reused {
		return ""
	}
	return yamlText(&yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{yamlx.Text(p.Source), p.sourceNode()}})
}

// choiceYAML is the binding each choice writes, as config text.
func (im *lineImport) choiceYAML(p *importPlan) map[string]string {
	out := map[string]string{}
	for _, c := range p.Choices {
		if c.Binding == "" || c.AlreadyAdded {
			continue
		}
		b := c.binding(p.entries())
		if c.Extend {
			b = newBinding{Skills: append(slices.Clone(c.HeldSkills), p.SkillsKey...), SkillDirs: append(slices.Clone(c.HeldDirs), p.DirsKey...)}
		}
		n := b.node()
		n.Content = append([]*yaml.Node{yamlx.Text("name"), yamlx.Text(c.Binding)}, n.Content...)
		out[c.Choice] = yamlText(&yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{n}})
	}
	return out
}

func yamlText(n *yaml.Node) string {
	text, err := yamlx.Encode(n)
	if err != nil {
		return ""
	}
	return string(text)
}

// showPlan prints the plan: the repository, the version, the source, the
// skills and their files, the warnings, and the config it writes.
func (im *lineImport) showPlan(p *importPlan) {
	w := im.Out
	version := "commit " + source.Short(p.Commit)
	if p.Date != "" {
		version += " of " + p.Date
	}
	if p.Catalog != nil {
		p.Catalog.show(w)
	}
	fmt.Fprintf(w, "Repository: %s\n", source.Sanitize(p.Repository))
	fmt.Fprintf(w, "Version:    %s\n", version)
	fmt.Fprintf(w, "Follows:    %s\n", p.follows())
	if p.Catalog != nil {
		for _, n := range p.Catalog.Notes {
			fmt.Fprintf(w, "            %s\n", n)
		}
	}
	if p.Reused {
		fmt.Fprintf(w, "Source:     %s, added already; the plan uses its accepted commit, and nothing changes in it\n", p.Source)
	} else {
		fmt.Fprintf(w, "Source:     %s, new\n", p.Source)
	}
	fmt.Fprintf(w, "\nSkills (%d):\n", len(p.Skills))
	listAll := im.o.dryRun || len(p.Skills) == 1 || p.Line == nil
	for _, s := range p.Skills {
		fmt.Fprintf(w, "  %s  in %s  (%s)\n", source.Sanitize(s.Name), source.Sanitize(s.Dir), term.Plural(len(s.Files), "file"))
		if s.Why != "" {
			fmt.Fprintf(w, "    bound by its folder: %s\n", source.Sanitize(s.Why))
		}
		if listAll {
			for _, f := range s.Files {
				fmt.Fprintf(w, "    %s\n", source.Sanitize(f))
			}
		}
	}
	if !listAll {
		fmt.Fprintf(w, "To list every file: %s\n", p.again())
	}
	var warnings []string
	for _, d := range p.Diags {
		if d.Severity == "warning" {
			warnings = append(warnings, d.terminal())
		}
	}
	if len(warnings) > 0 {
		fmt.Fprintln(w, "\nWarnings:")
		for _, x := range warnings {
			fmt.Fprintf(w, "  %s\n", x)
		}
	}
	var writesBinding []string
	for _, c := range p.Choices {
		if c.AlreadyAdded {
			fmt.Fprintf(w, "\n%s: already added in binding %s\n", c.Label, c.Binding)
		} else if c.Binding != "" {
			writesBinding = append(writesBinding, c.Choice)
		}
	}
	if p.Reused && len(writesBinding) == 0 {
		return
	}
	fmt.Fprintln(w, "\nConfig it writes:")
	if !p.Reused {
		printYAML(w, "sources", p.sourceNode(), p.Source)
	}
	if len(writesBinding) > 0 {
		b := newBinding{Skills: p.SkillsKey, SkillDirs: p.DirsKey}
		fmt.Fprintf(w, "  a binding with these skills, for the place you choose (%s):\n", strings.Join(writesBinding, ", "))
		printYAML(w, "", b.node(), "")
	}
}

// printYAML prints n indented, under key and name when they are given.
func printYAML(w io.Writer, key string, n *yaml.Node, name string) {
	if name != "" {
		n = &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{yamlx.Text(name), n}}
	}
	if key != "" {
		n = &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{yamlx.Text(key), n}}
	}
	for l := range strings.Lines(yamlText(n)) {
		fmt.Fprint(w, "    "+l)
	}
}

// sourceNode is the new source's entry in the config.
func (p *importPlan) sourceNode() *yaml.Node {
	return node([2]string{"repo", p.Repository}, [2]string{string(p.Ref.Kind), p.Ref.Name})
}

// reShellPlain are the words a shell reads as they are.
var reShellPlain = regexp.MustCompile(`^[A-Za-z0-9@%+=:,./_-]+$`)

// shellLine is words as a line to paste into a shell.
func shellLine(words []string) string {
	q := make([]string, len(words))
	for i, w := range words {
		if reShellPlain.MatchString(w) {
			q[i] = w
		} else {
			q[i] = "'" + strings.ReplaceAll(w, "'", `'\''`) + "'"
		}
	}
	return source.Sanitize(strings.Join(q, " "))
}

// choose asks where the skills apply, or takes --bind and asks for a yes.
// It returns nil when nothing is to be written.
func (im *lineImport) choose(p *importPlan) (*planChoice, error) {
	if im.o.bind != "" {
		c := p.choice(im.o.bind)
		if c == nil {
			return nil, exitCode(im.failBind(p))
		}
		ok, err := im.ask(fmt.Sprintf("Import for %s? [y/N] ", lowerFirst(c.Label)))
		if err != nil || !ok {
			if err == nil {
				fmt.Fprintln(im.Out, "nothing changed")
			}
			return nil, err
		}
		return c, nil
	}
	term.Fprintf(im.Err, term.Bold, "Where should these skills apply?\n")
	for i, c := range p.Choices {
		fmt.Fprintf(im.Err, "  %d) %s\n", i+1, c.Label)
	}
	term.Fprintf(im.Err, term.Bold, "Choose 1-%d, or Enter to cancel: ", len(p.Choices))
	answer, err := im.in.ReadString('\n')
	if err != nil {
		fmt.Fprintln(im.Err)
		return nil, errors.New("no answer; nothing changed")
	}
	answer = strings.TrimSpace(answer)
	if answer == "" {
		fmt.Fprintln(im.Out, "nothing changed")
		return nil, nil
	}
	n, err := strconv.Atoi(answer)
	if err != nil || n < 1 || n > len(p.Choices) {
		return nil, fmt.Errorf("%q is not a number from 1 to %d; nothing changed", answer, len(p.Choices))
	}
	return &p.Choices[n-1], nil
}

func lowerFirst(s string) string { return strings.ToLower(s[:1]) + s[1:] }

// whyNotOffered says why a folder doesn't offer the place --bind names.
var whyNotOffered = map[string]string{
	"repo":    "this folder is in no git repository with a remote",
	"dir":     "this folder is your home folder",
	"profile": "it needs exactly one active profile",
}

// failBind says that --bind names a place this folder doesn't offer.
func (im *lineImport) failBind(p *importPlan) int {
	fmt.Fprintf(im.Err, "ctxtra import: --bind %s isn't offered here: %s; the choices here are %s; nothing changed\n",
		im.o.bind, whyNotOffered[im.o.bind], strings.Join(choiceNames(p), ", "))
	return 2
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

// errUnchanged ends a transaction that has nothing to write.
var errUnchanged = errors.New("nothing to write")

// staleError is a plan that no longer holds: the config, the lock or the
// cache changed since it was made.
type staleError struct{ reason string }

func (e *staleError) Error() string { return e.reason }

func stale(format string, a ...any) error { return &staleError{fmt.Sprintf(format, a...)} }

// apply writes the plan's source, its accepted commit and the binding of
// choice c, exactly as planned. It checks the plan against the config as
// the transaction reads it: what changed since the plan was made fails.
func (im *lineImport) apply(p *importPlan, c *planChoice, saved bool) (applyData, error) {
	res := applyData{Plan: p.ID, Source: appliedSrc{Name: p.Source, Commit: p.Commit}}
	err := im.write0(p, c, &res)
	var st *staleError
	switch {
	case errors.As(err, &st) && saved:
		return res, fmt.Errorf("the plan no longer holds: %s; nothing changed. Plan again: %s", st.reason, p.again())
	case errors.As(err, &st):
		return res, fmt.Errorf("%s while you answered; nothing changed: import again", st.reason)
	case err != nil:
		return res, err
	}
	if im.o.json {
		return res, nil
	}
	place := lowerFirst(c.Label)
	switch {
	case res.Unchanged && res.Binding != nil:
		fmt.Fprintf(im.Out, "already added: the binding %s has these skills for %s; nothing changed\n", res.Binding.Name, place)
		return res, nil
	case res.Unchanged:
		fmt.Fprintf(im.Out, "the source %s is added already; nothing changed\n", p.Source)
		return res, nil
	}
	if res.Source.Added {
		fmt.Fprintf(im.Out, "added source %s: %s\n", p.Source, keepsNote(p.Ref, p.Source))
	}
	all := strings.Join(p.entries().all(), ", ")
	switch {
	case res.Binding == nil:
		fmt.Fprintf(im.Out, "no binding: bind its skills later, for example: ctxtra binding add NAME --skill %s\n", p.entries().all()[0])
	case res.appended:
		fmt.Fprintf(im.Out, "added %s to the binding %s, for every session\n", all, res.Binding.Name)
	case !res.Binding.Added:
		fmt.Fprintf(im.Out, "the binding %s has these skills for %s already\n", res.Binding.Name, place)
	default:
		fmt.Fprintf(im.Out, "added binding %s: %s, for %s\n", res.Binding.Name, all, place)
	}
	im.showOthers(p)
	if c.Choice != "none" {
		fmt.Fprintln(im.Out, "new sessions get it; a running session keeps what it got at its start")
	}
	return res, nil
}

// write0 is apply's write: the config and the lock in one transaction,
// with the store written once the plan's checks pass.
func (im *lineImport) write0(p *importPlan, c *planChoice, res *applyData) error {
	repo := source.Open(p.Fetch)
	if !repo.HasCommit(im.ctx, p.Commit) {
		return stale("the commit %s is no longer in ctxtra's cache", source.Short(p.Commit))
	}
	// The files reach the store before the lock names them, and before a
	// binding uses them: a reused source's may be missing on this machine.
	// The store keys them by the lock's address, which may be another
	// spelling of the config's.
	materialize := func() error {
		_, err := repo.MaterializeAs(im.ctx, p.Commit, "", p.Stored)
		return err
	}
	commit := func(write func() error) error {
		if err := materialize(); err != nil {
			return err
		}
		return write()
	}
	entries := p.entries()
	run := im.writeCommit
	if im.o.json {
		// The result is one JSON object: no note that the config was
		// created.
		run = im.files.RunCommit
	}
	err := run(func(tx *edit.Tx) error {
		cfg := config.Parse(tx.Config.Bytes(), config.Options{Agents: registry.Names()})
		reused, err := p.checkSource(cfg, tx.LockEntry(p.Source))
		if err != nil {
			return err
		}
		var has string
		if bindings := c.matchingBindings(cfg); len(bindings) > 0 {
			snap, err := repo.Snapshot(im.ctx, p.Commit, "")
			if err != nil {
				return err
			}
			fsys := skillmap.CaseExact(snap)
			folders := sourceFolders{fsys: fsys, m: skillmap.Search(fsys, skillmap.Options{}), src: p.Source}
			has = folders.coveringBinding(bindings, p.skillFolders())
		}
		if c.AlreadyAdded && has == "" {
			return stale("the binding %s no longer has these skills for %s", c.Binding, lowerFirst(c.Label))
		}
		if has != "" {
			res.Binding = &appliedBind{Name: has}
		}
		if reused && (c.Choice == "none" || has != "") {
			res.Unchanged = true
			return errUnchanged
		}
		if !reused {
			if _, err := tx.Config.Add(config.Sources, p.Source, p.sourceNode(), config.Place{}); err != nil {
				return err
			}
			tx.SetLockEntry(&lock.Entry{Name: p.Source, Repo: p.Repository, Ref: p.Ref, Commit: p.Commit})
			res.Source.Added = true
		}
		if c.Choice == "none" || has != "" {
			return nil
		}
		if c.Extend {
			b := findBinding(cfg, c.Binding)
			if b == nil || !extendable(b, p.Source) {
				return stale("the binding %s is no longer a binding for everywhere of the source", c.Binding)
			}
			for _, e := range entries.skills {
				if _, err := tx.Config.AppendTo(config.Bindings, c.Binding, "skills", e); err != nil {
					return err
				}
			}
			for _, e := range entries.skillDirs {
				if _, err := tx.Config.AppendTo(config.Bindings, c.Binding, "skill-dirs", e); err != nil {
					return err
				}
			}
			res.Binding, res.appended = &appliedBind{Name: c.Binding}, true
			return nil
		}
		if findBinding(cfg, c.Binding) != nil {
			return stale("a binding named %s was added", c.Binding)
		}
		if _, err := tx.Config.Add(config.Bindings, c.Binding, c.binding(entries).node(), config.Place{}); err != nil {
			return err
		}
		res.Binding = &appliedBind{Name: c.Binding, Added: true}
		return nil
	}, commit)
	if errors.Is(err, errUnchanged) {
		// The source is in the config as planned; its files may still be
		// missing from the store on this machine.
		return materialize()
	}
	if err == nil && res.Source.Added && p.Head != "" {
		// The plan's fetch is the new source's first update check: what
		// it found, when it ran. A head ahead of the planned commit is
		// reported now; a later one, by the next check.
		im.record(&config.Source{Name: p.Source, Repo: p.Repository, Ref: p.Ref}, func(e *state.Source) {
			if update.Record(&e.Check, p.Fetched, nil) {
				e.LastCheck, e.Head, e.Unchanged = p.Fetched, p.Head, ""
			}
		})
	}
	return err
}

// checkSource checks that the plan's source is as planned, and reports
// whether it is in the config already: a reused one with the same accepted
// commit, or a new name still free with no source for the repository and
// version added since. A new source that the plan itself added, as an
// earlier apply of it did, counts as reused.
func (p *importPlan) checkSource(cfg *config.Config, e *lock.Entry) (bool, error) {
	src := cfg.Source(p.Source)
	repo, stored := p.ReusedRepo, p.Stored
	if !p.Reused {
		repo = p.Repository
	}
	same := src != nil && !src.Broken() && src.Dir == "" && src.Repo == repo && src.Ref == p.Ref && config.CleanSubdir(src.Subdir) == "" &&
		e != nil && e.Commit == p.Commit && resolve.RemoteOf(&config.Source{Repo: e.Repo}) == stored && lock.Compare(e, src).Same()
	switch {
	case same:
		return true, nil
	case p.Reused:
		return false, stale("the source %s changed", p.Source)
	case src != nil:
		return false, stale("a source named %s was added", p.Source)
	}
	id := config.RepoID(p.Repository)
	for _, s := range cfg.Sources {
		if s.Repo != "" && config.RepoID(s.Repo) == id && s.Ref == p.Ref && config.CleanSubdir(s.Subdir) == "" {
			return false, stale("the source %s for this repository and version was added", s.Name)
		}
	}
	return false, nil
}

func findBinding(cfg *config.Config, name string) *config.Binding {
	for _, b := range cfg.Bindings {
		if b.Name == name {
			return b
		}
	}
	return nil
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

// maxOthersListed is how many of the source's other skills the closing
// hint names; past it, it gives their count.
const maxOthersListed = 10

// showOthers says which other skills of the source are there to bind.
func (im *lineImport) showOthers(p *importPlan) {
	if p.AllNamed {
		return
	}
	var others []string
	for _, n := range p.MoreNames {
		others = append(others, source.Sanitize(n))
	}
	switch {
	case len(others) == 0:
		return
	case len(others) > maxOthersListed:
		fmt.Fprintf(im.Out, "the source has %s more; ctxtra source skills %s lists them\n", term.Plural(len(others), "skill"), p.Source)
	default:
		fmt.Fprintf(im.Out, "the source's other skills, not bound: %s\n", strings.Join(others, ", "))
	}
	fmt.Fprintf(im.Out, "to bind one: ctxtra binding add NAME --skill %s:%s\n", p.Source, others[0])
}

// runImportPlan is ctxtra import --plan ID --bind CHOICE: it applies a plan
// that --dry-run saved, where the plan was made, without a question.
func runImportPlan(stdio IO, o importOpts) int {
	im := &lineImport{sources: newSources(stdio), o: o}
	p, err := loadPlan(o.plan)
	if err != nil {
		return im.exit(err)
	}
	if o.bind == "" {
		fmt.Fprintf(stdio.Err, "ctxtra import: --plan needs --bind: one of %s\n", strings.Join(choiceNames(p), ", "))
		return 2
	}
	c := p.choice(o.bind)
	if c == nil {
		return im.exit(fmt.Errorf("plan %s offers no --bind %s; it offers %s", p.ID, o.bind, strings.Join(choiceNames(p), ", ")))
	}
	im.srcName = p.Source
	if err := im.samePlace(p, c); err != nil {
		return im.exit(err)
	}
	res, err := im.apply(p, c, true)
	if err != nil {
		return im.exit(err)
	}
	if o.json {
		writeJSON(im.Out, res, nil)
	}
	return 0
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
