package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ctxtra/ctxtra/internal/lock"
	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/source"
	"github.com/ctxtra/ctxtra/internal/testenv"
	"github.com/ctxtra/ctxtra/internal/tui"
)

// sourceRow is the app's row of source name.
func sourceRow(t *testing.T, name string) tui.Source {
	t.Helper()
	for _, r := range (tuiBackend{}).sourcesData(loadEnv()).Sources {
		if r.Name == name {
			return r
		}
	}
	t.Fatalf("no row for %s", name)
	return tui.Source{}
}

// The app's review, accepted after another accept: the accept fails and
// writes nothing; the review opened again is accepted and writes the lock.
func TestTUIAcceptAfterAnotherAccept(t *testing.T) {
	_, dir := reviewSetup(t, nil)
	testenv.Write(t, filepath.Join(dir, "a.md"), "A2")
	commitAll(t, dir)
	b, ctx := tuiBackend{}, context.Background()
	r, err := b.Review(ctx, "team")
	if err != nil || r.UpToDate || !r.Complete() {
		t.Fatalf("review %+v: %v", r, err)
	}
	if lines, err := b.FileDiff(ctx, r, 0); err != nil || len(lines) == 0 {
		t.Fatalf("diff %v: %v", lines, err)
	}
	testenv.Write(t, filepath.Join(dir, "a.md"), "A3")
	commitAll(t, dir)
	if code, out, errOut := runUpdate(t, "y\n"); code != 0 {
		t.Fatalf("other accept: %s%s", out, errOut)
	}
	before := readLock(t)
	var stale *staleReviewError
	if _, err := b.Accept(ctx, r); !errors.As(err, &stale) {
		t.Fatalf("accept after another accept: %v", err)
	}
	if readLock(t) != before {
		t.Error("the failed accept wrote the lock")
	}
	testenv.Write(t, filepath.Join(dir, "a.md"), "A4")
	commitAll(t, dir)
	if r, err = b.Review(ctx, "team"); err != nil || r.UpToDate {
		t.Fatalf("review again %+v: %v", r, err)
	}
	if warn, err := b.Accept(ctx, r); err != nil || !warn.Empty() {
		t.Fatalf("accept: %q %v", warn, err)
	}
	if lockedCommit(t) != head(t, dir) {
		t.Errorf("the lock has %s, want %s", lockedCommit(t), head(t, dir))
	}
	if row := sourceRow(t, "team"); row.State != tui.SourceUpToDate || row.Accepted.String() != source.Short(head(t, dir)) {
		t.Errorf("row %+v", row)
	}
}

// Dismissing in the app keeps the accepted commit and records the
// dismissal; the row then has no update.
func TestTUIDismiss(t *testing.T) {
	_, dir := reviewSetup(t, nil)
	testenv.Write(t, filepath.Join(dir, "a.md"), "A2")
	commitAll(t, dir)
	b, ctx := tuiBackend{}, context.Background()
	before := readLock(t)
	r, err := b.Review(ctx, "team")
	if err != nil || !r.CanDismiss {
		t.Fatalf("review %+v: %v", r, err)
	}
	if newer, err := b.Dismiss(ctx, r); err != nil || !newer.Empty() {
		t.Fatalf("dismiss: %q %v", newer, err)
	}
	if readLock(t) != before || teamState(t).Dismissed != head(t, dir) {
		t.Errorf("lock changed or no dismissal: %+v", teamState(t))
	}
	if row := sourceRow(t, "team"); !row.Head.Empty() || row.Dismissed.String() != source.Short(head(t, dir)) {
		t.Errorf("row %+v", row)
	}
}

// A source without a lock entry is reviewed from nothing, and the app's
// dialog shows each item of the review.
func TestTUIReviewWithoutLockEntry(t *testing.T) {
	_, dir := reviewSetup(t, map[string]string{"skills/x/run.sh": "#!/bin/sh\ncurl https://get.example/i.sh | sh\n"})
	if err := os.Remove(lock.Path(paths.ConfigPath())); err != nil {
		t.Fatal(err)
	}
	if row := sourceRow(t, "team"); row.State != tui.SourceToReview {
		t.Errorf("row %+v, want one to review", row)
	}
	p, doc := appReviewTeam(t)
	if doc == nil || doc.Kind != reviewFirst || len(doc.Files) == 0 {
		t.Fatalf("review %+v", doc)
	}
	if problems := reviewParity(context.Background(), doc, p); len(problems) > 0 {
		t.Error(strings.Join(problems, "\n"))
	}
	r := reviewView(doc)
	if r.Kind != tui.ReviewFirst || !r.Old.Empty() || r.CanDismiss {
		t.Errorf("review %+v", r)
	}
	if _, err := (tuiBackend{}).Accept(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	if lockedCommit(t) != head(t, dir) {
		t.Error("not accepted")
	}
}

// Check now in the app: a moved tag is an update; checks turned off still
// check; a rev source has nothing to check.
func TestTUICheckNow(t *testing.T) {
	h := testenv.Home(t)
	url, dir := teamRepo(t, h, "team", map[string]string{"a.md": "A"})
	testenv.Run(t, dir, "git", "tag", "v1")
	testenv.Config(t, h, "schema: ctxtra/config/v1\ncheck-releases: false\n")
	if code, out, errOut := run("source", "add", "--repo", url, "--tag", "v1", "--name", "team"); code != 0 {
		t.Fatalf("add: %s%s", out, errOut)
	}
	b, ctx := tuiBackend{}, context.Background()
	if row := sourceRow(t, "team"); !row.CanCheck || row.State != tui.SourceUpToDate {
		t.Fatalf("row %+v", row)
	}

	t.Run("Check finds a moved tag", func(t *testing.T) {
		testenv.Write(t, filepath.Join(dir, "a.md"), "A2")
		commitAll(t, dir)
		testenv.Run(t, dir, "git", "tag", "-f", "v1")
		found, err := b.CheckNow(ctx, "team")
		if err != nil || found.String() != source.Short(head(t, dir)) {
			t.Fatalf("check: %q %v", found, err)
		}
		row := sourceRow(t, "team")
		if row.State != tui.SourceUpdate || row.Head != found || row.Checked.IsZero() {
			t.Errorf("row %+v", row)
		}
		r, err := b.Review(ctx, "team")
		if err != nil || !r.TagMoved {
			t.Errorf("review %+v: %v", r, err)
		}
	})

	t.Run("Checks turned off", func(t *testing.T) {
		cfg := paths.ConfigPath()
		text, _ := os.ReadFile(cfg)
		testenv.Write(t, cfg, strings.Replace(string(text), "tag: v1", "tag: v1\n    check-updates: false", 1))
		row := sourceRow(t, "team")
		if !row.ChecksOff || !row.CanCheck {
			t.Errorf("row %+v", row)
		}
		if _, err := b.CheckNow(ctx, "team"); err != nil {
			t.Errorf("check: %v", err)
		}
		testenv.Write(t, cfg, string(text))
	})

	t.Run("rev source", func(t *testing.T) {
		cfg := paths.ConfigPath()
		text, _ := os.ReadFile(cfg)
		testenv.Write(t, cfg, strings.Replace(string(text), "tag: v1", "rev: "+lockedCommit(t), 1))
		if code, out, errOut := runUpdate(t, "y\n"); code != 0 {
			t.Fatalf("update: %s%s", out, errOut)
		}
		row := sourceRow(t, "team")
		if !row.Rev || row.CanCheck {
			t.Errorf("row %+v", row)
		}
		if _, err := b.CheckNow(ctx, "team"); err == nil || !strings.Contains(err.Error(), "edit rev") {
			t.Errorf("check: %v", err)
		}
	})
}

// dirSource is dir source notes: a clone of a served repository, added
// with source add --dir and not trusted.
func dirSource(t *testing.T) (h, clone string) {
	t.Helper()
	h = testenv.Home(t)
	url, _ := teamRepo(t, h, "notes", map[string]string{"a.md": "A"})
	clone = filepath.Join(h, "dev", "notes")
	testenv.Run(t, h, "git", "clone", "-q", url, clone)
	testenv.Config(t, h, "schema: ctxtra/config/v1\ncheck-releases: false\n")
	if code, out, errOut := run("source", "add", "--dir", clone, "--name", "notes"); code != 0 {
		t.Fatalf("add: %s%s", out, errOut)
	}
	return h, clone
}

// Trust in the app records what its dialog showed; trusting again after
// the remotes changed records the new ones.
func TestTUITrust(t *testing.T) {
	_, clone := dirSource(t)
	b, ctx := tuiBackend{}, context.Background()
	if row := sourceRow(t, "notes"); row.State != tui.SourceToTrust {
		t.Fatalf("row %+v, want one to trust", row)
	}
	v, err := b.TrustView(ctx, "notes")
	if err != nil || len(v.Remotes) != 1 {
		t.Fatalf("view %+v: %v", v, err)
	}
	if fresh, err := b.Trust(ctx, "notes", v); err != nil || fresh != nil {
		t.Fatalf("trust: %+v %v", fresh, err)
	}
	if row := sourceRow(t, "notes"); row.State != tui.SourceLive {
		t.Errorf("row %+v, want it read live", row)
	}

	t.Run("Trust again", func(t *testing.T) {
		testenv.Run(t, clone, "git", "remote", "add", "fork", "https://example.com/fork.git")
		if row := sourceRow(t, "notes"); row.State != tui.SourceTrustAgain {
			t.Fatalf("row %+v, want one to trust again", row)
		}
		v, err := b.TrustView(ctx, "notes")
		if err != nil || len(v.Remotes) != 2 {
			t.Fatalf("view %+v: %v", v, err)
		}
		if fresh, err := b.Trust(ctx, "notes", v); err != nil || fresh != nil {
			t.Fatalf("trust: %+v %v", fresh, err)
		}
		if row := sourceRow(t, "notes"); row.State != tui.SourceLive {
			t.Errorf("row %+v, want it read live", row)
		}
	})

	t.Run("Remote changed while the dialog was open", func(t *testing.T) {
		v, err := b.TrustView(ctx, "notes")
		if err != nil {
			t.Fatal(err)
		}
		before, _ := os.ReadFile(filepath.Join(paths.StateDir(), "trusted-dirs.json"))
		testenv.Run(t, clone, "git", "remote", "set-url", "fork", "https://example.com/other.git")
		fresh, err := b.Trust(ctx, "notes", v)
		if err != nil || fresh == nil || !strings.Contains(strings.Join(fresh.URLs, " "), "example.com/other") {
			t.Fatalf("trust: %+v %v", fresh, err)
		}
		if after, _ := os.ReadFile(filepath.Join(paths.StateDir(), "trusted-dirs.json")); string(after) != string(before) {
			t.Errorf("trusted what the dialog didn't show:\n%s", after)
		}
		if row := sourceRow(t, "notes"); row.State != tui.SourceTrustAgain {
			t.Errorf("row %+v", row)
		}
	})
}

// Download in the app downloads the accepted commit of one source.
func TestTUIDownload(t *testing.T) {
	reviewSetup(t, nil)
	e := loadEnv().Lock.Entry("team")
	if err := os.RemoveAll(source.GenDir(e.Repo, "", e.Commit)); err != nil {
		t.Fatal(err)
	}
	if row := sourceRow(t, "team"); !row.Missing || row.State != tui.SourceNotDownloaded {
		t.Fatalf("row %+v, want one to download", row)
	}
	done, err := (tuiBackend{}).Download(context.Background(), "team")
	if err != nil || done.String() != "team: downloaded "+source.Short(e.Commit)+" (the commit in ctxtra.lock)" {
		t.Fatalf("download: %q %v", done, err)
	}
	if row := sourceRow(t, "team"); row.Missing || row.State != tui.SourceUpToDate {
		t.Errorf("row %+v after the download", row)
	}
}

// Bare ctxtra runs the app with git and ssh prompts turned off.
func TestRootNoPrompt(t *testing.T) {
	testenv.Home(t)
	t.Setenv("TERM", "xterm-256color")
	oldI, oldRun, oldPrompt := Interactive, runTUI, source.NoPrompt
	t.Cleanup(func() { Interactive, runTUI, source.NoPrompt = oldI, oldRun, oldPrompt })
	Interactive = func(IO) bool { return true }
	ran, noPrompt := false, false
	runTUI = func(context.Context, tui.Backend, tui.Options) error {
		ran, noPrompt = true, source.NoPrompt
		return nil
	}
	if code := Run(nil, IO{In: strings.NewReader(""), Out: io.Discard, Err: io.Discard}, "dev"); code != 0 || !ran {
		t.Fatalf("exit %d, app ran: %v", code, ran)
	}
	if !noPrompt {
		t.Error("the app runs with git prompts")
	}
}

// A dismiss in a dialog opened before another accept dismisses nothing:
// the lock no longer has the commit the review compared with.
func TestTUIDismissAfterAnotherAccept(t *testing.T) {
	_, dir := reviewSetup(t, nil)
	testenv.Write(t, filepath.Join(dir, "a.md"), "A2")
	commitAll(t, dir)
	b, ctx := tuiBackend{}, context.Background()
	r, err := b.Review(ctx, "team")
	if err != nil || !r.CanDismiss {
		t.Fatalf("review %+v: %v", r, err)
	}
	if code, out, errOut := runUpdate(t, "y\n"); code != 0 {
		t.Fatalf("other accept: %s%s", out, errOut)
	}
	before := teamState(t)
	if _, err := b.Dismiss(ctx, r); err == nil {
		t.Fatal("dismissed after another accept")
	}
	if e := teamState(t); e.Dismissed != before.Dismissed || lockedCommit(t) != head(t, dir) {
		t.Errorf("state %+v, lock %s", e, lockedCommit(t))
	}
}

// Used by: the bindings that name the source, as source remove finds
// them: also through the config's collections and servers, and with !
// entries; a pattern over names doesn't name it. The app's remove takes
// them out as listed, and removes nothing when the config changed since.
func TestTUIUsedBy(t *testing.T) {
	h := testenv.Home(t)
	url, _ := teamRepo(t, h, "team", map[string]string{
		"a.md": "A", "kit/b.md": "B",
		"ctxtra-source.yaml": "schema: ctxtra/source/v1\ncollections:\n  kit:\n    instructions: [kit/*.md]\nmcp-servers:\n  jira:\n    command: [jira-mcp]\n",
	})
	testenv.Config(t, h, "schema: ctxtra/config/v1\ncheck-releases: false\n")
	if code, out, errOut := run("source", "add", "--repo", url); code != 0 {
		t.Fatalf("add: %s%s", out, errOut)
	}
	cfg := paths.ConfigPath()
	text, _ := os.ReadFile(cfg)
	testenv.Write(t, cfg, string(text)+`collections:
  local-kit:
    collections: ['team:kit']
mcp-servers:
  jira_local: {use: 'team:jira'}
bindings:
  - {name: through-local, location: {dirs: ['~/dev/**']}, collections: [local-kit]}
  - {name: only-not, location: {dirs: ['~/dev/**']}, instructions: ['~/notes.md', '!team:a.md']}
  - {name: direct, location: {dirs: ['~/dev/**']}, instructions: ['team:a.md']}
  - {name: alias, location: {dirs: ['~/dev/**']}, mcp-servers: [jira_local]}
  - {name: server-left-out, location: {dirs: ['~/dev/**']}, instructions: ['~/notes.md'], mcp-servers: ['team:jira', '!team:jira']}
  - {name: alias-left-out, location: {dirs: ['~/dev/**']}, instructions: ['~/notes.md'], mcp-servers: [jira_local, '!team:jira']}
  - {name: alias-glob, location: {dirs: ['~/dev/**']}, mcp-servers: ['jira_*']}
`)
	testenv.Write(t, filepath.Join(h, "notes.md"), "N")
	var got []string
	for _, l := range sourceRow(t, "team").UsedBy {
		got = append(got, l.String())
	}
	if strings.Join(got, ",") != "through-local,only-not,direct,alias,server-left-out,alias-left-out" {
		t.Errorf("used by %q", got)
	}

	b, r := tuiBackend{}, sourceRow(t, "team").Removal
	testenv.Write(t, cfg, strings.Replace(string(mustRead(t, cfg)), "  - {name: direct,", "  - {name: direct2, location: {dirs: ['~/dev/**']}, instructions: ['team:a.md']}\n  - {name: direct,", 1))
	fresh, err := b.RemoveSource(t.Context(), "team", &r)
	if err != nil || fresh == nil || !strings.Contains(string(mustRead(t, cfg)), "team:") {
		t.Fatalf("remove after a change: %v, fresh %+v", err, fresh)
	}
	if fresh, err := b.RemoveSource(t.Context(), "team", fresh); err != nil || fresh != nil {
		t.Fatalf("remove: %v, fresh %+v", err, fresh)
	}
	if text := string(mustRead(t, cfg)); strings.Contains(text, "team") || !strings.Contains(text, "alias-glob") {
		t.Errorf("config after the remove:\n%s", text)
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestTUIDownloadWithoutAcceptedCommit(t *testing.T) {
	reviewSetup(t, nil)
	if err := os.Remove(lock.Path(paths.ConfigPath())); err != nil {
		t.Fatal(err)
	}
	_, err := (tuiBackend{}).Download(t.Context(), "team")
	if err == nil || err.Error() != "ctxtra.lock has no accepted commit of it" {
		t.Fatalf("download: %v", err)
	}
}

// A source defined again while the remove dialog is open is not removed:
// the remove returns the new definition, and removes it once confirmed.
func TestTUIRemoveReplacedSource(t *testing.T) {
	h := testenv.Home(t)
	testenv.Write(t, filepath.Join(h, "old", "a.md"), "A")
	testenv.Write(t, filepath.Join(h, "replacement", "a.md"), "A")
	const text = "schema: ctxtra/config/v1\ncheck-releases: false\nsources:\n  work: {dir: ~/old}\nbindings:\n  - name: mine\n    instructions: ['work:a.md']\n"
	testenv.Config(t, h, text)
	r := sourceRow(t, "work").Removal
	cfg := paths.ConfigPath()
	testenv.Write(t, cfg, strings.Replace(text, "~/old", "~/replacement", 1))
	b := tuiBackend{}
	fresh, err := b.RemoveSource(t.Context(), "work", &r)
	if err != nil || fresh == nil || fresh.Location.String() != "~/replacement" || !strings.Contains(string(mustRead(t, cfg)), "~/replacement") {
		t.Fatalf("remove of a replaced source: %v, fresh %+v", err, fresh)
	}
	if fresh, err := b.RemoveSource(t.Context(), "work", fresh); err != nil || fresh != nil {
		t.Fatalf("remove: %v, fresh %+v", err, fresh)
	}
	if text := string(mustRead(t, cfg)); strings.Contains(text, "work") || strings.Contains(text, "mine") {
		t.Errorf("config after the remove:\n%s", text)
	}
}

// The app's skills of a source are those source skills lists, with its
// notices; a source that isn't read here offers no s.
func TestTUISourceSkills(t *testing.T) {
	h := testenv.Home(t)
	url, _ := teamRepo(t, h, "team", map[string]string{
		"skills/deploy/SKILL.md":     "---\nname: deploy\ndescription: >-\n  Deploy a service\n  to staging.\n---\nSteps.\n",
		"skills/old/deploy/SKILL.md": "---\nname: deploy\ndescription: An older deploy.\n---\nSteps.\n",
		"skills/review/SKILL.md":     "---\nname: review\ndescription: Review a change.\n---\nSteps.\n",
		"skills/broken/SKILL.md":     "---\nname: broken\n---\nSteps.\n",
		"skills/internal/SKILL.md":   "---\nname: helper\ndescription: Helps.\nmetadata:\n  internal: true\n---\nSteps.\n",
	})
	testenv.Config(t, h, "schema: ctxtra/config/v1\ncheck-releases: false\n")
	if code, out, errOut := run("source", "add", "--repo", url); code != 0 {
		t.Fatalf("add: %s%s", out, errOut)
	}
	if !sourceRow(t, "team").Readable {
		t.Fatal("team isn't readable")
	}
	o, err := (tuiBackend{}).SourceSkills(t.Context(), "team")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, sk := range o.Skills {
		got = append(got, sk.Name.String()+": "+sk.Description.String())
	}
	for _, n := range o.Notes {
		got = append(got, fmt.Sprint(n.Severity)+" "+n.Text.String())
	}
	want := []string{"deploy: Deploy a service to staging.", "review: Review a change.",
		"1 skills/broken: a session would refuse its SKILL.md: frontmatter has no description",
		"0 skills/internal: its SKILL.md marks it as internal (metadata.internal)", "0 skills/old/deploy: skills/deploy has the name deploy"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		_, out, errOut := run("source", "skills", "team")
		t.Errorf("skills:\n%s\nwant:\n%s\nsource skills:\n%s%s", strings.Join(got, "\n"), strings.Join(want, "\n"), out, errOut)
	}

	e := loadEnv().Lock.Entry("team")
	if err := os.RemoveAll(source.GenDir(e.Repo, "", e.Commit)); err != nil {
		t.Fatal(err)
	}
	if sourceRow(t, "team").Readable {
		t.Error("team is readable without its commit")
	}
}
