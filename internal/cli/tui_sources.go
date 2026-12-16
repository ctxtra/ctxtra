package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/ctxtra/ctxtra/internal/catalog"
	"github.com/ctxtra/ctxtra/internal/config"
	"github.com/ctxtra/ctxtra/internal/edit"
	"github.com/ctxtra/ctxtra/internal/lock"
	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/resolve"
	"github.com/ctxtra/ctxtra/internal/risk"
	"github.com/ctxtra/ctxtra/internal/source"
	"github.com/ctxtra/ctxtra/internal/state"
	"github.com/ctxtra/ctxtra/internal/trust"
	"github.com/ctxtra/ctxtra/internal/tui"
	"github.com/ctxtra/ctxtra/internal/update"
	"github.com/ctxtra/ctxtra/internal/yamlx"
)

// sourcesData is the app's Sources part of the snapshot: each source of
// the config with what source list knows of it, what its manifest gives
// and the bindings that use it. It reads local files only.
func (b tuiBackend) sourcesData(env *resolve.Env) tui.SourcesData {
	var out tui.SourcesData
	st := state.Load()
	trusted, trustErr := state.LoadTrusted()
	for _, cs := range env.Catalog.Sources() {
		src := cs.Source
		// A name the config can't use is kept as written: escaped.
		r := tui.Source{Name: tui.NewLine(src.Name).String(), Dir: src.Dir != "", Why: tui.NewLine(withoutCommand(cs.Why))}
		u := env.Config.SourceUses(src.Name)
		r.Removal = removal(src, u)
		for _, b := range u.Bindings {
			r.UsedBy = append(r.UsedBy, tui.NewLine(b))
		}
		if cs.State == catalog.Active {
			r.Manifest, r.Gives = gives(env, cs)
			r.Readable = true
		}
		switch cs.State {
		case catalog.Broken:
			r.State = tui.SourceBroken
		case catalog.NotHere:
			r.State = tui.SourceNotHere
		}
		if r.Dir {
			r.Location, r.Follows = tui.NewLine(src.Dir), tui.NewLine("live")
			switch cs.State {
			case catalog.Active:
				r.State = tui.SourceLive
			case catalog.Inactive:
				r.State = dirTrust(env, src, trusted, trustErr)
			}
			out.Sources = append(out.Sources, r)
			continue
		}
		r.Location, r.Follows, r.Rev = tui.NewLine(src.Repo), tui.NewLine(src.Ref.String()), src.Ref.Kind == config.Rev
		e := env.Lock.Entry(src.Name)
		same := e != nil && lock.Compare(e, src).Same()
		// Downloaded as source list says it.
		missing := false
		if e != nil {
			r.Accepted = tui.NewLine(source.Short(e.Commit))
			missing = !source.Has(resolve.RemoteOf(&config.Source{Repo: e.Repo}), config.CleanSubdir(e.Subdir), e.Commit)
		}
		r.Readable = r.Readable && !missing
		switch {
		case cs.State == catalog.Broken || cs.State == catalog.NotHere:
		case same && missing:
			r.State, r.Missing = tui.SourceNotDownloaded, true
		case cs.State != catalog.Inactive:
		case !env.Lock.Readable() || same:
			r.State = tui.SourceInactive
		default:
			r.State = tui.SourceToReview
		}
		if !same || r.Rev || r.State == tui.SourceBroken || r.State == tui.SourceNotHere || r.State == tui.SourceInactive {
			out.Sources = append(out.Sources, r)
			continue
		}
		r.ChecksOff = src.CheckUpdates != nil && !*src.CheckUpdates
		_, r.CanCheck = update.SourceOf(src, env.Lock)
		s := st.Get(update.StateKey(src))
		r.Checked = s.Checked
		if s.Dismissed != "" && s.Dismissed != e.Commit {
			r.Dismissed = tui.NewLine(source.Short(s.Dismissed))
		}
		if s.Error != "" {
			r.CheckErr, r.CheckFailed = tui.NewLine(s.Error), s.Attempt
		}
		if s.New(e.Commit) {
			_, remote, follows := update.StateKey(src)
			r.Head, r.HeadToken = tui.NewLine(source.Short(s.Head)), headToken{remote, follows, e.Commit, s.Head}
		}
		switch {
		case r.State == tui.SourceNotDownloaded:
		case !r.Head.Empty():
			r.State = tui.SourceUpdate
		case !r.CheckErr.Empty():
			r.State = tui.SourceCheckFailed
		}
		out.Sources = append(out.Sources, r)
	}
	return out
}

// dirTrust is the state of dir source src that isn't read: one to trust
// when its repository's remotes aren't the trusted ones, and only that
// keeps it from being read.
func dirTrust(env *resolve.Env, src *config.Source, trusted []state.Trusted, trustErr error) tui.SourceState {
	real := paths.Real(filepath.Clean(paths.Expand(src.Dir)))
	_, remotes, err := trust.Remotes(real)
	if err != nil || len(remotes) == 0 || trustErr != nil || env.Catalog.Route(src.Name) != "" {
		return tui.SourceInactive
	}
	was, ok := state.TrustedRemotes(trusted, real)
	switch {
	case !ok:
		return tui.SourceToTrust
	case !slices.Equal(was, remotes):
		return tui.SourceTrustAgain
	}
	return tui.SourceInactive
}

// gives is what the manifest of active source cs offers: its collections,
// repo sets and MCP servers. ok is false when it has no manifest.
func gives(env *resolve.Env, cs *catalog.Source) (ok bool, out []tui.Line) {
	m, _ := env.Catalog.Manifest(cs)
	if m == nil {
		return false, nil
	}
	add := func(one, many string, names []string) {
		switch len(names) {
		case 0:
		case 1:
			out = append(out, tui.NewLine(one+" "+names[0]))
		default:
			out = append(out, tui.NewLine(many+" "+strings.Join(names, ", ")))
		}
	}
	var colls, sets, servers []string
	for _, c := range m.Collections {
		colls = append(colls, c.Name)
	}
	for _, s := range m.RepoSets {
		sets = append(sets, s.Name)
	}
	for _, s := range m.MCPServers {
		servers = append(servers, s.Name)
	}
	add("collection", "collections", colls)
	add("repo set", "repo sets", sets)
	add("server", "servers", servers)
	return true, out
}

// removal is u as the app shows it.
func removal(src *config.Source, u *config.SourceUses) tui.SourceRemoval {
	def := *src
	def.Pos, def.Errs = yamlx.Pos{}, nil
	r := tui.SourceRemoval{Location: tui.NewLine(src.Repo + src.Dir), Dir: src.Dir != "", Token: removalToken{def, u}}
	for _, p := range u.Parts {
		part := tui.RemovalPart{What: tui.NewLine(p.Section.Kind() + " " + p.Name), Why: tui.NewLine(p.Why)}
		for _, e := range p.Entries {
			part.Entries = append(part.Entries, tui.NewLine(e.Key+" "+e.Text))
		}
		r.Parts = append(r.Parts, part)
	}
	return r
}

// removalToken is what a remove from the app checks again under the
// config's lock: the source as the config defines it, and its uses.
type removalToken struct {
	src  config.Source
	uses *config.SourceUses
}

// errRemovalChanged stops a remove whose source or uses changed since the
// app showed them.
var errRemovalChanged = errors.New("the source or what removing it takes out changed")

// RemoveSource removes source name and its uses, as source remove does,
// when the source and its uses under the config's lock are still those of
// r; otherwise it removes nothing and returns them. Then it cleans the
// store.
func (b tuiBackend) RemoveSource(_ context.Context, name string, r *tui.SourceRemoval) (*tui.SourceRemoval, error) {
	var out bytes.Buffer
	s := newSources(IO{In: strings.NewReader(""), Out: &out, Err: &out})
	var fresh *tui.SourceRemoval
	err := s.write(func(tx *edit.Tx) error {
		c := config.Parse(tx.Config.Bytes(), s.files.Options)
		src := c.Source(name)
		if src == nil {
			return fmt.Errorf("the config has no source %s", name)
		}
		if now := removal(src, c.SourceUses(name)); !reflect.DeepEqual(now.Token, r.Token) {
			f := now
			fresh = &f
			return errRemovalChanged
		}
		_, err := removeUses(tx, s.files.Options, name)
		return err
	})
	switch {
	case fresh != nil:
		return fresh, nil
	case err != nil:
		return nil, err
	}
	s.cleanStore()
	return nil, nil
}

// SourceSkills is what source skills NAME lists.
func (b tuiBackend) SourceSkills(_ context.Context, name string) (*tui.SourceOffer, error) {
	env := loadEnv()
	if err := env.Fatal(); err != nil {
		return nil, err
	}
	skills, diags, err := sourceSkills(env, name)
	if err != nil {
		return nil, errors.New(withoutCommand(err.Error()))
	}
	out := &tui.SourceOffer{}
	for _, sk := range skills {
		out.Skills = append(out.Skills, tui.OfferedSkill{Name: tui.NewLine(sk.Name), Description: tui.NewLine(sk.Description)})
	}
	for _, d := range diags {
		out.Notes = append(out.Notes, tui.OfferNote{Severity: severities[d.Severity], Text: tui.NewLine(withoutCommand(d.Message))})
	}
	return out, nil
}

// Review fetches source name and reviews it; see appReview.
func (b tuiBackend) Review(ctx context.Context, name string) (*tui.Review, error) {
	p, doc, _, err := appReview(ctx, name)
	if err != nil {
		return nil, err
	}
	src := p.cs.Source
	r := &tui.Review{Name: src.Name, Repo: tui.NewLine(src.Repo), Follows: tui.NewLine(src.Ref.String()), Commit: tui.NewLine(source.Short(p.commit))}
	if p.old != "" {
		r.Old = tui.NewLine(source.Short(p.old))
	}
	if doc == nil {
		r.UpToDate, r.Subdir = true, tui.NewLine(config.CleanSubdir(src.Subdir))
		if p.unchanged != "" {
			r.Unchanged, r.ForcePushed = true, p.forcePushed(ctx)
		}
		return r, nil
	}
	return reviewView(doc), nil
}

// reviewView is doc as the app shows it.
func reviewView(doc *reviewDoc) *tui.Review {
	src := doc.Source
	r := &tui.Review{
		Name: doc.Name, Repo: tui.NewLine(src.Repo), Follows: tui.NewLine(src.Ref.String()), Commit: tui.NewLine(source.Short(doc.Commit)),
		RefChanged: doc.RefChanged, TagMoved: doc.TagMoved, ForcePushed: doc.ForcePushed,
		Changed: len(doc.Files) + len(doc.Other), CanDismiss: doc.CanDismiss(), Token: doc,
		Subdir: tui.NewLine(config.CleanSubdir(src.Subdir)),
	}
	if doc.Old != "" {
		r.Old = tui.NewLine(source.Short(doc.Old))
	}
	switch doc.Kind {
	case reviewFirst:
		r.Kind = tui.ReviewFirst
	case reviewNewSource:
		r.Kind = tui.ReviewNewSource
		was := doc.Was
		r.Was = tui.NewLine(describeEntry(&config.Source{Repo: was.Repo, Ref: was.Ref, Subdir: was.Subdir}) + " at " + source.Short(was.Commit))
	}
	if doc.RefChanged {
		r.WasRef = tui.NewLine(doc.Was.Ref.String())
	}
	for _, n := range doc.Notes {
		note := tui.ReviewNote{Severity: severities[n.Severity], Text: tui.NewText(n.Text)}
		if n.Kind == noteDefinition {
			note.Definition = tui.NewText(n.Definition)
		}
		r.Notes = append(r.Notes, note)
	}
	switch doc.Summary {
	case nothingUnderSubdir:
		r.Summary = tui.NewLine("Nothing changed under " + config.CleanSubdir(src.Subdir) + ".")
	case noFilesChanged:
		r.Summary = tui.NewLine("No files changed.")
	case noUsedChanges:
		r.Summary = tui.NewLine("No changes in files you use.")
	}
	for _, f := range doc.Files {
		r.Files = append(r.Files, tui.ReviewFile{Path: tui.NewLine(f.Path), Status: f.Status, Added: f.Added, Removed: f.Removed,
			Warnings: len(f.Warnings), Note: tui.NewLine(f.Note), NewExec: f.NewExec})
	}
	for _, f := range doc.Linked {
		r.Files = append(r.Files, tui.ReviewFile{Path: tui.NewLine(f.Name), Target: tui.NewLine(f.Target), Status: 'A', Linked: true,
			Warnings: len(f.Warnings), Note: tui.NewLine(f.Note), NewExec: f.NewExec})
	}
	for _, f := range doc.Other {
		r.Other = append(r.Other, tui.ReviewFile{Path: tui.NewLine(f.Path), Status: f.Status, Describe: tui.NewLine(describeChange(f.Change)), NewExec: f.NewExec})
	}
	if doc.Err != nil {
		r.Err = tui.NewLine(doc.Err.Error())
	}
	return r
}

var severities = map[string]tui.Severity{"notice": tui.Notice, "warning": tui.Warning, "error": tui.Error}

// reviewOf is the review that r shows.
func reviewOf(r *tui.Review) (*reviewDoc, error) {
	d, ok := r.Token.(*reviewDoc)
	if !ok {
		return nil, errors.New("not a review of this app")
	}
	return d, nil
}

// FileDiff reads the diff of the file i of r again from the cache: a
// changed file's diff, or the whole text that a changed link reaches.
func (b tuiBackend) FileDiff(ctx context.Context, r *tui.Review, i int) ([]tui.DiffLine, error) {
	d, err := reviewOf(r)
	if err != nil {
		return nil, err
	}
	if i < len(d.Files) {
		text, err := d.fileDiff(ctx, i)
		if err != nil {
			return nil, err
		}
		return diffLines(text, &d.Files[i]), nil
	}
	i -= len(d.Files)
	if i >= len(d.Linked) {
		return nil, fmt.Errorf("no file %d in the review", i)
	}
	f := d.Linked[i]
	if !f.Checked {
		return nil, nil
	}
	data, err := d.linkedText(ctx, i)
	if err != nil {
		return nil, err
	}
	var out []tui.DiffLine
	n := 0
	for line := range strings.SplitAfterSeq(string(data), "\n") {
		if line == "" {
			break
		}
		n++
		out = append(out, tui.DiffLine{Kind: tui.DiffAdded, New: n, Text: diffText(strings.TrimSuffix(line, "\n")), Warnings: lineWarnings(f.Warnings, n)})
	}
	return out, nil
}

// diffLines are the lines of diff d of file f, as the app shows them,
// with f's content warnings under the lines they are about, in the first
// section about f, as source update prints them. git's own headers are
// left out: the app names the file.
func diffLines(d string, f *reviewFile) []tui.DiffLine {
	var out []tui.DiffLine
	shown, plain := false, false
	walkDiff(d, func(l diffLine) {
		t := strings.TrimSuffix(l.text, "\n")
		switch {
		case l.header:
			if l.path == f.Path {
				plain, shown = shown, true
			}
		case l.added:
			dl := tui.DiffLine{Kind: tui.DiffAdded, New: l.new, Text: diffText(t[1:])}
			if l.path == f.Path && !plain {
				dl.Warnings = lineWarnings(f.Warnings, l.line)
			}
			out = append(out, dl)
		case l.removed:
			out = append(out, tui.DiffLine{Kind: tui.DiffRemoved, Old: l.old, Text: diffText(t[1:])})
		case l.context:
			out = append(out, tui.DiffLine{Kind: tui.DiffContext, Old: l.old, New: l.new, Text: diffText(strings.TrimPrefix(t, " "))})
		case l.hunk:
			out = append(out, tui.DiffLine{Kind: tui.DiffHunk, Text: tui.NewLine(t)})
		case strings.HasPrefix(t, "diff --git "), strings.HasPrefix(t, "index "), strings.HasPrefix(t, "--- "):
		default:
			out = append(out, tui.DiffLine{Kind: tui.DiffMeta, Text: diffText(t)})
		}
	})
	return out
}

// diffText is a line of a file as the app shows it: its tabs are spaces
// to the next multiple of four columns, as an editor shows them.
func diffText(s string) tui.Line {
	if !strings.Contains(s, "\t") {
		return tui.NewLine(s)
	}
	var b strings.Builder
	col := 0
	for _, r := range s {
		if r == '\t' {
			n := 4 - col%4
			b.WriteString(strings.Repeat(" ", n))
			col += n
			continue
		}
		b.WriteRune(r)
		col++
	}
	return tui.NewLine(b.String())
}

// lineWarnings are the warnings of line n, as the review words them.
func lineWarnings(ws []risk.Finding, n int) []tui.Line {
	var out []tui.Line
	for _, w := range ws {
		if w.Line == n {
			out = append(out, tui.NewLine(w.Check+": "+w.Text))
		}
	}
	return out
}

// Accept accepts the commit that r reviewed, as answering yes in source
// update does, and cleans the store as source update does after it.
func (b tuiBackend) Accept(ctx context.Context, r *tui.Review) (tui.Line, error) {
	d, err := reviewOf(r)
	if err != nil {
		return tui.Line{}, err
	}
	stateErr, err := acceptCommit(ctx, configFiles(), d)
	if err != nil {
		return tui.Line{}, err
	}
	var warn bytes.Buffer
	if stateErr != nil {
		fmt.Fprintf(&warn, "can't write %s: %v", paths.Tilde(state.Path()), stateErr)
	}
	var clean bytes.Buffer
	newSources(IO{In: strings.NewReader(""), Out: io.Discard, Err: &clean}).cleanStore()
	if s := strings.TrimPrefix(strings.TrimSpace(clean.String()), "warning: "); s != "" {
		if warn.Len() > 0 {
			warn.WriteString("; ")
		}
		warn.WriteString(s)
	}
	return tui.NewLine(warn.String()), nil
}

// headToken is the update a source's row shows, for Home's dismissal: the
// state key's remote and follows, the accepted commit and the commit found.
type headToken struct{ remote, follows, accepted, head string }

// DismissHead dismisses the commit that Home shows for s; see dismissHead.
func (b tuiBackend) DismissHead(_ context.Context, s *tui.Source) (tui.Line, error) {
	t, ok := s.HeadToken.(headToken)
	if !ok {
		return tui.Line{}, errors.New("no update of " + s.Name + " to dismiss")
	}
	// Under the config's lock, as the review's dismissal.
	var newer string
	err := configFiles().Locked(func() (err error) {
		newer, err = dismissHead(s.Name, t.remote, t.follows, t.accepted, t.head)
		return err
	})
	if err != nil || newer == "" {
		return tui.Line{}, err
	}
	return tui.NewLine(source.Short(newer)), nil
}

// Dismiss dismisses the commit that r reviewed; see dismissReview.
func (b tuiBackend) Dismiss(_ context.Context, r *tui.Review) (tui.Line, error) {
	d, err := reviewOf(r)
	if err != nil {
		return tui.Line{}, err
	}
	if !d.CanDismiss() {
		return tui.Line{}, errors.New("only a new commit of the accepted source and ref can be dismissed")
	}
	// The review's commit is dismissed only while the lock still has the
	// commit it was compared with: an accept since then, here or in a
	// terminal, makes the review stale.
	// Under the config's lock, which an accept holds, so that none comes
	// between the check and the write.
	_, remote, follows := update.StateKey(d.Source)
	var newer string
	err = configFiles().Locked(func() (err error) {
		newer, err = dismissHead(d.Name, remote, follows, d.Old, d.Commit)
		return err
	})
	if err != nil || newer == "" {
		return tui.Line{}, err
	}
	return tui.NewLine(source.Short(newer)), nil
}

// CheckNow runs the update check of source name; see checkNow.
func (b tuiBackend) CheckNow(ctx context.Context, name string) (tui.Line, error) {
	res, err := checkNow(ctx, name)
	switch {
	case err != nil:
		return tui.Line{}, err
	case res.Err != nil:
		return tui.Line{}, res.Err
	}
	return tui.NewLine(source.Short(res.Latest)), nil
}

// TrustView is what source trust --dry-run NAME shows.
func (b tuiBackend) TrustView(_ context.Context, name string) (*tui.TrustView, error) {
	env := loadEnv()
	if err := env.Fatal(); err != nil {
		return nil, err
	}
	return trustView(env, name)
}

func trustView(env *resolve.Env, name string) (*tui.TrustView, error) {
	src, real, remotes, err := trustTarget(env, name)
	switch {
	case err != nil:
		return nil, err
	case len(remotes) == 0:
		return nil, fmt.Errorf("%s has no remotes: it is read live without trust", src.Dir)
	}
	v := &tui.TrustView{Dir: tui.NewLine(src.Dir), Path: tui.NewLine(paths.Tilde(real)), Real: real, URLs: remotes}
	for _, r := range remotes {
		v.Remotes = append(v.Remotes, tui.NewLine(r))
	}
	return v, nil
}

// Trust records the folder and remotes of v as trusted, as source trust
// does, when they are still the ones of source name. Under the config's
// lock it reads them again; when they differ it records nothing and
// returns them.
func (b tuiBackend) Trust(_ context.Context, name string, v *tui.TrustView) (*tui.TrustView, error) {
	var fresh *tui.TrustView
	err := configFiles().Locked(func() error {
		env := loadEnv()
		if err := env.Fatal(); err != nil {
			return err
		}
		now, err := trustView(env, name)
		if err != nil {
			return err
		}
		if now.Real != v.Real || !slices.Equal(now.URLs, v.URLs) {
			fresh = now
			return nil
		}
		return state.Trust(v.Real, v.URLs)
	})
	return fresh, err
}

// Download downloads the accepted commit of source name, as source
// download NAME does, which reads the lock when it runs; done is what it
// printed. A source it skips is an error.
func (b tuiBackend) Download(ctx context.Context, name string) (tui.Line, error) {
	var out, errs bytes.Buffer
	s := newSources(IO{In: strings.NewReader(""), Out: &out, Err: &errs})
	s.ctx = ctx
	code := s.download([]string{name})
	done := strings.TrimSpace(out.String())
	if code != 0 || strings.HasSuffix(done, "; skipped") {
		msg := strings.TrimSpace(errs.String())
		if msg == "" {
			msg = done
		}
		msg = strings.TrimPrefix(msg, "ctxtra source download: ")
		return tui.Line{}, errors.New(withoutCommand(strings.TrimPrefix(msg, name+": ")))
	}
	return tui.NewLine(done), nil
}
