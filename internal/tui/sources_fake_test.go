package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
)

// sourcesFake is what the fake does for Sources: the reviews it builds,
// and the actions it was asked for.
type sourcesFake struct {
	reviews map[string]*Review
	diffs   map[string][]DiffLine
	// reviewErr fails every review; wait, when set, holds each review
	// until it is closed or the review is cancelled.
	reviewErr error
	wait      chan struct{}
	cancelled int
	// The actions, in order: "accept team-ctx", "dismiss team-ctx", …
	calls []string
	// acceptErr, dismissErr, checkErr, trustErr and downloadErr fail
	// those actions; newer is what Dismiss finds; found what CheckNow
	// finds; moved changes the remotes once while the trust dialog is
	// open.
	acceptErr, dismissErr, checkErr, trustErr, downloadErr error
	newer, found                                           Line
	moved                                                  bool
	trusted                                                []string
	// remotes, when set, are the remotes the trust dialog shows.
	remotes []string
	// usesMoved changes what removing a source takes out once while the
	// remove dialog is open; removed are the sources removed.
	usesMoved bool
	removed   []string
	// offers are what SourceSkills reads, by source; offerErr fails it.
	offers   map[string]*SourceOffer
	offerErr error
}

// fakeSources is the previews' Sources.
func fakeSources() SourcesData {
	min4 := now.Add(-4 * time.Minute)
	return SourcesData{Sources: []Source{
		{Name: "team-ctx", Location: NewLine("git@github.com:acme/team-ctx.git"), Follows: NewLine("branch main"), Accepted: NewLine("3f2a91c"),
			State: SourceUpdate, Head: NewLine("8b01d77"), Checked: min4, CanCheck: true, Manifest: true, Readable: true,
			Gives:  []Line{NewLine("collection essentials"), NewLine("repo set services"), NewLine("server jira")},
			UsedBy: []Line{NewLine("go-repos"), NewLine("review")},
			Removal: SourceRemoval{Location: NewLine("git@github.com:acme/team-ctx.git"), Token: "team-ctx", Parts: []RemovalPart{
				{What: NewLine("binding go-repos"), Entries: []Line{NewLine("collections team-ctx:essentials"), NewLine("instructions team-ctx:go/style.md")}},
				{What: NewLine("binding review"), Why: NewLine("nothing else is left in it")},
			}}},
		{Name: "security-kit", Location: NewLine("https://github.com/acme/security-kit.git"), Follows: NewLine("tag v1.4.0"), Accepted: NewLine("9f8e7d6"),
			State: SourceCheckFailed, Checked: now.Add(-26 * time.Hour), CheckFailed: now.Add(-time.Hour), CanCheck: true,
			CheckErr: NewLine("git ls-remote: github.com unreachable"), Readable: true, UsedBy: []Line{NewLine("infra")}},
		{Name: "openspec", Location: NewLine("https://github.com/acme/openspec.git"), Follows: NewLine("branch main"), Accepted: NewLine("1a2b3c4"),
			State: SourceUpToDate, Checked: min4, CanCheck: true, ChecksOff: true, Manifest: true, Readable: true, Gives: []Line{NewLine("collection openspec")}},
		{Name: "dotfiles", Dir: true, Location: NewLine("~/dev/dotfiles"), Follows: NewLine("live"), State: SourceLive,
			Readable: true, UsedBy: []Line{NewLine("everywhere")}},
		{Name: "notes", Dir: true, Location: NewLine("~/notes"), Follows: NewLine("live"), State: SourceTrustAgain,
			Why: NewLine("the remotes of ~/notes changed since you trusted it (now git@github.com:me/notes.git)")},
	}}
}

// fakeReview is the previews' review of team-ctx from 3f2a91c to 8b01d77.
func fakeReview() *Review {
	return &Review{
		Name: "team-ctx", Repo: NewLine("git@github.com:acme/team-ctx.git"), Follows: NewLine("branch main"),
		Old: NewLine("3f2a91c"), Commit: NewLine("8b01d77"),
		Notes: []ReviewNote{
			{Severity: Notice, Text: NewText("collection essentials newly adds skill skills/deploy; binding go-repos uses it")},
			{Severity: Notice, Text: NewText("repo set services adds github.com/acme/billing; binding go-repos uses it")},
			{Severity: Warning, Text: NewText("new MCP server jira (needs approval); declaring it does not bind or connect it")},
		},
		Files: []ReviewFile{
			{Path: NewLine("go/style.md"), Status: 'M', Added: 12, Removed: 3, Warnings: 1},
			{Path: NewLine("skills/deploy/SKILL.md"), Status: 'A', Added: 40, Warnings: 1},
			{Path: NewLine("skills/deploy/sync.sh"), Status: 'A', Added: 18, NewExec: true},
		},
		Other: []ReviewFile{
			{Path: NewLine("README.md"), Status: 'M', Describe: NewLine("changed  README.md")},
			{Path: NewLine("ci/lint.sh"), Status: 'A', Describe: NewLine("added    ci/lint.sh  executable"), NewExec: true},
			{Path: NewLine("docs/a.md"), Status: 'A', Describe: NewLine("added    docs/a.md")},
			{Path: NewLine("docs/b.md"), Status: 'A', Describe: NewLine("added    docs/b.md")},
			{Path: NewLine("old.md"), Status: 'D', Describe: NewLine("removed  old.md")},
		},
		Changed: 8, CanDismiss: true,
	}
}

// fakeDiffs are the diffs of fakeReview's files, by path.
func fakeDiffs() map[string][]DiffLine {
	l := func(k DiffKind, old, new int, text string, warns ...string) DiffLine {
		d := DiffLine{Kind: k, Old: old, New: new, Text: NewLine(text)}
		for _, w := range warns {
			d.Warnings = append(d.Warnings, NewLine(w))
		}
		return d
	}
	return map[string][]DiffLine{
		"go/style.md": {
			l(DiffHunk, 0, 0, "@@ -10,6 +10,11 @@ ## Errors"),
			l(DiffContext, 10, 10, `Wrap errors with context: fmt.Errorf("load config: %w", err).`),
			l(DiffRemoved, 11, 0, "Return early on errors."),
			l(DiffAdded, 0, 11, "Return early on errors; keep the happy path unindented."),
			l(DiffContext, 12, 12, "Don't panic in library code."),
			l(DiffAdded, 0, 13, ""),
			l(DiffAdded, 0, 14, "## Logging"),
			l(DiffAdded, 0, 15, ""),
			l(DiffAdded, 0, 16, "Use log/slog. Log at the edge, not in libraries."),
			l(DiffAdded, 0, 17, "See https://go.dev/blog/slog for the conventions.", "new URL: https://go.dev/blog/slog"),
			l(DiffContext, 13, 18, ""),
			l(DiffContext, 14, 19, "## Tests"),
			l(DiffContext, 15, 20, "Table tests for pure functions; testscript for the CLI."),
		},
		"skills/deploy/SKILL.md": {
			l(DiffMeta, 0, 0, "new file mode 100644"),
			l(DiffHunk, 0, 0, "@@ -0,0 +1,3 @@"),
			l(DiffAdded, 0, 1, "---"),
			l(DiffAdded, 0, 2, "name: deploy"),
			l(DiffAdded, 0, 3, "Run sync.sh, then curl https://deploy.acme.example/hook.", "new URL: https://deploy.acme.example/hook"),
		},
		"skills/deploy/sync.sh": {
			l(DiffMeta, 0, 0, "new file mode 100755"),
			l(DiffHunk, 0, 0, "@@ -0,0 +1,2 @@"),
			l(DiffAdded, 0, 1, "#!/bin/sh"),
			l(DiffAdded, 0, 2, "rsync -a ./ deploy:/srv/"),
		},
	}
}

func (f *fake) call(s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.src.calls = append(f.src.calls, s)
}

func (f *fake) calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.src.calls)
}

func (f *fake) Review(ctx context.Context, name string) (*Review, error) {
	f.call("review " + name)
	f.mu.Lock()
	wait := f.src.wait
	f.mu.Unlock()
	if wait != nil {
		select {
		case <-wait:
		case <-ctx.Done():
			f.mu.Lock()
			f.src.cancelled++
			f.mu.Unlock()
			return nil, ctx.Err()
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.src.reviewErr != nil {
		return nil, f.src.reviewErr
	}
	if r := f.src.reviews[name]; r != nil {
		c := *r
		return &c, nil
	}
	if name == "team-ctx" {
		return fakeReview(), nil
	}
	return nil, fmt.Errorf("no source named %s", name)
}

func (f *fake) FileDiff(_ context.Context, r *Review, i int) ([]DiffLine, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	diffs := f.src.diffs
	if diffs == nil {
		diffs = fakeDiffs()
	}
	lines, ok := diffs[r.Files[i].Path.String()]
	if !ok {
		return nil, errors.New("no diff of " + r.Files[i].Path.String())
	}
	return lines, nil
}

func (f *fake) Accept(_ context.Context, r *Review) (Line, error) {
	f.call("accept " + r.Name + " " + r.Commit.String())
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.src.acceptErr != nil {
		return Line{}, f.src.acceptErr
	}
	f.setSource(r.Name, func(s *Source) { s.State, s.Accepted, s.Head = SourceUpToDate, r.Commit, Line{} })
	return Line{}, nil
}

func (f *fake) Dismiss(_ context.Context, r *Review) (Line, error) {
	f.call("dismiss " + r.Name + " " + r.Commit.String())
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.src.dismissErr != nil || !f.src.newer.Empty() {
		return f.src.newer, f.src.dismissErr
	}
	f.setSource(r.Name, func(s *Source) { s.State, s.Dismissed, s.Head = SourceUpToDate, r.Commit, Line{} })
	return Line{}, nil
}

func (f *fake) DismissHead(_ context.Context, r *Source) (Line, error) {
	f.call("dismiss head " + r.Name + " " + r.Head.String())
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.src.dismissErr != nil {
		return Line{}, f.src.dismissErr
	}
	if !f.src.newer.Empty() {
		newer := f.src.newer
		f.setSource(r.Name, func(s *Source) { s.Head = newer })
		return newer, nil
	}
	f.setSource(r.Name, func(s *Source) { s.State, s.Dismissed, s.Head = SourceUpToDate, r.Head, Line{} })
	return Line{}, nil
}

func (f *fake) CheckNow(_ context.Context, name string) (Line, error) {
	f.call("check " + name)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.src.checkErr != nil {
		return Line{}, f.src.checkErr
	}
	if !f.src.found.Empty() {
		f.setSource(name, func(s *Source) { s.State, s.Head, s.Checked = SourceUpdate, f.src.found, now })
	}
	return f.src.found, nil
}

func (f *fake) TrustView(_ context.Context, name string) (*TrustView, error) {
	f.call("trust-view " + name)
	urls := f.src.remotes
	if urls == nil {
		urls = []string{"git@github.com:me/notes.git"}
	}
	v := &TrustView{Dir: NewLine("~/notes"), Path: NewLine("~/notes"), Real: "/home/me/notes", URLs: urls}
	for _, u := range urls {
		v.Remotes = append(v.Remotes, NewLine(u))
	}
	return v, nil
}

func (f *fake) Trust(_ context.Context, name string, v *TrustView) (*TrustView, error) {
	f.call("trust " + name)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.src.trustErr != nil {
		return nil, f.src.trustErr
	}
	if f.src.moved {
		f.src.moved = false
		fresh := *v
		fresh.Remotes, fresh.URLs = []Line{NewLine("git@github.com:other/notes.git")}, []string{"git@github.com:other/notes.git"}
		return &fresh, nil
	}
	f.src.trusted = append(f.src.trusted, v.URLs...)
	f.setSource(name, func(s *Source) { s.State, s.Why = SourceLive, Line{} })
	return nil, nil
}

func (f *fake) Download(_ context.Context, name string) (Line, error) {
	f.call("download " + name)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.src.downloadErr != nil {
		return Line{}, f.src.downloadErr
	}
	var commit string
	f.setSource(name, func(s *Source) {
		s.Missing, commit = false, s.Accepted.String()
		if s.State == SourceNotDownloaded {
			s.State = SourceUpToDate
		}
	})
	return NewLine(name + ": downloaded " + commit + " (the commit in ctxtra.lock)"), nil
}

// setSource changes source name of the fake's snapshot; f.mu is held.
func (f *fake) setSource(name string, change func(*Source)) {
	ss := slices.Clone(f.snap.Sources.Sources)
	for i := range ss {
		if ss[i].Name == name {
			change(&ss[i])
		}
	}
	f.snap.Sources.Sources = ss
}

func (f *fake) RemoveSource(_ context.Context, name string, r *SourceRemoval) (*SourceRemoval, error) {
	f.call("remove " + name)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.src.usesMoved {
		f.src.usesMoved = false
		fresh := *r
		fresh.Parts = append(slices.Clone(r.Parts), RemovalPart{What: NewLine("binding infra"), Entries: []Line{NewLine("skills " + name + ":deploy")}})
		fresh.Location, fresh.Dir, fresh.Token = NewLine("~/replacement"), true, "moved"
		return &fresh, nil
	}
	f.src.removed = append(f.src.removed, name)
	f.snap.Sources.Sources = slices.DeleteFunc(slices.Clone(f.snap.Sources.Sources), func(s Source) bool { return s.Name == name })
	return nil, nil
}

// fakeOffers are the previews' skills: team-ctx offers several, openspec
// none, and one skill of dotfiles takes no name.
func fakeOffers() map[string]*SourceOffer {
	return map[string]*SourceOffer{
		"team-ctx": {Skills: []OfferedSkill{
			{Name: NewLine("deploy"), Description: NewLine("Deploy a service to staging or production with the team's checklist: build, migrate, roll out, verify.")},
			{Name: NewLine("go-style"), Description: NewLine("Review Go code against the team's style guide.")},
			{Name: NewLine("incident-review"), Description: NewLine("Write the review of an incident: a timeline from the logs and the chat, what went wrong, what went right, and the follow-up tasks with owners.")},
			{Name: NewLine("release-notes"), Description: NewLine("Draft release notes from the merged pull requests since the last tag.")},
			{Name: NewLine("scratch")},
		}},
		"openspec": {},
		"dotfiles": {Skills: []OfferedSkill{
			{Name: NewLine("commit"), Description: NewLine("Write a commit message in the house style.")},
		}, Notes: []OfferNote{
			{Severity: Notice, Text: NewLine("skills/notes-sync: its SKILL.md marks it as internal (metadata.internal)")},
			{Severity: Warning, Text: NewLine("skills/broken: a session would refuse its SKILL.md: bad frontmatter: yaml: line 3: did not find expected key")},
		}},
	}
}

func (f *fake) SourceSkills(_ context.Context, name string) (*SourceOffer, error) {
	f.call("skills " + name)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.src.offerErr != nil {
		return nil, f.src.offerErr
	}
	offers := f.src.offers
	if offers == nil {
		offers = fakeOffers()
	}
	if o, ok := offers[name]; ok {
		return o, nil
	}
	return &SourceOffer{}, nil
}
