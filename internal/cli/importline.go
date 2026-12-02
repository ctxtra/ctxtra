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

	"github.com/bmatcuk/doublestar/v4"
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
	"github.com/ctxtra/ctxtra/internal/term"
	"github.com/ctxtra/ctxtra/internal/yamlx"
)

// importOpts are import's own options for a pasted line.
type importOpts struct {
	dryRun     bool
	bind, name string
}

// importOwnFlags are import's options, which go before the line.
var importOwnFlags = []string{"dry-run", "bind", "name"}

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

	srcName string
	reused  *config.Source // the source the import reuses; nil for a new one
	// accepted is the reused source's lock entry.
	accepted *lock.Entry
	env      *resolve.Env
	snap     *source.Snapshot
	skills   *skillmap.Map

	found, selected []importline.Skill
	entries         importEntries
	warnings        []string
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
	if o.bind != "" && !slices.Contains(bindChoices, o.bind) {
		fmt.Fprintf(stdio.Err, "ctxtra import: --bind %s: the choices are %s\n", o.bind, strings.Join(bindChoices, ", "))
		return 2
	}
	if !prompts && !o.dryRun {
		fmt.Fprintf(stdio.Err, "ctxtra import: an import asks where the skills apply, and needs a terminal; nothing changed. "+
			"To see the plan without one, put --dry-run before %s\n", l.Installer)
		return 1
	}
	im := &lineImport{sources: newSources(stdio), o: o, prompts: prompts, words: words, line: l}
	if err := im.run(); err != nil {
		var r *importline.Refusal
		if errors.As(err, &r) {
			fmt.Fprintf(stdio.Err, "ctxtra import: %v\n", err)
			return 2
		}
		var x exitCode
		if errors.As(err, &x) {
			return int(x)
		}
		return im.fail("import", err)
	}
	return 0
}

func (im *lineImport) run() error {
	var err error
	if im.env, err = im.load(); err != nil {
		return err
	}
	if err := im.resolveVersion(); err != nil {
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
		return nil
	}
	im.nameSkills()
	im.collectWarnings()
	places := im.places()
	im.showPlan(places)
	if im.o.dryRun {
		fmt.Fprintln(im.Out, "nothing changed (--dry-run)")
		return nil
	}
	p, err := im.choose(places)
	if err != nil || p == nil {
		return err
	}
	return im.apply(p)
}

// open returns the repository at address; a github.com address that ctxtra
// wrote from a shorthand asks for no credentials, so that ssh can be tried
// instead.
func (im *lineImport) open(address string) *source.Repo {
	r := source.Open(address)
	r.NoPrompt = address == im.line.Repo && im.line.GitHubSSH() != "" && strings.HasPrefix(address, "https://")
	return r
}

// reCredentials matches git's messages when a remote wants credentials it
// doesn't get: a private repository over https.
var reCredentials = regexp.MustCompile(`(?i)could not read (username|password)|authentication failed|terminal prompts disabled|repository .* not found|returned error: 40[13]`)

// resolveVersion reads the default branch, which also tries the
// repository's https address and then its ssh one, and turns the line's
// version into what the source follows.
func (im *lineImport) resolveVersion() error {
	im.address = im.line.Repo
	if err := source.CheckURL(im.address); err != nil {
		return &importline.Refusal{Msg: err.Error()}
	}
	im.repo = im.open(im.address)
	def, err := im.repo.DefaultBranch(im.ctx)
	if err != nil && im.line.GitHubSSH() != "" && strings.HasPrefix(im.address, "https://") && reCredentials.MatchString(err.Error()) {
		ssh := im.line.GitHubSSH()
		r := im.open(ssh)
		if d, sshErr := r.DefaultBranch(im.ctx); sshErr == nil {
			fmt.Fprintf(im.Out, "%s needs credentials over https; ssh works, so the source uses %s\n", im.address, ssh)
			im.address, im.repo, def, err = ssh, r, d, nil
		} else {
			err = fmt.Errorf("%v; over ssh too: %v", err, sshErr)
		}
	}
	if err != nil {
		return err
	}
	im.def = def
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
		im.ref = config.Ref{Kind: config.Branch, Name: def}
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
	if err := config.CheckName(name); err != nil {
		return fmt.Errorf("%v; choose the source's name with --name before %s", err, im.line.Installer)
	}
	if old := im.env.Config.Source(name); old != nil {
		return fmt.Errorf("the name %s is taken by the source for %s; choose another name with --name before %s", name, describeEntry(old), im.line.Installer)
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
	} else {
		im.commit, err = im.fetchRef(im.repo, im.ref)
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
	sel := importline.SelectNpx
	if im.line.Installer == importline.Gh {
		sel = importline.SelectGh
	}
	found, selected, err := sel(im.snap, im.line)
	tool := im.line.Installer.Tool()
	var nf *importline.NotFoundError
	switch {
	case errors.As(err, &nf) && im.reused != nil:
		return fmt.Errorf("%s isn't at the accepted commit %s of the source %s; to review newer commits, run ctxtra source update %s, then import again",
			source.Sanitize(nf.Name), source.Short(im.commit), im.srcName, im.srcName)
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
	if selected != nil {
		return nil
	}
	return im.pick()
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
// npx, what gh selects it by for gh.
func (im *lineImport) selector(found []importline.Skill, s importline.Skill) string {
	if im.line.Installer == importline.Gh {
		return importline.GhSelector(found, s)
	}
	return s.Name
}

// pick lists the skills the installer finds and, in a terminal, asks which
// ones to import.
func (im *lineImport) pick() error {
	fmt.Fprintf(im.Out, "The line names no skill; %s finds %s in %s at %s:\n",
		im.line.Installer.Tool(), plural(len(im.found), "skill"), im.address, source.Short(im.commit))
	for i, s := range im.found {
		fmt.Fprintf(im.Out, "  %d) %s  in %s\n", i+1, source.Sanitize(im.selector(im.found, s)), source.Sanitize(s.Dir))
	}
	if im.o.dryRun {
		if im.line.Installer == importline.Gh {
			fmt.Fprintln(im.Out, "To import one, put it after the repository in the line, as listed. Nothing changed (--dry-run)")
		} else {
			fmt.Fprintln(im.Out, "To import some, add --skill NAME to the line. Nothing changed (--dry-run)")
		}
		return nil
	}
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
	src := im.srcName
	// gh installs the skills it finds now; the skills CLI's --all is every
	// skill, which the source's map gives as the source grows.
	if im.line.Installer == importline.Npx && im.line.All && im.line.Path == "" && im.skills.Failed() == "" && sameDirs(im.skills.Skills, im.selected) {
		e.skills = []string{src + ":*"}
		im.entries = e
		return
	}
	for _, s := range im.selected {
		if sk := skillAt(im.skills, s.Dir); sk != nil {
			e.skills = append(e.skills, src+":"+sk.Name)
			continue
		}
		// The entry is a pattern: the folder's own glob characters are
		// literal.
		e.skillDirs = append(e.skillDirs, src+":"+catalog.EscapeMeta(s.Dir))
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

// files are the regular files of the folder dir of the snapshot.
func (im *lineImport) files(dir string) []string {
	var out []string
	for _, e := range im.snap.Entries() {
		if dir == "." || strings.HasPrefix(e.Path, dir+"/") {
			out = append(out, e.Path)
		}
	}
	return out
}

// collectWarnings gathers what the plan warns about before the question:
// links and submodules that the store leaves out of a selected folder,
// skills that another of the same name hides, names bound from other
// sources, and the content warnings of the selected files.
func (im *lineImport) collectWarnings() {
	add := func(format string, a ...any) { im.warnings = append(im.warnings, fmt.Sprintf(format, a...)) }
	for _, s := range im.selected {
		for _, sk := range im.snap.Skipped {
			if s.Dir == "." || strings.HasPrefix(sk.Path, s.Dir+"/") {
				add("%s: %s is a %s; ctxtra leaves it out, so the skill may miss it", source.Sanitize(s.Name), source.Sanitize(sk.Path), sk.Kind)
			}
		}
	}
	bound := im.boundElsewhere()
	for _, s := range im.selected {
		if sk := skillAt(im.skills, s.Dir); sk != nil {
			var hidden []string
			for _, d := range im.skills.Hidden(sk.Name) {
				hidden = append(hidden, d.Dir)
			}
			if len(hidden) > 0 {
				add("%s: %s has the name; it hides the skills of that name in %s", source.Sanitize(sk.Name), source.Sanitize(sk.Dir), source.Sanitize(strings.Join(hidden, ", ")))
			}
		}
		name := im.skillName(s)
		for _, by := range bound[name] {
			add("%s: a skill of that name is bound by %s", source.Sanitize(name), by)
		}
	}
	c := im.contentCheck(im.srcName)
	for _, s := range im.selected {
		for _, p := range im.files(s.Dir) {
			data, ok := read(im.snap, p)
			if !ok {
				continue
			}
			shown, n := c.scan(p, data, nil)
			for _, f := range shown {
				add("%s:%d: %s: %s", source.Sanitize(p), f.Line, f.Check, source.Sanitize(f.Text))
			}
			if n > maxWarnings {
				add("%s: %d content warnings; the first %d are shown", source.Sanitize(p), n, maxWarnings)
			}
		}
	}
}

// skillName is the name in the frontmatter of s, which sessions know it by:
// gh names skills by their folders, and the source's map may give the
// folder a declared or a normalized name.
func (im *lineImport) skillName(s importline.Skill) string {
	if im.line.Installer == importline.Npx {
		return s.Name
	}
	if data, ok := read(im.snap, path.Join(s.Dir, "SKILL.md")); ok {
		if md, err := skillmap.ParseSkillMD(string(data)); err == nil && md.Name != "" {
			return md.Name
		}
	}
	return s.Name
}

// boundElsewhere are the names of the skills that the bindings take from
// other sources, read from their accepted files, with who binds each: "the
// binding B, from the source S". Patterns and folders count.
func (im *lineImport) boundElsewhere() map[string][]string {
	out := map[string][]string{}
	rd := fsutil.NewReader(config.MaxFileBytes, config.MaxSessionBytes)
	for _, src := range im.env.Catalog.Sources() {
		if src.Name == im.srcName {
			continue
		}
		for _, b := range im.env.Config.Bindings {
			if b.Broken() {
				continue
			}
			for _, it := range im.env.Referenced(b, src.Name).Skills {
				data, _, err := im.env.Catalog.Read(it.Child("SKILL.md"), rd)
				if err != nil {
					continue
				}
				md, err := skillmap.ParseSkillMD(string(data))
				if err != nil || md.Name == "" {
					continue
				}
				by := fmt.Sprintf("the binding %s, from the source %s", b.Name, src.Name)
				if !slices.Contains(out[md.Name], by) {
					out[md.Name] = append(out[md.Name], by)
				}
			}
		}
	}
	return out
}

// importPlace is a place the skills can apply: an answer to the question.
type importPlace struct {
	choice string // a value of --bind
	label  string
	// Where the binding applies: none of them for everywhere.
	repo, dir, profile string
}

// places are the places the question offers here: this repository when the
// folder is in one with a remote, this folder outside the home folder, a
// profile when exactly one is active.
func (im *lineImport) places() []importPlace {
	wd, _ := os.Getwd()
	var out []importPlace
	if _, remote, err := gitrepo.MainRemote(wd); err == nil && remote != "" {
		out = append(out, importPlace{choice: "repo", label: fmt.Sprintf("This repository (%s, every clone)", remote), repo: remote})
	}
	if home, err := os.UserHomeDir(); err == nil && !sameFile(home, wd) {
		dir := catalog.EscapeMeta(paths.Tilde(wd)) + "/**"
		out = append(out, importPlace{choice: "dir", label: fmt.Sprintf("This folder (%s)", dir), dir: dir})
	}
	out = append(out, importPlace{choice: "everywhere", label: "Everywhere"})
	if active := profile.Current(); len(active.Names) == 1 {
		out = append(out, importPlace{choice: "profile", label: fmt.Sprintf("Profile %q", active.Names[0]), profile: active.Names[0]})
	}
	return append(out, importPlace{choice: "none", label: "Nowhere yet: add the source only"})
}

// follows says what the source follows.
func (im *lineImport) follows() string {
	switch im.ref.Kind {
	case config.Tag:
		return "the tag " + im.ref.Name + ": a moved tag is reviewed"
	case config.Rev:
		if im.line.RefFrom == importline.Pin {
			return "nothing: it stays at this commit, as gh keeps a pinned skill"
		}
		return "nothing: it stays at this commit"
	case config.Branch:
		switch {
		case im.ref.Name != im.def:
		case im.line.Installer == importline.Gh:
			return "the branch " + im.ref.Name + ": gh itself would install the newest release, if the repository has one; " +
				"ctxtra follows the default branch until it can follow releases"
		default:
			return "the branch " + im.ref.Name + ": npx installs from the default branch"
		}
	}
	return "the branch " + im.ref.Name
}

// showPlan prints the plan: the repository, the version, the source, the
// skills and their files, the warnings, and the config it writes.
func (im *lineImport) showPlan(places []importPlace) {
	w := im.Out
	version := "commit " + source.Short(im.commit)
	if im.date != "" {
		version += " of " + im.date
	}
	fmt.Fprintf(w, "Repository: %s\n", source.Sanitize(im.address))
	fmt.Fprintf(w, "Version:    %s\n", version)
	fmt.Fprintf(w, "Follows:    %s\n", im.follows())
	if im.reused != nil {
		fmt.Fprintf(w, "Source:     %s, added already; the plan uses its accepted commit, and nothing changes in it\n", im.srcName)
	} else {
		fmt.Fprintf(w, "Source:     %s, new\n", im.srcName)
	}
	fmt.Fprintf(w, "\nSkills (%d):\n", len(im.selected))
	listAll := im.o.dryRun || len(im.selected) == 1
	for _, s := range im.selected {
		files := im.files(s.Dir)
		fmt.Fprintf(w, "  %s  in %s  (%s)\n", source.Sanitize(s.Name), source.Sanitize(s.Dir), plural(len(files), "file"))
		if why := im.entries.why[s.Dir]; why != "" {
			fmt.Fprintf(w, "    bound by its folder: %s\n", source.Sanitize(why))
		}
		if listAll {
			for _, f := range files {
				fmt.Fprintf(w, "    %s\n", source.Sanitize(strings.TrimPrefix(f, strings.TrimSuffix(s.Dir, ".")+"/")))
			}
		}
	}
	if !listAll {
		fmt.Fprintf(w, "To list every file: ctxtra import --dry-run %s\n", shellLine(im.words))
	}
	if len(im.warnings) > 0 {
		fmt.Fprintln(w, "\nWarnings:")
		for _, x := range im.warnings {
			fmt.Fprintf(w, "  %s\n", x)
		}
	}
	if names := im.naming(); len(names) > 0 {
		fmt.Fprintf(w, "\nThese bindings use the source %s already, and start getting it: %s\n", im.srcName, strings.Join(names, ", "))
	}
	fmt.Fprintln(w, "\nConfig it writes:")
	if im.reused == nil {
		im.printYAML(w, "sources", im.sourceNode(), im.srcName)
	}
	b := newBinding{Skills: im.entries.skills, SkillDirs: im.entries.skillDirs}
	fmt.Fprintf(w, "  a binding with these skills, for the place you choose (%s):\n", placeChoices(places))
	im.printYAML(w, "", b.node(), "")
}

// naming are the bindings that use a new source already, directly or
// through the config's collections and skills: a removed source leaves its
// references.
func (im *lineImport) naming() []string {
	if im.reused != nil {
		return nil
	}
	cfg := im.env.Config
	declared := map[string]bool{}
	for _, d := range cfg.Skills {
		if d.Folder.InSource && d.Folder.Source == im.srcName {
			declared[d.Name] = true
		}
	}
	colls := map[string]bool{}
	names := func(list []config.Entry, in map[string]bool) bool {
		return slices.ContainsFunc(list, func(e config.Entry) bool {
			if e.Not || e.InSource {
				return false
			}
			for n := range in {
				if ok, _ := doublestar.Match(e.Value, n); ok {
					return true
				}
			}
			return false
		})
	}
	uses := func(c config.Content) bool {
		return slices.ContainsFunc(slices.Concat(c.Collections, c.Instructions, c.Skills, c.SkillDirs, c.MCPServers),
			func(e config.Entry) bool { return e.InSource && e.Source == im.srcName }) ||
			names(c.Collections, colls) || names(c.Skills, declared)
	}
	// A collection uses the source through the collections it names.
	for grew := true; grew; {
		grew = false
		for _, c := range cfg.Collections {
			if !colls[c.Name] && uses(c.Content) {
				colls[c.Name], grew = true, true
			}
		}
	}
	var out []string
	for _, b := range cfg.Bindings {
		if uses(b.Content) {
			out = append(out, b.Name)
		}
	}
	return out
}

func placeChoices(places []importPlace) string {
	var c []string
	for _, p := range places {
		c = append(c, p.choice)
	}
	return strings.Join(c, ", ")
}

// printYAML prints n indented, under key and name when they are given.
func (im *lineImport) printYAML(w io.Writer, key string, n *yaml.Node, name string) {
	if name != "" {
		n = &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{yamlx.Text(name), n}}
	}
	if key != "" {
		n = &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{yamlx.Text(key), n}}
	}
	text, err := yamlx.Encode(n)
	if err != nil {
		return
	}
	for l := range strings.Lines(string(text)) {
		fmt.Fprint(w, "    "+l)
	}
}

// sourceNode is the new source's entry in the config.
func (im *lineImport) sourceNode() *yaml.Node {
	return node([2]string{"repo", im.address}, [2]string{string(im.ref.Kind), im.ref.Name})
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
func (im *lineImport) choose(places []importPlace) (*importPlace, error) {
	if im.o.bind != "" {
		i := slices.IndexFunc(places, func(p importPlace) bool { return p.choice == im.o.bind })
		if i < 0 {
			return nil, exitCode(im.failBind(places))
		}
		ok, err := im.ask(fmt.Sprintf("Import for %s? [y/N] ", strings.ToLower(places[i].label[:1])+places[i].label[1:]))
		if err != nil || !ok {
			if err == nil {
				fmt.Fprintln(im.Out, "nothing changed")
			}
			return nil, err
		}
		return &places[i], nil
	}
	term.Fprintf(im.Err, term.Bold, "Where should these skills apply?\n")
	for i, p := range places {
		fmt.Fprintf(im.Err, "  %d) %s\n", i+1, p.label)
	}
	term.Fprintf(im.Err, term.Bold, "Choose 1-%d, or Enter to cancel: ", len(places))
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
	if err != nil || n < 1 || n > len(places) {
		return nil, fmt.Errorf("%q is not a number from 1 to %d; nothing changed", answer, len(places))
	}
	return &places[n-1], nil
}

// failBind says that --bind names a place this folder doesn't offer.
func (im *lineImport) failBind(places []importPlace) int {
	why := map[string]string{
		"repo":    "this folder is in no git repository with a remote",
		"dir":     "this folder is your home folder",
		"profile": "it needs exactly one active profile",
	}[im.o.bind]
	fmt.Fprintf(im.Err, "ctxtra import: --bind %s isn't offered here: %s; the choices here are %s; nothing changed\n", im.o.bind, why, placeChoices(places))
	return 2
}

// matches reports whether binding b applies exactly at p, with no other
// condition.
func (p *importPlace) matches(b *config.Binding) bool {
	if len(b.Agents) > 0 || !sameEntries(b.Profiles, p.profile) {
		return false
	}
	if b.Location == nil {
		return p.repo == "" && p.dir == ""
	}
	l := b.Location
	if len(l.RepoSets) > 0 {
		return false
	}
	if p.repo != "" {
		return len(l.Dirs) == 0 && len(l.Repos) == 1 && !l.Repos[0].Not && l.Repos[0].Subdirs == nil && config.RepoID(l.Repos[0].Repo) == p.repo
	}
	return p.dir != "" && len(l.Repos) == 0 && len(l.Dirs) == 1 && !l.Dirs[0].Not && l.Dirs[0].Value == p.dir
}

// sameEntries reports whether list is exactly one plain entry value, or
// empty when value is "".
func sameEntries(list []config.Entry, value string) bool {
	if value == "" {
		return len(list) == 0
	}
	return len(list) == 1 && !list[0].Not && list[0].Value == value
}

// in reports whether binding b has every entry of e as a plain entry, and
// no exclusion.
func (e importEntries) in(b *config.Binding) bool {
	if slices.ContainsFunc(slices.Concat(b.Skills, b.SkillDirs), func(x config.Entry) bool { return x.Not }) {
		// An exclusion may leave out what the entries add.
		return false
	}
	has := func(list []config.Entry, texts []string) bool {
		return !slices.ContainsFunc(texts, func(t string) bool {
			return !slices.ContainsFunc(list, func(x config.Entry) bool { return !x.Not && x.Text == t })
		})
	}
	return has(b.Skills, e.skills) && has(b.SkillDirs, e.skillDirs)
}

// everywhereBinding is the source's binding for everywhere that an import
// for everywhere adds to: one with only its name and plain entries of the
// source in skills and skill-dirs. "" when there is none.
func (im *lineImport) everywhereBinding(cfg *config.Config) string {
	for _, b := range cfg.Bindings {
		if b.Broken() || b.Location != nil || b.Profiles != nil || b.Agents != nil ||
			len(slices.Concat(b.Collections, b.Instructions, b.MCPServers)) > 0 || len(b.Skills)+len(b.SkillDirs) == 0 {
			continue
		}
		if !slices.ContainsFunc(slices.Concat(b.Skills, b.SkillDirs), func(e config.Entry) bool {
			return e.Not || !e.InSource || e.Source != im.srcName
		}) {
			return b.Name
		}
	}
	return ""
}

// errUnchanged ends a transaction that has nothing to write.
var errUnchanged = errors.New("nothing to write")

// apply writes the source, its accepted commit and the binding for p. It
// decides against the config as the transaction reads it, which may have
// changed while the question was open.
func (im *lineImport) apply(p *importPlace) error {
	started := time.Now()
	// The files reach the store before the lock names them, and before a
	// binding uses them: a reused source's may be missing on this machine.
	// The store keys them by the lock's address, which may be another
	// spelling of the config's.
	stored := im.address
	if im.accepted != nil {
		stored = resolve.RemoteOf(&config.Source{Repo: im.accepted.Repo})
	}
	if _, err := im.repo.MaterializeAs(im.ctx, im.commit, "", stored); err != nil {
		return err
	}
	var binding, has, extend string
	err := im.write(func(tx *edit.Tx) error {
		cfg := config.Parse(tx.Config.Bytes(), config.Options{Agents: registry.Names()})
		if im.reused != nil {
			src, e := cfg.Source(im.srcName), tx.LockEntry(im.srcName)
			if src == nil || src.Repo != im.reused.Repo || src.Ref != im.reused.Ref || config.CleanSubdir(src.Subdir) != "" ||
				e == nil || e.Commit != im.commit || e.Repo != im.accepted.Repo || !lock.Compare(e, src).Same() {
				return fmt.Errorf("the source %s changed while you answered; nothing changed: import again", im.srcName)
			}
		}
		if p.choice != "none" {
			for _, b := range cfg.Bindings {
				if !b.Broken() && p.matches(b) && im.entries.in(b) {
					has = b.Name
					break
				}
			}
		}
		if im.reused != nil && (p.choice == "none" || has != "") {
			return errUnchanged
		}
		if im.reused == nil {
			added, err := tx.Config.Add(config.Sources, im.srcName, im.sourceNode(), config.Place{})
			if err != nil {
				return err
			}
			if !added {
				return fmt.Errorf("the source %s is in the config already; nothing changed", im.srcName)
			}
			tx.SetLockEntry(&lock.Entry{Name: im.srcName, Repo: im.address, Ref: im.ref, Commit: im.commit})
		}
		if p.choice == "none" || has != "" {
			return nil
		}
		if p.choice == "everywhere" {
			extend = im.everywhereBinding(cfg)
		}
		if extend != "" {
			binding = extend
			for _, e := range im.entries.skills {
				if _, err := tx.Config.AppendTo(config.Bindings, extend, "skills", e); err != nil {
					return err
				}
			}
			for _, e := range im.entries.skillDirs {
				if _, err := tx.Config.AppendTo(config.Bindings, extend, "skill-dirs", e); err != nil {
					return err
				}
			}
			return nil
		}
		taken := map[string]bool{}
		for _, b := range cfg.Bindings {
			taken[b.Name] = true
		}
		binding = importline.BindingName(im.srcName, func(n string) bool { return taken[n] })
		_, err := tx.Config.Add(config.Bindings, binding, p.binding(im.entries).node(), config.Place{})
		return err
	})
	place := strings.ToLower(p.label[:1]) + p.label[1:]
	switch {
	case errors.Is(err, errUnchanged) && has != "":
		fmt.Fprintf(im.Out, "already added: the binding %s has these skills for %s; nothing changed\n", has, place)
		return nil
	case errors.Is(err, errUnchanged):
		fmt.Fprintf(im.Out, "the source %s is added already; nothing changed\n", im.srcName)
		return nil
	case err != nil:
		return err
	}
	if im.reused == nil {
		src := &config.Source{Name: im.srcName, Repo: im.address, Ref: im.ref}
		if im.ref.Kind != config.Rev {
			im.checked(src, im.commit, "", started)
		}
		fmt.Fprintf(im.Out, "added source %s: %s\n", im.srcName, keepsNote(im.ref, im.srcName))
	}
	switch {
	case p.choice == "none":
		fmt.Fprintf(im.Out, "no binding: bind its skills later, for example: ctxtra binding add NAME --skill %s\n", im.entries.all()[0])
	case has != "":
		fmt.Fprintf(im.Out, "the binding %s has these skills for %s already\n", has, place)
	case extend != "":
		fmt.Fprintf(im.Out, "added %s to the binding %s, for every session\n", strings.Join(im.entries.all(), ", "), binding)
	default:
		fmt.Fprintf(im.Out, "added binding %s: %s, for %s\n", binding, strings.Join(im.entries.all(), ", "), place)
	}
	im.showOthers()
	if p.choice != "none" {
		fmt.Fprintln(im.Out, "new sessions get it; a running session keeps what it got at its start")
	}
	return nil
}

// binding is the new binding for entries at p.
func (p *importPlace) binding(e importEntries) newBinding {
	b := newBinding{Skills: e.skills, SkillDirs: e.skillDirs}
	switch {
	case p.repo != "":
		b.Repos = []string{p.repo}
	case p.dir != "":
		b.Dirs = []string{p.dir}
	case p.profile != "":
		b.Profiles = []string{p.profile}
	}
	return b
}

// maxOthersListed is how many of the source's other skills the closing
// hint names; past it, it gives their count.
const maxOthersListed = 10

// showOthers says which other skills of the source are there to bind.
func (im *lineImport) showOthers() {
	if len(im.entries.skills) == 1 && strings.HasSuffix(im.entries.skills[0], ":*") {
		return
	}
	bound := map[string]bool{}
	for _, s := range im.selected {
		bound[s.Dir] = true
	}
	var others []string
	for _, s := range im.skills.Skills {
		if !bound[s.Dir] {
			others = append(others, source.Sanitize(s.Name))
		}
	}
	switch {
	case len(others) == 0:
		return
	case len(others) > maxOthersListed:
		fmt.Fprintf(im.Out, "the source has %s more; ctxtra source skills %s lists them\n", plural(len(others), "skill"), im.srcName)
	default:
		fmt.Fprintf(im.Out, "the source's other skills, not bound: %s\n", strings.Join(others, ", "))
	}
	fmt.Fprintf(im.Out, "to bind one: ctxtra binding add NAME --skill %s:%s\n", im.srcName, others[0])
}
