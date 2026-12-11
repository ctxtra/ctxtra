package cli

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/ctxtra/ctxtra/internal/agent/registry"
	"github.com/ctxtra/ctxtra/internal/catalog"
	"github.com/ctxtra/ctxtra/internal/config"
	"github.com/ctxtra/ctxtra/internal/edit"
	"github.com/ctxtra/ctxtra/internal/lock"
	"github.com/ctxtra/ctxtra/internal/resolve"
	"github.com/ctxtra/ctxtra/internal/risk"
	"github.com/ctxtra/ctxtra/internal/source"
	"github.com/ctxtra/ctxtra/internal/state"
	"github.com/ctxtra/ctxtra/internal/update"
)

// The review of a new commit of a repo source is data, a reviewDoc, made in
// two steps that each caller runs with its own side effects between them:
// prepareReview fetches and validates the commit, buildReview compares it
// with the accepted one. source update prints the doc with printReview; the
// app shows it. Neither keeps diff text: a file's diff is read again from
// the cache when it is shown.

// prepared is a source whose newest commit is fetched and validated: where
// a review starts.
type prepared struct {
	cs *catalog.Source
	r  *source.Repo
	// was is the source's lock entry, nil for none, and ch how the config's
	// entry differs from it.
	was *lock.Entry
	ch  lock.Changes
	// old is the commit the review compares with: "" for a review from
	// nothing.
	old, commit string
	// unchanged is old when commit, of the same branch, has the same files
	// under the source's subdir.
	unchanged string
	// started is when the fetch started; fetched is false for a rev that
	// the config didn't change, which isn't fetched.
	started time.Time
	fetched bool
}

// same reports whether the config's entry of the source is its lock entry.
func (p *prepared) same() bool { return p.was != nil && p.ch.Same() }

// upToDate reports whether there is nothing to review: the accepted commit,
// or one that changes nothing under the source's subdir.
func (p *prepared) upToDate() bool { return p.same() && (p.commit == p.old || p.unchanged != "") }

// forcePushed reports whether the commit of a branch doesn't continue the
// accepted one.
func (p *prepared) forcePushed(ctx context.Context) bool {
	return !p.r.IsAncestor(ctx, p.old, p.commit)
}

// prepareReview fetches the newest commit of what source cs of env follows
// into the cache, and the accepted one when the review needs it, and checks
// the new commit against the limits. It writes only to the cache.
func prepareReview(ctx context.Context, env *resolve.Env, cs *catalog.Source) (*prepared, error) {
	src := cs.Source
	if cs.State == catalog.Broken {
		return nil, errors.New("the source has errors; see ctxtra doctor")
	}
	p := &prepared{cs: cs, r: source.Open(resolve.RemoteOf(src)), was: env.Lock.Entry(src.Name)}
	if p.was != nil {
		p.ch = lock.Compare(p.was, src)
	}
	if p.same() && src.Ref.Kind == config.Rev {
		p.old, p.commit = p.was.Commit, p.was.Commit
		return p, nil
	}
	p.started, p.fetched = time.Now(), true
	commit, err := fetchRef(ctx, p.r, src.Ref)
	if err != nil {
		return nil, err
	}
	p.commit = commit
	if p.was != nil && !p.ch.NewSource() {
		p.old = p.was.Commit
		// The accepted commit may come from another spelling of the
		// address, or be gone from the cache.
		if err := p.r.FetchCommit(ctx, p.old); err != nil {
			return nil, err
		}
	}
	// Before anything uses or records the new commit: one over the limits
	// changes nothing.
	if err := p.r.Validate(ctx, commit); err != nil {
		return nil, err
	}
	subdir := config.CleanSubdir(src.Subdir)
	if p.same() && commit != p.old && src.Ref.Kind == config.Branch && subdir != "" && sameFolder(ctx, p.r, p.old, commit, subdir) {
		p.unchanged = p.old
	}
	// A comparison that was cancelled tells nothing.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return p, nil
}

// reviewKind is what a review compares.
type reviewKind int

const (
	reviewUpdate    reviewKind = iota // a new commit of the source the lock entry is about
	reviewFirst                       // a source without a lock entry
	reviewNewSource                   // another address or subdir than the lock entry's
)

// reviewSummary says why a review shows no file.
type reviewSummary int

const (
	summaryNone reviewSummary = iota
	nothingUnderSubdir
	noFilesChanged
	noUsedChanges
)

// How far a build got: a later stage has what the earlier ones have.
const (
	stageNone   = iota // nothing: the new commit's files can't be read
	stageHeader        // the source and the commits
	stageFiles         // notes and the changed files; the files' warnings by batch
	stageDone          // complete
)

// noteKind is the kind of a review's note.
type noteKind int

const (
	noteError      noteKind = iota // a new error of the entries that use the source
	noteCollection                 // a removed collection, or what a used one newly adds
	noteRepoSet                    // a changed or removed repo set, or a set that matches a whole host
	noteMCP                        // an MCP server added, removed or changed, or a value that looks like a secret
	noteDefinition                 // an MCP server's definition: Text is its ID
)

// reviewNote is what the new commit changes besides files.
type reviewNote struct {
	Kind     noteKind
	Severity string // error, warning or notice
	Text     string
	// Definition is the server's definition as JSON, for noteDefinition.
	Definition string
}

// reviewFile is a changed file.
type reviewFile struct {
	source.Change
	// Added and Removed count the diff's lines, for a file shown in full.
	Added, Removed int
	NewExec        bool // the change makes it executable
	// Warnings are the content warnings of its added lines, in line order,
	// at most maxWarnings; Note says when it wasn't checked or has more.
	Warnings []risk.Finding
	Note     string
	// loaded is set when its batch's diff was read and checked; seen when
	// a diff had it, the batch-th.
	loaded, seen bool
	batch        int
}

// linkedFile is a file that a used link newly reaches: its text is new to
// the sessions, though the diff shows only the link.
type linkedFile struct {
	Name, Target string // the path the bindings use, and the file it reaches
	NewExec      bool
	Checked      bool // false for binary or non-UTF-8 text
	Warnings     []risk.Finding
	Note         string
	entry        source.Entry
}

// reviewDoc is the review of one commit of a repo source.
type reviewDoc struct {
	Name   string
	Kind   reviewKind
	Source *config.Source // as the config has it
	// Was is the lock entry the review started from, nil for none; Old the
	// commit it compares with, "" for a review from nothing.
	Was         *lock.Entry
	Old, Commit string
	// Header notes of an update: the lock entry has another branch, tag or
	// rev; the tag moved; the branch doesn't continue Old.
	RefChanged, TagMoved, ForcePushed bool
	Notes                             []reviewNote
	Summary                           reviewSummary
	// Files are the changed files shown in full, Other the rest; Linked the
	// files that changed links newly reach.
	Files, Other []reviewFile
	Linked       []linkedFile
	// Err is why the review is incomplete: what it has so far is shown, and
	// it can't be accepted.
	Err   error
	stage int
	// diags are its diagnostics, in --json order.
	diags      []diagnostic
	r          *source.Repo
	base, head string
	token      reviewToken
	// work is what the diffs still need, until they are all read.
	work *reviewWork
}

// Complete reports whether the whole review was built.
func (doc *reviewDoc) Complete() bool { return doc.stage == stageDone && doc.Err == nil }

// note adds n, and to the diagnostics when diag is set.
func (doc *reviewDoc) note(n reviewNote, diag bool) {
	doc.Notes = append(doc.Notes, n)
	if diag {
		doc.diags = append(doc.diags, diagnostic{Severity: n.Severity, Message: source.Sanitize(doc.Name + ": " + n.Text)})
	}
}

// buildReview reviews the commit that p fetched, from the accepted commit,
// or from nothing for a new source; see reviewDoc.review. Nothing but the
// cache is written.
func buildReview(ctx context.Context, env *resolve.Env, p *prepared, full bool) *reviewDoc {
	doc := startReview(ctx, env, p, full)
	for {
		if _, ok := doc.nextDiff(ctx); !ok {
			return doc
		}
	}
}

// startReview is buildReview without the diffs, which nextDiff reads.
func startReview(ctx context.Context, env *resolve.Env, p *prepared, full bool) *reviewDoc {
	src := p.cs.Source
	subdir := config.CleanSubdir(src.Subdir)
	doc := &reviewDoc{Name: src.Name, Source: src, Was: p.was, Old: p.old, Commit: p.commit, r: p.r}
	doc.token = reviewToken{commit: p.commit, was: p.was, config: env.ConfigSum}
	switch {
	case p.was == nil:
		doc.Kind = reviewFirst
	case p.old == "":
		doc.Kind = reviewNewSource
	}
	if doc.Kind == reviewUpdate {
		doc.RefChanged = p.was.Ref != src.Ref
	}
	now, err := p.r.Snapshot(ctx, p.commit, subdir)
	if err != nil {
		doc.Err = err
		return doc
	}
	if doc.Kind == reviewUpdate {
		doc.TagMoved = !doc.RefChanged && src.Ref.Kind == config.Tag
		doc.ForcePushed = !doc.RefChanged && src.Ref.Kind == config.Branch && p.forcePushed(ctx)
	}
	doc.stage = stageHeader
	var prev *source.Snapshot
	if doc.Kind == reviewUpdate {
		if prev, err = p.r.Snapshot(ctx, p.old, subdir); err != nil {
			doc.Err = err
			return doc
		}
	}
	doc.review(ctx, env, p.cs, prev, now, full)
	return doc
}

// diffBatch is the most files one git diff of a review reads.
const diffBatch = 100

// reviewDiff is the diff of paths between two trees; a variable for tests.
var reviewDiff = func(ctx context.Context, r *source.Repo, base, head string, paths ...string) (string, error) {
	return r.Diff(ctx, base, head, paths...)
}

func filePaths(files []reviewFile) []string {
	out := make([]string, len(files))
	for i, f := range files {
		out[i] = f.Path
	}
	return out
}

// fileDiff is the diff of the file i of doc.Files as the review checked
// it, read again from the cache: its section of its batch's diff, where a
// rename within the batch is a rename. Its warnings are in the file's
// Warnings, by line.
func (doc *reviewDoc) fileDiff(ctx context.Context, i int) (string, error) {
	f := doc.Files[i]
	start := f.batch * diffBatch
	if !f.seen {
		start = i / diffBatch * diffBatch
	}
	d, err := reviewDiff(ctx, doc.r, doc.base, doc.head, filePaths(doc.Files[start:min(start+diffBatch, len(doc.Files))])...)
	if err != nil {
		return "", err
	}
	return diffSection(d, f.Path), nil
}

// diffSection is the sections of diff d about the file p: two when a
// symlink became a regular file, a rename's when it was renamed.
func diffSection(d, p string) string {
	var section, found strings.Builder
	match := false
	end := func() {
		if match {
			found.WriteString(section.String())
		}
		section.Reset()
		match = false
	}
	walkDiff(d, func(l diffLine) {
		t := strings.TrimSuffix(l.text, "\n")
		if names, ok := strings.CutPrefix(t, "diff --git "); ok {
			end()
			match = names == "a/"+p+" b/"+p || quotedNames(names, p)
		}
		match = match || l.file == p || renamed(t, "rename from ", p) || renamed(t, "rename to ", p)
		section.WriteString(l.text)
	})
	end()
	return found.String()
}

// renamed reports whether line is a rename line of p, which git quotes
// when it has unusual characters.
func renamed(line, prefix, p string) bool {
	name, ok := strings.CutPrefix(line, prefix)
	if !ok {
		return false
	}
	if u, err := strconv.Unquote(name); err == nil && strings.HasPrefix(name, `"`) {
		name = u
	}
	return name == p
}

// quotedNames reports whether the paths of a diff --git line that git
// quoted, for unusual characters, name p.
func quotedNames(names, p string) bool {
	a, err := strconv.QuotedPrefix(names)
	if err != nil {
		return false
	}
	b := strings.TrimPrefix(names[len(a):], " ")
	return diffPath(a, "a/") == p || diffPath(b, "b/") == p
}

// linkedText is the text of the file i of doc.Linked, read again from the
// cache.
func (doc *reviewDoc) linkedText(ctx context.Context, i int) ([]byte, error) {
	return doc.r.ReadBlob(ctx, doc.Linked[i].entry)
}

// linkedFile checks the file that link name reaches: next, prev before.
func (c *contentCheck) linkedFile(name string, prev, next source.Entry, data []byte) linkedFile {
	f := linkedFile{Name: name, Target: next.Path, entry: next}
	if next.Exec && !prev.Exec {
		f.NewExec = c.newExecutable(source.Change{Path: name, NewMode: "100755"})
	}
	if !risk.Text(data) {
		c.diag("notice", name+": "+notCheckedWhy)
		f.Note = notCheckedWhy
		return f
	}
	f.Checked = true
	shown, n := c.scan(name, data, nil)
	f.Warnings = shown
	if n > maxWarnings {
		f.Note = tooManyWarnings(n)
	}
	return f
}

// printReview prints doc, from startReview, as source update shows a
// review, reading its diffs as it goes, and adds its diagnostics. It returns
// doc.Err after what the review has so far, or an error reading a linked
// file again.
func (s *sources) printReview(doc *reviewDoc) error {
	defer func() { s.diags = append(s.diags, doc.diags...) }()
	if doc.stage < stageHeader {
		return doc.Err
	}
	w, src := s.Out, doc.Source
	switch doc.Kind {
	case reviewFirst:
		fmt.Fprintf(w, "%s: no accepted commit for it yet; %s is at %s (%s)\n", src.Name, refName(src.Ref), source.Short(doc.Commit), src.Repo)
	case reviewNewSource:
		was := doc.Was
		fmt.Fprintf(w, "%s: a new source: %s at %s; %s has %s accepted for %s\n", src.Name, describeEntry(src), source.Short(doc.Commit),
			lock.FileName, source.Short(was.Commit), describeEntry(&config.Source{Repo: was.Repo, Ref: was.Ref, Subdir: was.Subdir}))
		fmt.Fprintln(w, "its MCP servers need approval and sign-in again")
	default:
		fmt.Fprintf(w, "%s: %s -> %s (%s, %s)\n", src.Name, source.Short(doc.Old), source.Short(doc.Commit), src.Ref.Name, src.Repo)
		switch {
		case doc.RefChanged:
			fmt.Fprintf(w, "%s has %s accepted for %s; the config now says %s\n", lock.FileName, source.Short(doc.Old), doc.Was.Ref, src.Ref)
		case doc.TagMoved:
			fmt.Fprintf(w, "the tag %s moved: it was at %s, it is at %s now\n", src.Ref.Name, source.Short(doc.Old), source.Short(doc.Commit))
		case doc.ForcePushed:
			printForcePushed(w, doc.Old, doc.Commit)
		}
	}
	if doc.stage < stageFiles {
		return doc.Err
	}
	for _, n := range doc.Notes {
		s.printNote(doc.Name, n, false)
	}
	switch doc.Summary {
	case nothingUnderSubdir:
		fmt.Fprintf(w, "nothing changed under %s\n", source.Sanitize(config.CleanSubdir(src.Subdir)))
	case noFilesChanged:
		fmt.Fprintln(w, "no files changed")
	case noUsedChanges:
		fmt.Fprintln(w, "no changes in files you use")
	}
	byPath := map[string]*reviewFile{}
	for i := range doc.Files {
		f := &doc.Files[i]
		byPath[f.Path] = f
		if f.NewExec {
			fmt.Fprintf(w, "warning: new executable file: %s\n", source.Sanitize(f.Path))
		}
	}
	printed := map[string]bool{}
	for {
		d, ok := doc.nextDiff(s.ctx)
		if !ok {
			break
		}
		printDiff(w, d, byPath, printed)
	}
	for i, f := range doc.Linked {
		fmt.Fprintf(w, "file reached through %s -> %s:\n", source.Sanitize(f.Name), source.Sanitize(f.Target))
		if f.NewExec {
			fmt.Fprintf(w, "warning: new executable file: %s\n", source.Sanitize(f.Name))
		}
		if !f.Checked {
			fmt.Fprintf(w, "note: %s\n", f.Note)
			continue
		}
		data, err := doc.linkedText(s.ctx, i)
		if err != nil {
			return err
		}
		n := 0
		for line := range strings.SplitAfterSeq(string(data), "\n") {
			if line == "" {
				break
			}
			n++
			fmt.Fprintln(w, source.Sanitize(strings.TrimSuffix(line, "\n")))
			printWarnings(w, f.Warnings, n)
		}
		if f.Note != "" {
			fmt.Fprintf(w, "note: %s\n", f.Note)
		}
	}
	if doc.Err != nil {
		return doc.Err
	}
	if len(doc.Other) > 0 {
		fmt.Fprintln(w, "also changed, not used by you:")
		for _, f := range doc.Other {
			fmt.Fprintf(w, "  %s\n", describeChange(f.Change))
		}
		fmt.Fprintln(w, "Accepting accepts these files too: a file you reference later is used without review. ctxtra source update --full shows them, with content warnings.")
	}
	return nil
}

// printNote prints a review's note n about source name, and adds it to the
// diagnostics when diag is set.
func (s *sources) printNote(name string, n reviewNote, diag bool) {
	text := source.Sanitize(n.Text)
	switch n.Kind {
	case noteError:
		fmt.Fprintf(s.Out, "  error: %s\n", text)
	case noteMCP:
		fmt.Fprintf(s.Out, "warning: %s\n", text)
	case noteDefinition:
		fmt.Fprintf(s.Out, "MCP definition %s:\n%s\n", text, source.Sanitize(n.Definition))
	default:
		fmt.Fprintf(s.Out, "%s\n", text)
	}
	if diag {
		s.diags = append(s.diags, diagnostic{Severity: n.Severity, Message: source.Sanitize(name + ": " + n.Text)})
	}
}

// printForcePushed warns that commit doesn't continue old, the accepted
// commit of a branch.
func printForcePushed(w io.Writer, old, commit string) {
	fmt.Fprintf(w, "warning: %s doesn't continue %s: the branch was force-pushed, or %s was never pushed\n",
		source.Short(commit), source.Short(old), source.Short(old))
}

// reviewToken is what accepting a review checks: the commit it reviewed,
// the source's lock entry and the config's bytes as the review read them.
type reviewToken struct {
	commit string
	was    *lock.Entry
	config [sha256.Size]byte
}

// staleReviewError is an accept of a review whose config or lock entry
// changed since the review read them.
type staleReviewError struct {
	name   string
	config bool // the config changed, else the source's lock entry
}

func (e *staleReviewError) Error() string {
	if e.config {
		return fmt.Sprintf("the config changed since you reviewed %s; review it again", e.name)
	}
	return fmt.Sprintf("%s changed since you reviewed it; review it again", e.name)
}

// acceptCommit accepts the commit that doc reviewed, without fetching: it
// writes the commit from the cache to the store, and its lock entry when
// the config file and the source's lock entry are still those of the
// review. Then it records in the source's state the commit it replaced,
// and clears the dismissed commit when it is the reviewed one or one that
// the reviewed one continues: a later commit that a check found and the
// user dismissed stays dismissed. stateErr is a failed state write, which
// only feeds notices.
func acceptCommit(ctx context.Context, files edit.Files, doc *reviewDoc) (stateErr, err error) {
	if !doc.Complete() {
		return nil, errors.New("the review is incomplete; nothing accepted")
	}
	src, tok := doc.Source, doc.token
	stale := func(env *resolve.Env) error {
		switch {
		case env.ConfigSum != tok.config:
			return &staleReviewError{name: doc.Name, config: true}
		case !edit.SameEntry(env.Lock.Entry(doc.Name), tok.was):
			return &staleReviewError{name: doc.Name}
		}
		return nil
	}
	if err := stale(resolve.Load(files.Config, registry.Names())); err != nil {
		return nil, err
	}
	subdir := config.CleanSubdir(src.Subdir)
	// The files reach the store before the lock names them.
	if _, err := doc.r.Materialize(ctx, tok.commit, subdir); err != nil {
		return nil, err
	}
	accepted := &lock.Entry{Name: src.Name, Repo: src.Repo, Ref: src.Ref, Subdir: subdir, Commit: tok.commit}
	check := func(tx *edit.Tx) error {
		if tx.ConfigSum() != tok.config {
			return &staleReviewError{name: doc.Name, config: true}
		}
		if err := tx.UpdateLockEntry(accepted, tok.was); errors.Is(err, edit.ErrLockChanged) {
			return &staleReviewError{name: doc.Name}
		} else if err != nil {
			return err
		}
		return nil
	}
	// A dismissed commit that the reviewed one continues is accepted with
	// it; a later one stays dismissed.
	id, remote, follows := update.StateKey(src)
	dismissed := state.Load().Get(id, remote, follows).Dismissed
	continues := dismissed != "" && dismissed != tok.commit && doc.r.IsAncestor(ctx, dismissed, tok.commit)
	// The state is written under the config's lock too, so that the
	// commit it records as replaced is the one the lock had.
	err = files.RunCommit(check, func(write func() error) error {
		if err := write(); err != nil {
			return err
		}
		stateErr = state.Update(id, remote, follows, func(e *state.Source) {
			// The head that a check found and the user dismissed stays
			// dismissed, also when the branch went back to it.
			if e.Dismissed == tok.commit || continues && e.Dismissed == dismissed && e.Dismissed != e.Head {
				e.Dismissed = ""
			}
			if doc.Kind == reviewUpdate {
				e.Previous = doc.Old
			}
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return stateErr, nil
}

// dismissCommit records commit of source src, whose accepted commit is
// accepted, as dismissed, unless a check found a newer commit since: then
// it returns that commit and changes nothing.
func dismissCommit(src *config.Source, commit, accepted string) (newer string, err error) {
	id, remote, follows := update.StateKey(src)
	return state.Dismiss(id, remote, follows, commit, accepted)
}

// CanDismiss reports whether the review's commit can be dismissed: a new
// commit of the source and ref the lock entry is about, as source update
// records a dismissal.
func (doc *reviewDoc) CanDismiss() bool { return doc.Kind == reviewUpdate && !doc.RefChanged }

// dismissReview dismisses the commit that doc reviewed; see dismissCommit.
func dismissReview(doc *reviewDoc) (newer string, err error) {
	if !doc.CanDismiss() {
		return "", errors.New("only a new commit of the accepted source and ref can be dismissed")
	}
	return dismissCommit(doc.Source, doc.Commit, doc.Old)
}

// dismissHead dismisses commit, which a check found for source name at
// remote that followed follows from the accepted commit accepted: Home's
// dismissal; see dismissCommit. It dismisses nothing when the source
// changed since.
func dismissHead(name, remote, follows, accepted, commit string) (newer string, err error) {
	env := loadEnv()
	src, e := env.Config.Source(name), env.Lock.Entry(name)
	if src == nil || src.Repo == "" || e == nil || !lock.Compare(e, src).Same() {
		return "", fmt.Errorf("%s has no accepted commit of what the config says it follows; review it", name)
	}
	if _, r, f := update.StateKey(src); r != remote || f != follows || e.Commit != accepted {
		return "", fmt.Errorf("%s changed since the update was found; nothing dismissed", name)
	}
	return dismissCommit(src, commit, e.Commit)
}

// appReview fetches source name and reviews it, for the app. The fetch,
// once it worked, counts as an update check of the source, as in source
// update; a fetch that fails or is cancelled records nothing. doc is nil
// when p is up to date. stateErr is a failed write of the check.
func appReview(ctx context.Context, name string) (p *prepared, doc *reviewDoc, stateErr, err error) {
	env := loadEnv()
	if err := env.Fatal(); err != nil {
		return nil, nil, nil, err
	}
	todo, err := repoSources(env, []string{name})
	if err != nil {
		return nil, nil, nil, err
	}
	cs := todo[0]
	if cs.State == catalog.NotHere {
		return nil, nil, nil, errors.New(cs.Why)
	}
	if p, err = prepareReview(ctx, env, cs); err != nil {
		return nil, nil, nil, err
	}
	stateErr = recordReview(p)
	if p.upToDate() {
		return p, nil, stateErr, nil
	}
	return p, buildReview(ctx, env, p, false), stateErr, nil
}

// recordReview records the fetch of p as an update check, with what
// source update records: the commit found, and for a branch with subdir
// the accepted commit when the commit changes nothing there. A rev has no
// checks.
func recordReview(p *prepared) error {
	src := p.cs.Source
	if !p.fetched || src.Ref.Kind == config.Rev {
		return nil
	}
	return recordFetch(src, p.commit, p.unchanged, p.started)
}

// checkNow runs the update check of source name now, as check-updates does,
// also when it has check-updates: false. It checks only a source that
// follows a branch or a tag, is on this machine, has no errors, and has a
// lock entry for what its config entry says. The result has the check's
// error, which the state records as a background check's; a check that ctx
// cancelled records nothing. err is a source that can't be checked, a
// cancelled check, or a failed state write.
func checkNow(ctx context.Context, name string) (update.Result, error) {
	env := loadEnv()
	if err := env.Fatal(); err != nil {
		return update.Result{}, err
	}
	src := env.Config.Source(name)
	switch {
	case src == nil:
		return update.Result{}, fmt.Errorf("no source named %s", name)
	case src.Repo == "":
		return update.Result{}, fmt.Errorf("%s is a dir source: it is read live and has no commits", name)
	case src.Ref.Kind == config.Rev:
		return update.Result{}, fmt.Errorf("%s is at a rev: it changes only when you edit rev", name)
	}
	if e := env.Lock.Entry(name); e == nil || !lock.Compare(e, src).Same() {
		return update.Result{}, fmt.Errorf("%s has no accepted commit of what the config says; review it", name)
	}
	if cs := env.Catalog.Source(name); cs != nil && cs.State == catalog.Broken {
		return update.Result{}, errors.New("the source has errors; see ctxtra doctor")
	}
	check, ok := update.SourceOf(src, env.Lock)
	if !ok {
		if cs := env.Catalog.Source(name); cs != nil && cs.Why != "" {
			return update.Result{}, errors.New(cs.Why)
		}
		return update.Result{}, fmt.Errorf("the source %s has errors; see ctxtra doctor", name)
	}
	return update.CheckNow(ctx, check)
}
