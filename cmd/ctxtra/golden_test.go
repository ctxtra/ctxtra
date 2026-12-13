package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/rogpeppe/go-internal/diff"
	"github.com/rogpeppe/go-internal/testscript"
	"github.com/rogpeppe/go-internal/txtar"

	"github.com/ctxtra/ctxtra/internal/config"
	"github.com/ctxtra/ctxtra/internal/lock"
	"github.com/ctxtra/ctxtra/internal/source"
)

var update = flag.Bool("update", false, "rewrite the goldens of the review, source and update-check scripts")

// goldenScripts are the scripts whose ctxtra commands are recorded.
var goldenScripts = []string{"review_*.txtar", "sources_*.txtar", "check_updates.txtar", "doctor_*.txtar", "errors.txtar"}

// recordGoldens guards what the review, source and update-check commands
// print and write. In the review_*, sources_* and check_updates scripts, it
// records for each ctxtra command and hook run its stdout, stderr and exit
// status, and then ctxtra.lock, state.json and the store's commits where
// they changed.
// After the scripts ran, each record must equal its file in
// testdata/golden: all output byte for byte, --dry-run --json included,
// after timestamps, loopback ports, temporary folders, commit hashes and
// store IDs, which differ from run to run, are replaced by placeholders.
//
// After a deliberate change of that output, rewrite the goldens and check
// their diff:
//
//	go test ./cmd/ctxtra -run TestScript -update
func recordGoldens(t *testing.T, p *testscript.Params) {
	all, err := filepath.Glob(filepath.Join(p.Dir, "*.txtar"))
	if err != nil {
		t.Fatal(err)
	}
	// The scripts to record run from copies in which each "exec ctxtra" is
	// "record ctxtra", on the same lines.
	dir := t.TempDir()
	var files []string
	for _, path := range all {
		if !isGolden(filepath.Base(path)) {
			files = append(files, path)
			continue
		}
		a, err := txtar.ParseFile(path)
		if err != nil {
			t.Fatal(err)
		}
		a.Comment = reExecCtxtra.ReplaceAll(a.Comment, []byte("${1}record ${2}"))
		copied := filepath.Join(dir, filepath.Base(path))
		if err := os.WriteFile(copied, txtar.Format(a), 0o644); err != nil {
			t.Fatal(err)
		}
		files = append(files, copied)
	}
	p.Dir, p.Files = "", files

	var mu sync.Mutex
	recs := map[string]*recorder{}
	p.Cmds["record"] = recordCmd
	setup := p.Setup
	p.Setup = func(e *testscript.Env) error {
		if err := setup(e); err != nil {
			return err
		}
		name := strings.TrimPrefix(filepath.Base(e.WorkDir), "script-")
		if !isGolden(name + ".txtar") {
			return nil
		}
		home := e.Getenv("HOME")
		bin := filepath.Dir(e.Getenv("BIN"))
		roots := map[string]string{home: "$WORK", e.WorkDir: "$WORK", bin: "$BINDIR"}
		if real, err := filepath.EvalSymlinks(bin); err == nil {
			roots[real] = "$BINDIR"
		}
		// As they are in JSON output, which escapes some characters.
		for root, placeholder := range maps.Clone(roots) {
			quoted, _ := json.Marshal(root)
			roots[string(quoted[1:len(quoted)-1])] = placeholder
		}
		rec := &recorder{roots: roots, ids: map[string]string{}, last: map[string]string{}}
		mu.Lock()
		recs[name] = rec
		mu.Unlock()
		e.Values[recorderKey{}] = rec
		// Before the work folder is removed.
		e.Defer(func() { rec.objects, rec.objectsErr = gitObjects(home) })
		return nil
	}

	// After the scripts, which run in parallel; only those that ran.
	t.Cleanup(func() {
		if *update && t.Failed() {
			t.Error("goldens not rewritten: a script failed")
			return
		}
		for _, name := range slices.Sorted(maps.Keys(recs)) {
			if err := recs[name].objectsErr; err != nil {
				t.Errorf("%s: %v", name, err)
				continue
			}
			file := filepath.Join("testdata", "golden", name+".txt")
			got := []byte(recs[name].text())
			if *update {
				if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(file, got, 0o644); err != nil {
					t.Fatal(err)
				}
				continue
			}
			want, err := os.ReadFile(file)
			if err != nil {
				t.Errorf("%s: %v", name, err)
				continue
			}
			if !bytes.Equal(got, want) {
				t.Errorf("%s: the record differs from %s (go test ./cmd/ctxtra -run TestScript -update rewrites it):\n%s",
					name, file, diff.Diff(file, want, "record", got))
			}
		}
	})
}

func isGolden(script string) bool {
	return slices.ContainsFunc(goldenScripts, func(pattern string) bool {
		ok, _ := filepath.Match(pattern, script)
		return ok
	})
}

var reExecCtxtra = regexp.MustCompile(`(?m)^((?:\[[^\]]*\]\s+)*(?:!\s+)?)exec\s+(ctxtra(?:-tty)?\s)`)

type recorderKey struct{}

// recorder is one script's record: one part per command, and the
// replacements that make it the same in each run.
type recorder struct {
	parts []part
	// last has the latest recorded content of each file.
	last map[string]string
	// roots are the temporary folders' paths: the work folder and the
	// folder of the ctxtra binary, with their placeholders.
	roots map[string]string
	// ids names the store IDs seen in the lock and in state.json.
	ids map[string]string
	// objects are the hashes of the commits and tags of every git
	// repository in the work folder, with their type.
	objects    map[string]string
	objectsErr error
}

type part struct {
	text string
	kind partKind
}

type partKind int

const (
	plain partKind = iota
	// lines whose order comes from store IDs and hashes: sorted after
	// replacing.
	sortedLines
	// JSON whose key order comes from store IDs: formatted again after
	// replacing.
	jsonText
)

// record CMD [ARGS...]: exec that also records the command's results.
func recordCmd(ts *testscript.TestScript, neg bool, args []string) {
	if len(args) == 0 || strings.HasPrefix(args[len(args)-1], "&") {
		ts.Fatalf("usage: record program [args...]")
	}
	rec := ts.Value(recorderKey{}).(*recorder)
	err := ts.Exec(args[0], args[1:]...)
	rec.add(ts, args, ts.ReadFile("stdout"), ts.ReadFile("stderr"), err)
	switch {
	case err == nil && neg:
		ts.Fatalf("unexpected command success")
	case err != nil && !neg:
		ts.Fatalf("unexpected command failure: %v", err)
	}
}

func (r *recorder) add(ts *testscript.TestScript, args []string, stdout, stderr string, err error) {
	var quoted []string
	for _, a := range args {
		a = r.unroot(a)
		if a == "" || strings.ContainsAny(a, " \t\n'\"\\") {
			a = strconv.Quote(a)
		}
		quoted = append(quoted, a)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\n$ %s\n", strings.Join(quoted, " "))
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			fmt.Fprintf(&b, "[exit %d]\n", exit.ExitCode())
		} else {
			fmt.Fprintf(&b, "[%v]\n", err)
		}
	}
	section(&b, "stdout", stdout)
	section(&b, "stderr", stderr)
	r.parts = append(r.parts, part{text: b.String()})

	home := ts.Getenv("HOME")
	lockData := readFile(filepath.Join(home, ".config", "ctxtra", "ctxtra.lock"))
	stateData := readFile(filepath.Join(home, ".local", "state", "ctxtra", "state.json"))
	r.learnIDs(home, strings.TrimPrefix(lockData, absent), strings.TrimPrefix(stateData, absent))
	r.changed("ctxtra.lock", lockData, plain)
	r.changed("state.json", stateData, jsonText)
	r.changed("store", storeList(home), sortedLines)
}

// changed records a file's content when it differs from the last one
// recorded; at first, from no file.
func (r *recorder) changed(name, data string, kind partKind) {
	last, ok := r.last[name]
	if !ok {
		last = absent
	}
	if data == last {
		return
	}
	r.last[name] = data
	switch data {
	case absent:
		r.parts = append(r.parts, part{text: "[" + name + "]\n(none)\n"})
		return
	case "":
		r.parts = append(r.parts, part{text: "[" + name + "]\n(empty)\n"})
		return
	}
	r.parts = append(r.parts, part{text: "[" + name + "]\n"}, part{text: data, kind: kind})
	if !strings.HasSuffix(data, "\n") {
		r.parts = append(r.parts, part{text: "\n(no newline at end)\n"})
	}
}

func section(b *strings.Builder, name, data string) {
	if data == "" {
		return
	}
	fmt.Fprintf(b, "[%s]\n%s", name, data)
	if !strings.HasSuffix(data, "\n") {
		b.WriteString("\n(no newline at end)\n")
	}
}

// absent is the content of a file that doesn't exist.
const absent = "\x00absent"

func readFile(path string) string {
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return absent
	case err != nil:
		return fmt.Sprintf("(%v)\n", err)
	}
	return string(data)
}

// storeList has a line ID/COMMIT for each commit in the store.
func storeList(home string) string {
	store := filepath.Join(home, ".local", "share", "ctxtra", "store")
	ids, err := os.ReadDir(store)
	if errors.Is(err, fs.ErrNotExist) {
		return absent
	}
	var b strings.Builder
	if err != nil {
		fmt.Fprintf(&b, "(%v)\n", err)
	}
	for _, id := range ids {
		commits, err := os.ReadDir(filepath.Join(store, id.Name()))
		if err != nil {
			fmt.Fprintf(&b, "%s: (%v)\n", id.Name(), err)
		}
		for _, c := range commits {
			if !c.IsDir() {
				fmt.Fprintf(&b, "%s/%s (not a folder)\n", id.Name(), c.Name())
				continue
			}
			fmt.Fprintf(&b, "%s/%s\n", id.Name(), c.Name())
		}
	}
	return b.String()
}

// learnIDs names the store IDs of the lock's sources by the source, and
// those of other addresses in state.json by the address.
func (r *recorder) learnIDs(home, lockData, stateData string) {
	learn := func(id, name string) {
		if _, ok := r.ids[id]; !ok {
			r.ids[id] = name
		}
	}
	for _, e := range lock.Parse([]byte(lockData)).Entries {
		remote := e.Repo
		if config.IsLocalRepo(remote) {
			remote = filepath.Clean(strings.Replace(remote, "~", home, 1))
		}
		learn(source.ID(remote), e.Name)
		if sub := config.CleanSubdir(e.Subdir); sub != "" {
			learn(filepath.Base(filepath.Dir(source.GenDir(remote, sub, "x"))), e.Name+":"+sub)
		}
	}
	for _, m := range reStateURL.FindAllStringSubmatch(stateData, -1) {
		var url string
		if json.Unmarshal([]byte(`"`+m[1]+`"`), &url) == nil {
			learn(source.ID(url), url)
		}
	}
}

var reStateURL = regexp.MustCompile(`"url": "((?:[^"\\]|\\.)*)"`)

// gitObjects finds the commits and tags of the git repositories under
// root.
func gitObjects(root string) (map[string]string, error) {
	objects := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		if !isFile(filepath.Join(path, "HEAD")) {
			return nil
		}
		if st, err := os.Stat(filepath.Join(path, "objects")); err != nil || !st.IsDir() {
			return nil
		}
		cmd := exec.Command("git", "--git-dir="+path, "cat-file", "--batch-all-objects", "--batch-check=%(objecttype) %(objectname)")
		// Nothing of the environment that could point git elsewhere.
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + root, "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1"}
		out, err := cmd.Output()
		if err != nil {
			return fmt.Errorf("%s: git cat-file: %w", path, err)
		}
		for line := range strings.Lines(string(out)) {
			kind, hash, _ := strings.Cut(strings.TrimSpace(line), " ")
			if kind == "commit" || kind == "tag" {
				objects[hash] = kind
			}
		}
		return filepath.SkipDir
	})
	return objects, err
}

var (
	reHex  = regexp.MustCompile(`\b[0-9a-f]{7,40}\b`)
	rePort = regexp.MustCompile(`\b(127\.0\.0\.1|localhost|\[::1\]):\d+`)
	// A context's total size counts the paths in it.
	reTotal = regexp.MustCompile(`(?m)^(total: .*) \d+ chars \(about \d+ tokens\)$`)
	reTimes = []*regexp.Regexp{
		regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?(Z|[+-]\d\d:\d\d)`),
		regexp.MustCompile(`\d{4}-\d\d-\d\d \d\d:\d\d(:\d\d)?`),
	}
)

// unroot replaces the temporary folders' paths by their placeholders.
func (r *recorder) unroot(s string) string {
	// The longest first, so that no path is left half replaced.
	for _, root := range slices.SortedFunc(maps.Keys(r.roots), func(a, b string) int { return len(b) - len(a) }) {
		s = strings.ReplaceAll(s, root, r.roots[root])
	}
	return s
}

// text is the record with the replacements made: store IDs by {id NAME},
// the work folder by $WORK, the binary's folder by $BINDIR, ports by {port},
// a context's total size by {size}, timestamps by {time}, and
// commits and tags by {commit N} or {tag N} in the order they first
// appear, with the length of a short hash: {commit N:7}.
func (r *recorder) text() string {
	ids := slices.Sorted(maps.Keys(r.ids))
	labels := map[string]string{}
	count := map[string]int{}
	label := func(tok string) string {
		var full string
		for h := range r.objects {
			if strings.HasPrefix(h, tok) {
				if full != "" {
					return tok
				}
				full = h
			}
		}
		if full == "" {
			return tok
		}
		l, ok := labels[full]
		if !ok {
			kind := r.objects[full]
			count[kind]++
			l = fmt.Sprintf("%s %d", kind, count[kind])
			labels[full] = l
		}
		if len(tok) < len(full) {
			return fmt.Sprintf("{%s:%d}", l, len(tok))
		}
		return "{" + l + "}"
	}
	var b strings.Builder
	for _, p := range r.parts {
		s := p.text
		for _, id := range ids {
			s = strings.ReplaceAll(s, id, "{id "+r.ids[id]+"}")
		}
		s = r.unroot(s)
		s = rePort.ReplaceAllString(s, "$1:{port}")
		s = reTotal.ReplaceAllString(s, "$1 {size}")
		for _, re := range reTimes {
			s = re.ReplaceAllString(s, "{time}")
		}
		if p.kind == jsonText {
			var v any
			if json.Unmarshal([]byte(s), &v) == nil {
				out, _ := json.MarshalIndent(v, "", "  ")
				s = string(out) + "\n"
			}
		}
		s = reHex.ReplaceAllStringFunc(s, label)
		if p.kind == sortedLines {
			lines := strings.SplitAfter(s, "\n")
			slices.Sort(lines)
			s = strings.Join(lines, "")
		}
		b.WriteString(s)
	}
	return b.String()
}
