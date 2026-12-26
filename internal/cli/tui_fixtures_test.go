package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/rogpeppe/go-internal/testscript"
	"github.com/rogpeppe/go-internal/txtar"

	"github.com/ctxtra/ctxtra/internal/config"
	"github.com/ctxtra/ctxtra/internal/fix"
	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/source"
	"github.com/ctxtra/ctxtra/internal/testenv"
	"github.com/ctxtra/ctxtra/internal/tui"
)

// TestTUIFixtures replays the review_* and sources_* scripts of cmd/ctxtra
// without their assertions. After each ctxtra command and each commit,
// ctxtra-tuicheck checks the app's Sources data against source list
// --json, and each review the app would open against the review the CLI
// builds (see reviewParity).
func TestTUIFixtures(t *testing.T) {
	var files []string
	dir := t.TempDir()
	for _, pattern := range []string{"review_*.txtar", "sources_*.txtar"} {
		paths, err := filepath.Glob(filepath.Join("..", "..", "cmd", "ctxtra", "testdata", "script", pattern))
		if err != nil || len(paths) == 0 {
			t.Fatalf("no %s: %v", pattern, err)
		}
		for _, p := range paths {
			a, err := txtar.ParseFile(p)
			if err != nil {
				t.Fatal(err)
			}
			a.Comment = replay(a.Comment)
			out := filepath.Join(dir, filepath.Base(p))
			if err := os.WriteFile(out, txtar.Format(a), 0o644); err != nil {
				t.Fatal(err)
			}
			files = append(files, out)
		}
	}
	testscript.Run(t, testscript.Params{
		Files: files,
		Setup: replaySetup,
		Cmds: map[string]func(*testscript.TestScript, bool, []string){
			"gitrepo":   replayGitRepo,
			"gitcommit": replayGitCommit,
			"expand":    replayExpand,
			"try":       replayTry,
		},
	})
}

var (
	reScriptLine = regexp.MustCompile(`^((?:\[[^\]]*\]\s+)*)([!?]\s+)?(\S+)(.*)$`)
	// The commands that only check: the replay leaves them out.
	assertions = map[string]bool{"stdout": true, "stderr": true, "cmp": true, "cmpenv": true, "grep": true, "exists": true}
	// The commands of cmd/ctxtra's scripts that run hooks and MCP clients:
	// they don't change the sources.
	notReplayed = map[string]bool{"runhook": true, "mcp": true, "fakeauth": true, "slots": true}
)

// replay is script without its assertions, each program allowed to fail,
// and a check after each ctxtra command and commit.
func replay(script []byte) []byte {
	var out []string
	for _, l := range strings.Split(string(script), "\n") {
		m := reScriptLine.FindStringSubmatch(strings.TrimSpace(l))
		if m == nil || strings.HasPrefix(m[3], "#") {
			out = append(out, l)
			continue
		}
		cond, cmd, args := m[1], m[3], m[4]
		switch {
		case assertions[cmd] || notReplayed[cmd]:
			continue
		case cmd == "exec" && !strings.HasSuffix(args, "&"):
			out = append(out, cond+"try"+args)
			if fields := strings.Fields(args); strings.HasPrefix(fields[0], "ctxtra") {
				out = append(out, "exec ctxtra-tuicheck")
			}
		case cmd == "gitcommit":
			out = append(out, l, "exec ctxtra-tuicheck")
		case m[2] != "":
			continue
		default:
			out = append(out, l)
		}
	}
	return []byte(strings.Join(out, "\n"))
}

// replaySetup is cmd/ctxtra's setup of a script: HOME is the work folder,
// $GITSRV serves its srv folder, git reads no config, and no update check
// starts.
func replaySetup(e *testscript.Env) error {
	work, err := filepath.EvalSymlinks(e.WorkDir)
	if err != nil {
		return err
	}
	bin := ""
	for _, d := range filepath.SplitList(e.Getenv("PATH")) {
		if p := filepath.Join(d, "ctxtra"); isRegular(p) {
			bin = p
			break
		}
	}
	srv, stop, err := testenv.StartGitServer(filepath.Join(work, "srv"))
	if err != nil {
		return err
	}
	e.Defer(stop)
	for _, key := range testenv.AgentVars {
		e.Setenv(key, "")
	}
	for k, v := range map[string]string{
		"HOME": work, "BIN": bin, "GITSRV": srv, "GIT_SSL_NO_VERIFY": "1",
		"GIT_CONFIG_GLOBAL": os.DevNull, "GIT_CONFIG_NOSYSTEM": "1",
		"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.com",
		"GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@example.com",
		"CTXTRA_NO_UPDATE_CHECK": "1",
	} {
		e.Setenv(k, v)
	}
	testenv.QuickProcesses(e.Getenv, e.Setenv)
	e.Cd = work
	return nil
}

func isRegular(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}

func replayGit(ts *testscript.TestScript, dir string, args ...string) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	for _, k := range []string{"PATH", "HOME", "TMPDIR", "GIT_CONFIG_GLOBAL", "GIT_CONFIG_NOSYSTEM",
		"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL"} {
		cmd.Env = append(cmd.Env, k+"="+ts.Getenv(k))
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		ts.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

// gitrepo DIR [REMOTE], as in cmd/ctxtra's scripts.
func replayGitRepo(ts *testscript.TestScript, neg bool, args []string) {
	dir := ts.MkAbs(args[0])
	ts.Check(os.MkdirAll(dir, 0o755))
	replayGit(ts, dir, "init", "-q", "-b", "main")
	replayGit(ts, dir, "add", "-A")
	replayGit(ts, dir, "commit", "-q", "--allow-empty", "-m", "init")
	if len(args) == 2 {
		replayGit(ts, dir, "remote", "add", "origin", args[1])
	}
}

// gitcommit DIR, as in cmd/ctxtra's scripts.
func replayGitCommit(ts *testscript.TestScript, neg bool, args []string) {
	dir := ts.MkAbs(args[0])
	replayGit(ts, dir, "add", "-A")
	replayGit(ts, dir, "commit", "-q", "-m", "change")
}

// expand SRC DST, as in cmd/ctxtra's scripts.
func replayExpand(ts *testscript.TestScript, neg bool, args []string) {
	dst := ts.MkAbs(args[1])
	ts.Check(os.MkdirAll(filepath.Dir(dst), 0o755))
	ts.Check(os.WriteFile(dst, []byte(os.Expand(ts.ReadFile(args[0]), ts.Getenv)), 0o644))
}

// try PROGRAM [ARGS...]: exec that may fail.
func replayTry(ts *testscript.TestScript, neg bool, args []string) {
	_ = ts.Exec(args[0], args[1:]...)
}

// tuiCheck is ctxtra-tuicheck: it prints what the app shows differently
// from the CLI in the state of HOME, and fails when anything is.
func tuiCheck() int {
	problems := checkSourcesData()
	problems = append(problems, checkReviews()...)
	for _, p := range problems {
		fmt.Fprintln(os.Stderr, p)
	}
	if len(problems) > 0 {
		return 1
	}
	return 0
}

// checkSourcesData compares the app's Sources data with source list
// --json.
func checkSourcesData() []string {
	env := loadEnv()
	if env.Fatal() != nil {
		return nil
	}
	var buf bytes.Buffer
	Run([]string{"source", "list", "--json"}, IO{In: strings.NewReader(""), Out: &buf, Err: io.Discard}, "dev")
	var doc struct{ Data []sourceInfo }
	if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
		return []string{fmt.Sprintf("source list --json: %v\n%s", err, buf.String())}
	}
	data := tuiBackend{}.sourcesData(env)
	if len(data.Sources) != len(doc.Data) {
		return []string{fmt.Sprintf("the app has %d sources, source list %d", len(data.Sources), len(doc.Data))}
	}
	var problems []string
	for i, r := range data.Sources {
		problems = append(problems, compareSource(r, doc.Data[i])...)
	}
	return problems
}

// compareSource is how app row r differs from i, its source list entry.
func compareSource(r tui.Source, i sourceInfo) []string {
	var problems []string
	differ := func(what string, got, want any) {
		if fmt.Sprint(got) != fmt.Sprint(want) {
			problems = append(problems, fmt.Sprintf("%s: %s %v, source list --json says %v", i.Name, what, got, want))
		}
	}
	short := func(c string) string { return tui.NewLine(source.Short(c)).String() }
	differ("name", r.Name, i.Name)
	differ("dir", r.Dir, i.Kind == "dir")
	differ("location", r.Location.String(), tui.NewLine(i.Location).String())
	differ("why", r.Why.String(), tui.NewLine(fix.WithoutCommand(i.Why)).String())
	follows := "live"
	switch {
	case i.Branch != "":
		follows = "branch " + i.Branch
	case i.Tag != "":
		follows = "tag " + i.Tag
	case i.Rev != "":
		follows = "rev " + i.Rev
	}
	differ("follows", r.Follows.String(), tui.NewLine(follows).String())
	differ("rev", r.Rev, i.Rev != "")
	differ("accepted", r.Accepted.String(), short(i.Commit))
	// A commit to download is the accepted commit of what the config
	// says, which source list --json says isn't downloaded.
	agrees := r.State == tui.SourceToReview || r.State == tui.SourceBroken || r.State == tui.SourceNotHere
	if !agrees && i.Downloaded != nil && r.Missing == *i.Downloaded {
		problems = append(problems, fmt.Sprintf("%s: the app offers a download: %v, source list --json says downloaded: %v", i.Name, r.Missing, *i.Downloaded))
	}
	states := map[string][]tui.SourceState{
		"active":              {tui.SourceLive, tui.SourceUpToDate, tui.SourceUpdate, tui.SourceCheckFailed, tui.SourceNotDownloaded},
		"inactive":            {tui.SourceInactive, tui.SourceToReview, tui.SourceNotDownloaded, tui.SourceToTrust, tui.SourceTrustAgain},
		"broken":              {tui.SourceBroken},
		"not on this machine": {tui.SourceNotHere},
	}
	ok := false
	for _, s := range states[i.State] {
		ok = ok || r.State == s
	}
	if !ok {
		problems = append(problems, fmt.Sprintf("%s: app state %d for %q", i.Name, r.State, i.State))
	}
	if r.Dir || i.Rev != "" || r.State == tui.SourceToReview || i.State != "active" && i.State != "inactive" {
		return problems
	}
	differ("check error", r.CheckErr.String(), tui.NewLine(i.CheckError).String())
	differ("checks off", r.ChecksOff, i.CheckUpdates != nil && !*i.CheckUpdates)
	checked := ""
	if !r.Checked.IsZero() {
		checked = r.Checked.Format(time.RFC3339)
	}
	differ("checked", checked, i.Checked)
	if i.Dismissed != "" {
		differ("dismissed", r.Dismissed.String(), short(i.Dismissed))
	}
	if !r.Head.Empty() {
		differ("head", r.Head.String(), short(i.Head))
	}
	if i.Head == "" || i.Head == i.Commit {
		differ("head", r.Head.String(), "")
	}
	return problems
}

// checkReviews opens, in a copy of HOME, the review of each repo source
// that has one, and checks it with reviewParity. The copy keeps the
// review's fetch and its record from the script's state.
func checkReviews() []string {
	env := loadEnv()
	if env.Fatal() != nil {
		return nil
	}
	var names []string
	for _, src := range env.Config.Sources {
		if src.Dir == "" && src.Ref.Kind != config.Rev && !src.Broken() {
			names = append(names, src.Name)
		}
	}
	if len(names) == 0 {
		return nil
	}
	home := paths.Home()
	tmp, err := os.MkdirTemp(os.Getenv("TMPDIR"), "home")
	if err == nil {
		tmp, err = filepath.EvalSymlinks(tmp)
	}
	if err == nil {
		err = copyHome(home, tmp)
	}
	if err != nil {
		return []string{fmt.Sprintf("copy of HOME: %v", err)}
	}
	defer os.RemoveAll(tmp)
	os.Setenv("HOME", tmp)
	defer os.Setenv("HOME", home)
	var problems []string
	for _, name := range names {
		p, doc, _, err := appReview(context.Background(), name)
		if err != nil || doc == nil {
			continue
		}
		problems = append(problems, reviewParity(context.Background(), doc, p)...)
	}
	return problems
}

// copyHome copies the files of home to dst, but not the repositories the
// scripts serve and the temporary files.
func copyHome(home, dst string) error {
	return filepath.WalkDir(home, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(home, p)
		to := filepath.Join(dst, rel)
		switch {
		case rel == "srv" || rel == ".tmp":
			return filepath.SkipDir
		case d.Type()&fs.ModeSymlink != 0:
			target, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(target, to)
		case d.IsDir():
			return os.MkdirAll(to, 0o755)
		case !d.Type().IsRegular():
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(to, data, info.Mode().Perm())
	})
}

var (
	reLineWarning = regexp.MustCompile(`^(.+):(\d+): (.+)$`)
	reNewExec     = regexp.MustCompile(`^(.+): new executable file$`)
	reMany        = regexp.MustCompile(`^(.+): \d+ content warnings, the first \d+ listed$`)
)

// reviewParity is each item of doc that the app's review dialog doesn't
// show: its header notes, its notes and diagnostics, the files it shows
// with their diff lines, warnings and notes, and the files no binding
// uses. Text is compared without white space, which the dialog wraps.
// The diff lines it wants are those of the review's batches, which it
// reads again from p, besides those of each file's own diff.
func reviewParity(ctx context.Context, doc *reviewDoc, p *prepared) []string {
	text, err := tui.ReviewText(ctx, tuiBackend{}, reviewView(doc), 160)
	if err != nil {
		return []string{fmt.Sprintf("%s: %v", doc.Name, err)}
	}
	flat := squash(text)
	var problems []string
	want := func(what, s string) {
		if !strings.Contains(flat, squash(s)) {
			problems = append(problems, fmt.Sprintf("%s: the dialog has no %s %q:\n%s", doc.Name, what, s, text))
		}
	}
	line := func(s string) string { return tui.NewLine(s).String() }
	short := func(c string) string { return source.Short(c) }

	want("commit", short(doc.Commit))
	if sub := config.CleanSubdir(doc.Source.Subdir); sub != "" {
		want("subdir", "subdir "+line(sub))
	}
	if doc.Old != "" {
		want("old commit", short(doc.Old))
	}
	switch doc.Kind {
	case reviewFirst:
		want("first review", "No accepted commit of "+doc.Name+" yet")
	case reviewNewSource:
		want("new source", "A new source: ctxtra.lock has a commit accepted for")
	}
	switch {
	case doc.RefChanged:
		want("changed ref", "ctxtra.lock has "+short(doc.Old)+" accepted for "+line(doc.Was.Ref.String()))
	case doc.TagMoved:
		want("moved tag", "moved: it was at "+short(doc.Old)+", it is at "+short(doc.Commit))
	case doc.ForcePushed:
		want("force push", short(doc.Commit)+" doesn't continue "+short(doc.Old))
	}
	for _, n := range doc.Notes {
		for _, l := range tui.NewText(n.Text).Lines() {
			want("note", l)
		}
		for _, l := range tui.NewText(n.Definition).Lines() {
			want("MCP definition", l)
		}
	}
	for _, d := range doc.diags {
		msg := strings.TrimPrefix(d.Message, source.Sanitize(doc.Name)+": ")
		switch m := reNewExec.FindStringSubmatch(msg); {
		case m != nil:
			want("executable file", m[1])
			want("executable warning", "⚠ new executable file")
		case strings.HasSuffix(msg, ": "+notCheckedWhy):
			want("unchecked file", strings.TrimSuffix(msg, ": "+notCheckedWhy))
			want("file note", "note: "+notCheckedWhy)
		case reMany.MatchString(msg):
			want("file with many warnings", reMany.FindStringSubmatch(msg)[1])
		case reLineWarning.MatchString(msg):
			m := reLineWarning.FindStringSubmatch(msg)
			want("file with a warning", m[1])
			want("warning", "⚠ "+m[3])
		default:
			want("diagnostic", msg)
		}
	}
	switch doc.Summary {
	case nothingUnderSubdir:
		want("summary", "Nothing changed under")
	case noFilesChanged:
		want("summary", "No files changed.")
	case noUsedChanges:
		want("summary", "No changes in files you use.")
	}
	for i, f := range doc.Files {
		want("file", line(f.Path))
		if f.NewExec {
			want("executable warning", line(f.Path)+"⚠ new executable file")
		}
		if f.Note != "" {
			want("file note", "note: "+line(f.Note))
		}
		for _, w := range f.Warnings {
			want("warning", "⚠ "+line(w.Check+": "+w.Text))
		}
		d, err := doc.fileDiff(ctx, i)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %s: %v", doc.Name, f.Path, err))
			continue
		}
		walkDiff(d, func(l diffLine) {
			t := strings.TrimSuffix(l.text, "\n")
			switch {
			case l.added, l.removed, l.context:
				want("diff line", diffText(t[min(1, len(t)):]).String())
			case l.header, strings.HasPrefix(t, "diff --git "), strings.HasPrefix(t, "index "), strings.HasPrefix(t, "--- "):
			default:
				want("diff line", diffText(t).String())
			}
		})
	}
	shown := map[string]bool{}
	for _, f := range doc.Files {
		shown[f.Path] = true
	}
	batches := startReview(ctx, loadEnv(), p, false)
	for {
		d, ok := batches.nextDiff(ctx)
		if !ok {
			break
		}
		walkDiff(d, func(l diffLine) {
			if t := strings.TrimSuffix(l.text, "\n"); shown[l.path] && (l.added || l.removed || l.context) {
				want("batch diff line of "+l.path, diffText(t[min(1, len(t)):]).String())
			}
		})
	}
	for i, f := range doc.Linked {
		want("linked file", "file reached through "+line(f.Name)+" → "+line(f.Target))
		if f.Note != "" {
			want("file note", "note: "+line(f.Note))
		}
		for _, w := range f.Warnings {
			want("warning", "⚠ "+line(w.Check+": "+w.Text))
		}
		if !f.Checked {
			continue
		}
		data, err := doc.linkedText(ctx, i)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %s: %v", doc.Name, f.Name, err))
			continue
		}
		for l := range strings.SplitSeq(strings.TrimSuffix(string(data), "\n"), "\n") {
			want("linked line", diffText(l).String())
		}
	}
	for _, f := range doc.Other {
		want("other file", line(describeChange(f.Change)))
		if f.NewExec {
			want("executable warning", line(describeChange(f.Change))+"⚠ new executable file")
		}
	}
	if doc.Err != nil {
		want("error", "The review is incomplete, so it can't be accepted: "+line(doc.Err.Error()))
	}
	return problems
}

// squash is s without white space.
func squash(s string) string {
	return strings.Map(func(r rune) rune {
		if r == ' ' || r == '\n' || r == '\t' {
			return -1
		}
		return r
	}, s)
}
