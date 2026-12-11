package cli

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ctxtra/ctxtra/internal/catalog"
	"github.com/ctxtra/ctxtra/internal/config"
	"github.com/ctxtra/ctxtra/internal/fsutil"
	"github.com/ctxtra/ctxtra/internal/manifest"
	"github.com/ctxtra/ctxtra/internal/resolve"
	"github.com/ctxtra/ctxtra/internal/skillmap"
	"github.com/ctxtra/ctxtra/internal/source"
	"github.com/ctxtra/ctxtra/internal/yamlx"
)

// used is what the config takes from one commit of a source: files and
// skill folders, relative to the source's top, slash-separated.
type used struct {
	files map[string]bool
	dirs  []string
	// errors are the errors of the entries that read the source, each
	// once; by are the bindings whose entries have each.
	errors []string
	by     map[string][]string
	// named are the bindings that name each of the source's collections,
	// directly or in the config's own collections, and using those that
	// use each, nested ones included; by the collection's name.
	named, using useMap
	// sets are the bindings that use each of the source's repo sets in
	// location, by the set's name; excluding those that use it in a !
	// entry.
	sets, excluding useMap
}

// useMap is the bindings that use each collection, by its name.
type useMap map[string][]string

// add records that binding uses colls.
func (m useMap) add(colls []string, binding string) {
	for _, c := range colls {
		if !slices.Contains(m[c], binding) {
			m[c] = append(m[c], binding)
		}
	}
}

func (u *used) has(p string) bool {
	return u.files[p] || slices.ContainsFunc(u.dirs, func(d string) bool { return d == "." || strings.HasPrefix(p, d+"/") })
}

func (u *used) includeTargets(snap *source.Snapshot) {
	useLink := func(name string) { u.files[name] = true }
	for file := range maps.Clone(u.files) {
		u.files[snap.TracePath(file, useLink)] = true
	}
	for _, dir := range u.dirs {
		if target := snap.TracePath(dir, useLink); target != dir {
			u.dirs = append(u.dirs, target)
		}
	}
	files, dirs := snap.LinkTargets(u.dirs, useLink)
	for _, file := range files {
		u.files[file] = true
	}
	u.dirs = append(u.dirs, dirs...)
}

// reviewTop is the folder that the paths of source name start from in the
// review's messages, the same for both commits; it doesn't exist.
func reviewTop(name string) string {
	return filepath.Join(string(filepath.Separator), "ctxtra-review", name)
}

// usedFrom is what the bindings of env take from source name in cat, under
// any conditions: its manifest, and every file and skill folder that their
// entries of the source reference after their ! entries, before content
// reads and limits filter them, with the errors a session would report for
// those entries.
func usedFrom(env *resolve.Env, cat *catalog.Catalog, name string) *used {
	u := &used{files: map[string]bool{manifest.FileName: true}, named: useMap{}, using: useMap{}, sets: useMap{}, excluding: useMap{}}
	alone := *env
	alone.Catalog = cat
	for _, b := range env.Config.Bindings {
		if b.Broken() {
			continue
		}
		ref := alone.Referenced(b, name)
		if b.Location != nil {
			for _, e := range b.Location.RepoSets {
				switch {
				case e.Err != nil || !e.InSource || e.Source != name:
				case e.Not:
					u.excluding.add([]string{e.Value}, b.Name)
				default:
					u.sets.add([]string{e.Value}, b.Name)
				}
			}
		}
		u.named.add(ref.Named, b.Name)
		u.using.add(ref.Used, b.Name)
		for _, it := range ref.Files {
			u.files[it.Rel] = true
		}
		for _, it := range ref.Skills {
			u.dirs = append(u.dirs, it.Rel)
		}
		for _, e := range ref.Errors {
			who := b.Name
			if e.File != env.Path && !partUsed(b, ref, name, e.Err.Part) {
				who = ""
			}
			u.addError(reviewError(env, name, e), who)
		}
	}
	return u
}

// partUsed reports whether binding b, which takes ref from source name,
// uses part of the source's manifest: a collection or a repo set.
func partUsed(b *config.Binding, ref resolve.Reference, name string, part yamlx.Part) bool {
	switch part.Kind {
	case "collection":
		return slices.Contains(ref.Used, part.Name) || slices.Contains(ref.Named, part.Name)
	case "repo set":
		return b.Location != nil && slices.ContainsFunc(b.Location.RepoSets, func(e config.Entry) bool {
			return e.InSource && e.Source == name && e.Value == part.Name
		})
	}
	return false
}

// reviewError is e in the review of source name: the config's own errors
// without its file name, and paths in the source as SOURCE:PATH.
func reviewError(env *resolve.Env, name string, e *catalog.Error) string {
	msg := e.Err.Error()
	if e.File != env.Path {
		msg = e.Error()
	}
	return strings.ReplaceAll(msg, reviewTop(name)+string(filepath.Separator), name+":")
}

// addOffered adds what the collections of source name's manifest in cat
// offer, each read by itself, and their errors.
func (u *used) addOffered(env *resolve.Env, cat *catalog.Catalog, name string) {
	m, _ := cat.Manifest(cat.Source(name))
	if m == nil {
		return
	}
	for _, c := range m.Collections {
		x, ok := cat.Collection(name, c.Name)
		if !ok {
			continue
		}
		for _, it := range x.Files {
			if it.Source == name {
				u.files[it.Rel] = true
			}
		}
		for _, it := range x.Skills {
			if it.Source == name {
				u.dirs = append(u.dirs, it.Rel)
			}
		}
		for _, e := range x.Errors {
			u.addError(reviewError(env, name, e), "")
		}
	}
}

// addError records error msg of binding, "" for none.
func (u *used) addError(msg, binding string) {
	if !slices.Contains(u.errors, msg) {
		u.errors = append(u.errors, msg)
	}
	if binding == "" {
		return
	}
	if u.by == nil {
		u.by = map[string][]string{}
	}
	if !slices.Contains(u.by[msg], binding) {
		u.by[msg] = append(u.by[msg], binding)
	}
}

// storedSkills is the skill map that ctxtra's store keeps for commit of
// source cs, nil when it has none: the review uses it, as sessions will
// once the commit is accepted.
func storedSkills(cs *catalog.Source, commit string) *skillmap.Map {
	m, err := skillmap.Read(source.GenDir(resolve.RemoteOf(cs.Source), config.CleanSubdir(cs.Subdir), commit))
	if err != nil {
		return nil
	}
	return m
}

// newErrors are the errors of now that before doesn't have, of a source,
// with the bindings they affect when the error doesn't name them. An error
// that before has too is new for the bindings it didn't affect before.
func newErrors(now, before *used) []string {
	var out []string
	for _, e := range now.errors {
		bs := now.by[e]
		if slices.Contains(before.errors, e) {
			bs = slices.DeleteFunc(slices.Clone(bs), func(b string) bool { return slices.Contains(before.by[e], b) })
			if len(bs) == 0 {
				continue
			}
		}
		if len(bs) > 0 && !slices.ContainsFunc(bs, func(b string) bool { return strings.Contains(e, "binding "+b+":") }) {
			e += " (" + bindingNames(bs) + ")"
		}
		out = append(out, e)
	}
	return out
}

// review starts doc with what changes in source cs from its accepted commit
// doc.Old to doc.Commit, whose files are in was and now, or from nothing
// when doc.Old is "": files the config uses (with either commit) in full,
// every other changed file by name, new errors of the entries that use the
// source, its MCP servers, and content warnings for the added lines shown.
// With full, every changed file in full. It reads only ctxtra's copy of the
// repository in the cache. It stops at the first error, in doc.Err. The
// diffs follow with nextDiff.
func (doc *reviewDoc) review(ctx context.Context, env *resolve.Env, cs *catalog.Source, was, now *source.Snapshot, full bool) {
	name, subdir := cs.Name, config.CleanSubdir(cs.Subdir)
	old, commit, r := doc.Old, doc.Commit, doc.r
	base, head := emptyTree(commit), source.Treeish(commit, subdir)
	if old != "" {
		base = source.Treeish(old, subdir)
	}
	doc.base, doc.head = base, head
	changes, err := r.Changes(ctx, base, head)
	if err != nil {
		doc.Err = err
		return
	}
	top := reviewTop(name)
	after := env.Catalog.WithFiles(name, now, top).WithSkillMap(name, storedSkills(cs, commit))
	u, bu := usedFrom(env, after, name), &used{}
	if old == "" {
		// Reviewed from nothing, as source add shows a source.
		u.addOffered(env, after, name)
	}
	logicalFiles, logicalDirs := maps.Clone(u.files), slices.Clone(u.dirs)
	u.includeTargets(now)
	var before *catalog.Catalog
	if old != "" {
		before = env.Catalog.WithFiles(name, was, top).WithSkillMap(name, storedSkills(cs, old))
		bu = usedFrom(env, before, name)
		bu.includeTargets(was)
	}
	for f := range bu.files {
		u.files[f] = true
	}
	for c, bs := range bu.named {
		for _, b := range bs {
			u.named.add([]string{c}, b)
		}
	}
	for c, bs := range bu.using {
		for _, b := range bs {
			u.using.add([]string{c}, b)
		}
	}
	u.dirs = append(u.dirs, bu.dirs...)
	doc.stage = stageFiles
	for _, e := range newErrors(u, bu) {
		doc.note(reviewNote{Kind: noteError, Severity: "error", Text: e}, true)
	}
	if before != nil {
		doc.collectionChanges(u, before, after)
	}
	doc.setChanges(u, before, after)
	for _, n := range mcpNotes(name, before, after) {
		doc.note(n, false)
	}

	changedLink := false
	for _, c := range changes {
		used := u.has(c.Path)
		if full || used {
			doc.Files = append(doc.Files, reviewFile{Change: c})
			changedLink = changedLink || used && (c.OldMode == "120000" || c.NewMode == "120000")
		} else {
			doc.Other = append(doc.Other, reviewFile{Change: c})
		}
	}
	switch {
	case len(changes) == 0 && subdir != "":
		doc.Summary = nothingUnderSubdir
	case len(changes) == 0:
		doc.Summary = noFilesChanged
	case len(doc.Files) == 0:
		doc.Summary = noUsedChanges
	}
	// Content warnings for the regular files shown. URLs that the accepted
	// commit has in the files used or shown are not new.
	cc := newContentCheck(name, &doc.diags)
	check := map[string]bool{}
	byPath := map[string]*reviewFile{}
	for i := range doc.Files {
		f := &doc.Files[i]
		f.NewExec = cc.newExecutable(f.Change)
		check[f.Path] = regular(f.NewMode)
		byPath[f.Path] = f
	}
	for i := range doc.Other {
		doc.Other[i].NewExec = cc.newExecutable(doc.Other[i].Change)
	}
	if old != "" {
		known := u
		if changedLink {
			known = bu
		}
		cc.known(was, func(p string) bool { return known.has(p) || byPath[p] != nil })
	}
	doc.work = &reviewWork{cc: cc, was: was, now: now, check: check, byPath: byPath,
		files: logicalFiles, dirs: logicalDirs, changes: changes, changedLink: changedLink}
}

// reviewWork is what the review's diffs still need.
type reviewWork struct {
	cc          *contentCheck
	was, now    *source.Snapshot
	check       map[string]bool
	byPath      map[string]*reviewFile
	files       map[string]bool
	dirs        []string
	changes     []source.Change
	changedLink bool
	next        int // the next batch
}

// nextDiff reads the next batch of the diffs of the files shown, checks it
// for content warnings and returns its text. The batches keep a large skill
// from running git once per file. After the last batch, it checks the files
// that changed links reach and returns ok false. A failure stops the
// review: doc.Err.
func (doc *reviewDoc) nextDiff(ctx context.Context) (d string, ok bool) {
	w := doc.work
	if w == nil {
		return "", false
	}
	if start := w.next * diffBatch; start < len(doc.Files) {
		batch := doc.Files[start:min(start+diffBatch, len(doc.Files))]
		d, err := reviewDiff(ctx, doc.r, doc.base, doc.head, filePaths(batch)...)
		if err != nil {
			doc.Err, doc.work = err, nil
			return "", false
		}
		w.cc.checkDiff(d, w.next, w.now, w.check, w.byPath)
		for i := range batch {
			batch[i].loaded = true
		}
		w.next++
		return d, true
	}
	doc.work = nil
	if w.was != nil && w.changedLink {
		if err := doc.linkedTargets(w.cc, w.was, w.now, w.files, w.dirs, w.changes); err != nil {
			doc.Err = err
			return "", false
		}
	}
	doc.stage = stageDone
	return "", false
}

// linkedTargets adds the newly reached content that a Git diff of the link
// itself cannot show.
func (doc *reviewDoc) linkedTargets(c *contentCheck, was, now *source.Snapshot, files map[string]bool, dirs []string, changes []source.Change) error {
	shown := map[string]bool{}
	changedLinks := map[string]bool{}
	for _, change := range changes {
		if change.Status == 'A' && regular(change.NewMode) {
			shown[change.Path] = true
		}
		if change.NewMode == "120000" || change.OldMode == "120000" {
			changedLinks[change.Path] = true
		}
	}
	show := func(name string) error {
		next, ok := now.File(name)
		if !ok || next.Path == name || shown[next.Path] {
			return nil
		}
		prev, _ := was.File(name)
		if prev.Path == next.Path || prev.OID == next.OID && prev.Exec == next.Exec {
			return nil
		}
		data, err := now.ReadFile(name)
		if err != nil {
			return err
		}
		shown[next.Path] = true
		doc.Linked = append(doc.Linked, c.linkedFile(name, prev, next, data))
		return nil
	}
	for _, file := range slices.Sorted(maps.Keys(files)) {
		if err := show(file); err != nil {
			return err
		}
	}
	left := fsutil.MaxTraversalEntries
	dirs = slices.Compact(slices.Sorted(slices.Values(dirs)))
	affected := map[string]bool{}
	for _, dir := range dirs {
		target := now.CanonicalPath(dir)
		if was.CanonicalPath(dir) == target {
			hasChange, known := affected[target]
			if !known {
				now.LinkTargets([]string{target}, func(link string) {
					hasChange = hasChange || changedLinks[link]
				})
				affected[target] = hasChange
			}
			if !hasChange {
				continue
			}
		}
		inventory, err := now.Inventory(dir, &left, false)
		if err != nil {
			return fmt.Errorf("reviewing linked skill files: %w", err)
		}
		for _, file := range inventory.Files {
			if err := show(file); err != nil {
				return err
			}
		}
	}
	return nil
}

// collectionChanges reports, for each collection of source name that the
// bindings use with either commit, nested ones included, whether the new
// commit removes it, and for each that they name, what it newly adds:
// servers, skills and files.
func (doc *reviewDoc) collectionChanges(u *used, before, after *catalog.Catalog) {
	name := doc.Name
	m, _ := after.Manifest(after.Source(name))
	by := func(bindings []string) string {
		if len(bindings) > 1 {
			return "bindings " + strings.Join(bindings, ", ") + " use it"
		}
		return "binding " + bindings[0] + " uses it"
	}
	for _, c := range slices.Sorted(maps.Keys(u.using)) {
		if m == nil || m.Collection(c) == nil {
			doc.note(reviewNote{Kind: noteCollection, Severity: "warning", Text: fmt.Sprintf("collection %s is removed; %s", c, by(u.using[c]))}, true)
		}
	}
	for _, c := range slices.Sorted(maps.Keys(u.named)) {
		// A removed collection is reported above; one with errors, by the
		// review's errors.
		now, ok := after.Collection(name, c)
		if !ok {
			continue
		}
		was, _ := before.Collection(name, c)
		if was == nil {
			was = &catalog.Expansion{}
		}
		var added []string
		for _, srv := range now.Servers {
			if !slices.ContainsFunc(was.Servers, func(o catalog.Server) bool { return o.ID == srv.ID }) {
				added = append(added, "MCP server "+strings.TrimPrefix(srv.ID, name+":"))
			}
		}
		for _, l := range []struct {
			what     string
			now, was []catalog.Item
		}{{"skill", now.Skills, was.Skills}, {"file", now.Files, was.Files}} {
			for _, it := range l.now {
				if !slices.ContainsFunc(l.was, func(o catalog.Item) bool { return o.Ref() == it.Ref() }) {
					added = append(added, l.what+" "+it.Rel)
				}
			}
		}
		if len(added) > 0 {
			doc.note(reviewNote{Kind: noteCollection, Severity: "notice",
				Text: fmt.Sprintf("collection %s newly adds %s; %s", c, strings.Join(added, ", "), by(u.named[c]))}, true)
		}
	}
}

// setChanges reports, for each repo set of source name that the bindings
// use in location, whether the new commit removes it, or the entries it
// adds to or removes from it, and warns about added entries that match
// every repository of a host. A set that the accepted commit's errors
// left out adds all its entries. before is nil for a review from nothing.
func (doc *reviewDoc) setChanges(u *used, before, after *catalog.Catalog) {
	name := doc.Name
	sets := func(cat *catalog.Catalog) map[string]*config.RepoSet {
		out := map[string]*config.RepoSet{}
		if cat == nil {
			return out
		}
		if m, _ := cat.Manifest(cat.Source(name)); m != nil {
			for _, set := range m.RepoSets {
				out[set.Name] = set
			}
		}
		return out
	}
	was, now := sets(before), sets(after)
	report := func(severity, msg string) {
		doc.note(reviewNote{Kind: noteRepoSet, Severity: severity, Text: msg}, true)
	}
	names := slices.Sorted(maps.Keys(u.sets))
	for c := range u.excluding {
		if !slices.Contains(names, c) {
			names = append(names, c)
		}
	}
	slices.Sort(names)
	for _, c := range names {
		users := setUsers(u.sets[c], u.excluding[c])
		set := now[c]
		if set == nil {
			var after []string
			if len(u.sets[c]) > 0 {
				after = append(after, "it matches nothing for "+strings.Join(u.sets[c], ", "))
			}
			if len(u.excluding[c]) > 0 {
				after = append(after, strings.Join(u.excluding[c], ", ")+" "+verb(u.excluding[c], "is", "are")+" left out")
			}
			report("warning", fmt.Sprintf("repo set %s is removed; %s; once the commit is accepted, %s", c, users, strings.Join(after, " and ")))
			continue
		}
		// A set with errors that leave it out is reported by the review's
		// errors.
		if set.Broken() {
			continue
		}
		// An accepted set with errors that leave it out matched nothing:
		// each of its entries is new now.
		old, readable := setEntryTexts(was[c]), ""
		if was[c] != nil && was[c].Broken() {
			old, readable = nil, "can be read now and "
		}
		var added, removed []string
		for _, e := range set.Entries {
			if t := repoEntryText(e); !slices.Contains(old, t) {
				added = append(added, t)
			}
		}
		for _, t := range old {
			if !slices.Contains(setEntryTexts(set), t) {
				removed = append(removed, t)
			}
		}
		var change []string
		if len(added) > 0 {
			change = append(change, "adds "+strings.Join(added, ", "))
		}
		if len(removed) > 0 {
			change = append(change, "removes "+strings.Join(removed, ", "))
		}
		if len(change) > 0 {
			report("notice", fmt.Sprintf("repo set %s %s%s; %s", c, readable, strings.Join(change, " and "), users))
		}
		for _, e := range set.Entries {
			if host, ok := wholeHost(e); ok && slices.Contains(added, repoEntryText(e)) {
				report("warning", fmt.Sprintf("repo set %s: %s matches every repository on %s; %s", c, e.Text, host, users))
			}
		}
	}
}

// setUsers names the bindings that use a set and those that exclude it.
func setUsers(using, excluding []string) string {
	var parts []string
	if len(using) > 0 {
		parts = append(parts, bindingNames(using)+" "+verb(using, "uses", "use")+" it")
	}
	if len(excluding) > 0 {
		parts = append(parts, bindingNames(excluding)+" "+verb(excluding, "excludes", "exclude")+" it")
	}
	return strings.Join(parts, ", ")
}

func bindingNames(bindings []string) string {
	if len(bindings) > 1 {
		return "bindings " + strings.Join(bindings, ", ")
	}
	return "binding " + bindings[0]
}

func verb(subjects []string, one, many string) string {
	if len(subjects) > 1 {
		return many
	}
	return one
}

// setEntryTexts are the entries of set as repoEntryText writes them; none for
// a nil set.
func setEntryTexts(set *config.RepoSet) []string {
	if set == nil {
		return nil
	}
	var out []string
	for _, e := range set.Entries {
		out = append(out, repoEntryText(e))
	}
	return out
}

// repoEntryText is a set's entry as one line: the repository, with its
// subdirs when it has any.
func repoEntryText(e config.RepoEntry) string {
	if e.Subdirs == nil {
		return e.Text
	}
	var subs []string
	for _, sub := range e.Subdirs {
		subs = append(subs, sub.Text)
	}
	return e.Text + " (subdirs " + strings.Join(subs, ", ") + ")"
}

// wholeHost reports whether e is a positive entry of the form HOST/**,
// which matches every repository of HOST.
func wholeHost(e config.RepoEntry) (string, bool) {
	if e.Err != nil || e.Not {
		return "", false
	}
	host, rest, ok := strings.Cut(config.RepoID(e.Repo), "/")
	return host, ok && rest == "**"
}

// regular reports whether a git mode is a regular file's.
func regular(mode string) bool { return mode == "100644" || mode == "100755" }

// emptyTree is git's empty tree in the object format of commit: the base of
// the review of a source's first commit. Git knows it without the object.
func emptyTree(commit string) string {
	if len(commit) == 64 {
		return "6ef19b41225c5369f1c104d45d8d85efa9b057b53b14b4b9b939dd74decc5321"
	}
	return "4b825dc642cb6eb9a060e54bf8d69288fbee4904"
}

// describeChange is one line about a changed file that isn't shown in full.
func describeChange(c source.Change) string {
	mode := func(m string) string {
		switch m {
		case "100755":
			return "executable"
		case "120000":
			return "symlink (left out)"
		case "160000":
			return "submodule (left out)"
		}
		return ""
	}
	note := ""
	switch c.Status {
	case 'A':
		note = mode(c.NewMode)
		return strings.TrimSpace(fmt.Sprintf("added    %s  %s", c.Path, note))
	case 'D':
		return "removed  " + c.Path
	}
	if c.OldMode != c.NewMode {
		note = fmt.Sprintf("mode %s -> %s", strings.TrimPrefix(c.OldMode, "100"), strings.TrimPrefix(c.NewMode, "100"))
		if m := mode(c.NewMode); m != "" {
			note += ", now " + m
		}
	}
	if c.SameContent {
		return "mode     " + c.Path + "  " + note
	}
	return strings.TrimSpace("changed  " + c.Path + "  " + note)
}
