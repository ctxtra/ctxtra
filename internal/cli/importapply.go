package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/ctxtra/ctxtra/internal/agent/registry"
	"github.com/ctxtra/ctxtra/internal/config"
	"github.com/ctxtra/ctxtra/internal/edit"
	"github.com/ctxtra/ctxtra/internal/lock"
	"github.com/ctxtra/ctxtra/internal/resolve"
	"github.com/ctxtra/ctxtra/internal/skillmap"
	"github.com/ctxtra/ctxtra/internal/source"
	"github.com/ctxtra/ctxtra/internal/state"
	"github.com/ctxtra/ctxtra/internal/term"
	"github.com/ctxtra/ctxtra/internal/update"
)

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
	err := im.writePlan(p, c, &res)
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

// writePlan writes the config and the lock in one transaction, with the
// store written once the plan's checks pass. res gets what it wrote.
func (im *lineImport) writePlan(p *importPlan, c *planChoice, res *applyData) error {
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
	run := im.writeCommit
	if im.o.json {
		// The result is one JSON object: no note that the config was
		// created.
		run = im.files.RunCommit
	}
	err := run(func(tx *edit.Tx) error { return im.editPlanned(tx, repo, p, c, res) }, commit)
	if errors.Is(err, errUnchanged) {
		// The source is in the config as planned; its files may still be
		// missing from the store on this machine.
		return materialize()
	}
	if err != nil {
		return err
	}
	if res.Source.Added && p.Head != "" {
		im.recordFirstCheck(p)
	}
	return nil
}

// editPlanned checks the plan against the config and the lock that tx
// reads, and makes the plan's edits in tx. It returns errUnchanged when
// they have all of it already.
func (im *lineImport) editPlanned(tx *edit.Tx, repo *source.Repo, p *importPlan, c *planChoice, res *applyData) error {
	cfg := config.Parse(tx.Config.Bytes(), config.Options{Agents: registry.Names()})
	reused, err := p.checkSource(cfg, tx.LockEntry(p.Source))
	if err != nil {
		return err
	}
	has, err := im.boundAlready(cfg, repo, p, c)
	if err != nil {
		return err
	}
	if c.AlreadyAdded && has == "" {
		return stale("the binding %s no longer has these skills for %s", c.Binding, lowerFirst(c.Label))
	}
	if has != "" {
		res.Binding = &appliedBind{Name: has}
	}
	bind := c.Choice != "none" && has == ""
	if reused && !bind {
		res.Unchanged = true
		return errUnchanged
	}
	if !reused {
		if err := p.addSource(tx); err != nil {
			return err
		}
		res.Source.Added = true
	}
	switch {
	case !bind:
		return nil
	case c.Extend:
		return p.extendBinding(tx, cfg, c, res)
	}
	return p.addBinding(tx, cfg, c, res)
}

// boundAlready is the binding of cfg that has the plan's skills for choice
// c, "" when none does.
func (im *lineImport) boundAlready(cfg *config.Config, repo *source.Repo, p *importPlan, c *planChoice) (string, error) {
	bindings := c.matchingBindings(cfg)
	if len(bindings) == 0 {
		return "", nil
	}
	snap, err := repo.Snapshot(im.ctx, p.Commit, "")
	if err != nil {
		return "", err
	}
	fsys := skillmap.CaseExact(snap)
	folders := sourceFolders{fsys: fsys, m: skillmap.Search(fsys, skillmap.Options{}), src: p.Source}
	return folders.coveringBinding(bindings, p.skillFolders()), nil
}

// addSource adds the plan's new source to the config, and its accepted
// commit to the lock.
func (p *importPlan) addSource(tx *edit.Tx) error {
	if _, err := tx.Config.Add(config.Sources, p.Source, p.sourceNode(), config.Place{}); err != nil {
		return err
	}
	tx.SetLockEntry(&lock.Entry{Name: p.Source, Repo: p.Repository, Ref: p.Ref, Commit: p.Commit})
	return nil
}

// extendBinding adds the plan's entries to the source's binding for
// everywhere.
func (p *importPlan) extendBinding(tx *edit.Tx, cfg *config.Config, c *planChoice, res *applyData) error {
	b := findBinding(cfg, c.Binding)
	if b == nil || !extendable(b, p.Source) {
		return stale("the binding %s is no longer a binding for everywhere of the source", c.Binding)
	}
	entries := p.entries()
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

// addBinding adds the new binding of choice c.
func (p *importPlan) addBinding(tx *edit.Tx, cfg *config.Config, c *planChoice, res *applyData) error {
	if findBinding(cfg, c.Binding) != nil {
		return stale("a binding named %s was added", c.Binding)
	}
	if _, err := tx.Config.Add(config.Bindings, c.Binding, c.binding(p.entries()).node(), config.Place{}); err != nil {
		return err
	}
	res.Binding = &appliedBind{Name: c.Binding, Added: true}
	return nil
}

// recordFirstCheck records the plan's fetch as the new source's first
// update check: what it found, when it ran. A head ahead of the planned
// commit is reported now; a later one, by the next check.
func (im *lineImport) recordFirstCheck(p *importPlan) {
	im.record(&config.Source{Name: p.Source, Repo: p.Repository, Ref: p.Ref}, func(e *state.Source) {
		if update.Record(&e.Check, p.Fetched, nil) {
			e.LastCheck, e.Head, e.Unchanged = p.Fetched, p.Head, ""
		}
	})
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
