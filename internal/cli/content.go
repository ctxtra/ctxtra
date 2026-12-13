package cli

import (
	"fmt"
	"io"
	"io/fs"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/ctxtra/ctxtra/internal/resolve"
	"github.com/ctxtra/ctxtra/internal/risk"
	"github.com/ctxtra/ctxtra/internal/source"
)

// Content warnings point out text that is easy to miss in a review (package
// risk). They are printed and added to the --json diagnostics; they never
// stop anything.

// diffLine is one line of git diff output.
type diffLine struct {
	text  string // with its newline
	path  string // the file of the section, in the new commit; "" for a removed file
	line  int    // the line in the new file, for an added line
	added bool
	// removed is a removed line of file: path, or the old path of a
	// removed file.
	removed bool
	file    string
	header  bool // the +++ line that names path
	// hunk is a hunk header, context a line that both versions have. old
	// and new are a content line's numbers in each version, 0 for none.
	hunk, context bool
	old, new      int
}

var reHunk = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

// walkDiff calls fn for each line of a diff, with the added lines numbered.
// The hunk headers' line counts decide which lines are content, so a content
// line never passes for a header.
func walkDiff(d string, fn func(diffLine)) {
	path, from := "", ""
	oldLeft, newLeft, n, o := 0, 0, 0, 0
	for text := range strings.SplitAfterSeq(d, "\n") {
		if text == "" {
			continue
		}
		t := strings.TrimSuffix(text, "\n")
		l := diffLine{text: text}
		switch {
		case oldLeft > 0 || newLeft > 0:
			switch {
			case strings.HasPrefix(t, "+"):
				l.added, l.line, l.new = true, n, n
				n++
				newLeft--
			case strings.HasPrefix(t, "-"):
				l.removed, l.old = true, o
				o++
				oldLeft--
			case strings.HasPrefix(t, `\`):
			default: // context; an empty line too, with diff.suppressBlankEmpty
				l.context, l.old, l.new = true, o, n
				n++
				o++
				oldLeft--
				newLeft--
			}
		case strings.HasPrefix(t, "diff --git "):
			path, from = "", ""
		case strings.HasPrefix(t, "--- "):
			from = diffPath(t[len("--- "):], "a/")
		case strings.HasPrefix(t, "+++ "):
			path, l.header = diffPath(t[len("+++ "):], "b/"), true
		case reHunk.MatchString(t):
			m := reHunk.FindStringSubmatch(t)
			oldLeft, newLeft = count(m[2]), count(m[4])
			o, _ = strconv.Atoi(m[1])
			n, _ = strconv.Atoi(m[3])
			l.hunk = true
		}
		l.path, l.file = path, path
		if path == "" {
			l.file = from
		}
		fn(l)
	}
}

// spans are line numbers as ascending ranges: a diff adds lines in runs.
type spans [][2]int

func (s *spans) add(n int) {
	if k := len(*s); k > 0 && (*s)[k-1][1] == n-1 {
		(*s)[k-1][1] = n
		return
	}
	*s = append(*s, [2]int{n, n})
}

func (s spans) has(n int) bool {
	i := sort.Search(len(s), func(i int) bool { return s[i][1] >= n })
	return i < len(s) && s[i][0] <= n
}

// count is a hunk header's line count, which git leaves out when it is 1.
func count(s string) int {
	if s == "" {
		return 1
	}
	n, _ := strconv.Atoi(s)
	return n
}

// diffPath is the path in a --- or +++ line: PREFIX PATH, quoted when it
// has unusual characters, with a tab after it when it has a space.
// /dev/null is "".
func diffPath(s, prefix string) string {
	s = strings.TrimSuffix(s, "\t")
	if strings.HasPrefix(s, `"`) {
		u, err := strconv.Unquote(s)
		if err != nil {
			return ""
		}
		s = u
	}
	p, ok := strings.CutPrefix(s, prefix)
	if !ok {
		return ""
	}
	return p
}

// maxWarnings is the most content warnings shown for one file. A file with
// more gets a note with their number instead of the rest.
const maxWarnings = 50

// contentCheck checks the files of one review of the source src, and adds
// its warnings to diags.
type contentCheck struct {
	diags   *[]diagnostic
	src     string
	checker *risk.Checker
}

func newContentCheck(src string, diags *[]diagnostic) *contentCheck {
	return &contentCheck{diags: diags, src: src, checker: risk.NewChecker()}
}

func (s *sources) contentCheck(src string) *contentCheck { return newContentCheck(src, &s.diags) }

// read is a file of a source's files, and whether it can be checked. A file
// that can't be read is treated as one that can't be checked.
func read(files fs.FS, p string) ([]byte, bool) {
	if fi, err := fs.Stat(files, p); err != nil || !fi.Mode().IsRegular() || fi.Size() > source.MaxFileBytes {
		return nil, false
	}
	data, err := fs.ReadFile(files, p)
	return data, err == nil && risk.Text(data)
}

// walkFiles calls fn for each regular file of a source's files, by its path
// from the source's top.
func walkFiles(files fs.FS, fn func(rel string)) {
	_ = fs.WalkDir(files, ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			fn(p)
		}
		return nil
	})
}

// known records the URLs of the files that use selects: in the accepted
// commit, so that its URLs aren't new.
func (c *contentCheck) known(files fs.FS, use func(rel string) bool) {
	walkFiles(files, func(rel string) {
		if !use(rel) {
			return
		}
		if data, ok := read(files, rel); ok {
			c.checker.Known(data)
		}
	})
}

// scan checks the lines of a file that changed selects, adds the warnings to
// the diagnostics, and returns the first maxWarnings of them and how many
// there are.
func (c *contentCheck) scan(path string, data []byte, changed func(int) bool) ([]risk.Finding, int) {
	var shown []risk.Finding
	n := 0
	for f := range c.checker.Scan(data, changed) {
		if n++; n <= maxWarnings {
			c.checker.Shown(f)
			shown = append(shown, f)
			c.diag("warning", fmt.Sprintf("%s:%d: %s: %s", path, f.Line, f.Check, f.Text))
		}
	}
	if n > maxWarnings {
		c.diag("notice", fmt.Sprintf("%s: %d content warnings, the first %d listed", path, n, maxWarnings))
	}
	return shown, n
}

func (c *contentCheck) diag(severity, msg string) {
	*c.diags = append(*c.diags, diagnostic{Severity: severity, Message: source.Sanitize(c.src + ": " + msg)})
}

const notCheckedWhy = "not checked for content warnings: binary or not UTF-8"

// newExecutable reports whether the change makes a file executable, and
// warns about it in the diagnostics.
func (c *contentCheck) newExecutable(ch source.Change) bool {
	if ch.NewMode != "100755" || ch.OldMode == "100755" {
		return false
	}
	c.diag("warning", ch.Path+": new executable file")
	return true
}

// checkDiff records in files, by path, the content warnings of the added
// lines of diff d, the batch-th diff of the review, and its line counts.
// Only files in check are read: the regular files the diff shows. A file
// that an earlier diff had is left as it is: a path of the batch can be a
// folder's old name, which selects the folder's files too.
func (c *contentCheck) checkDiff(d string, batch int, files fs.FS, check map[string]bool, byPath map[string]*reviewFile) {
	added := map[string]*spans{}
	var order []string
	seen := map[*reviewFile]bool{}
	walkDiff(d, func(l diffLine) {
		f := byPath[l.file]
		if f == nil || f.seen {
			return
		}
		seen[f] = true
		if l.added || l.removed {
			if l.added {
				f.Added++
			} else {
				f.Removed++
			}
		}
		if !l.added || !check[l.path] {
			return
		}
		if added[l.path] == nil {
			added[l.path] = &spans{}
			order = append(order, l.path)
		}
		added[l.path].add(l.line)
	})
	for _, p := range order {
		f := byPath[p]
		data, ok := read(files, p)
		if !ok {
			f.Note = notCheckedWhy
			c.diag("notice", p+": "+notCheckedWhy)
			continue
		}
		shown, n := c.scan(p, data, added[p].has)
		if n > maxWarnings {
			f.Note = tooManyWarnings(n)
		}
		f.Warnings = shown
	}
	for f := range seen {
		f.seen, f.batch = true, batch
	}
}

// tooManyWarnings is the note of a file with n content warnings, more than
// are shown.
func tooManyWarnings(n int) string {
	return fmt.Sprintf("%d content warnings in this file; the first %d are shown", n, maxWarnings)
}

// printDiff prints diff d with the content warnings of files, by path,
// each after its line, in the first section of each file that printed
// records.
func printDiff(w io.Writer, d string, byPath map[string]*reviewFile, printed map[string]bool) {
	plain := false
	walkDiff(d, func(l diffLine) {
		fmt.Fprint(w, l.text)
		if !strings.HasSuffix(l.text, "\n") {
			fmt.Fprintln(w)
		}
		if l.header {
			plain = printed[l.path]
			printed[l.path] = true
		}
		f := byPath[l.path]
		switch {
		case f == nil || plain:
		case l.header && f.Note != "":
			fmt.Fprintf(w, "note: %s\n", f.Note)
		case l.added:
			printWarnings(w, f.Warnings, l.line)
		}
	})
}

// printWarnings prints the warnings of line n.
func printWarnings(w io.Writer, warnings []risk.Finding, n int) {
	for _, f := range warnings {
		if f.Line == n {
			fmt.Fprintf(w, "warning: line %d: %s: %s\n", f.Line, f.Check, source.Sanitize(f.Text))
		}
	}
}

// checkAdded prints the content warnings of the files that new source
// name offers, whose files are in snap: every file of its manifest's
// collections, and the files that the config's bindings already use from
// it. The first version of a source is accepted without a review.
func (s *sources) checkAdded(env *resolve.Env, name string, snap *source.Snapshot) {
	cat := env.Catalog.WithFiles(name, snap, reviewTop(name))
	u := usedFrom(env, cat, name)
	u.addOffered(env, cat, name)
	u.includeTargets(snap)
	c := s.contentCheck(name)
	walkFiles(snap, func(rel string) {
		if !u.has(rel) {
			return
		}
		data, ok := read(snap, rel)
		if !ok {
			c.diag("notice", rel+": "+notCheckedWhy)
			fmt.Fprintf(s.Out, "note: %s: %s\n", source.Sanitize(rel), notCheckedWhy)
			return
		}
		shown, n := c.scan(rel, data, nil)
		for _, f := range shown {
			fmt.Fprintf(s.Out, "warning: %s:%d: %s: %s\n", source.Sanitize(rel), f.Line, f.Check, source.Sanitize(f.Text))
		}
		if n > maxWarnings {
			fmt.Fprintf(s.Out, "note: %s: %d content warnings; the first %d are shown\n", source.Sanitize(rel), n, maxWarnings)
		}
	})
	for _, e := range newErrors(u, &used{}) {
		s.printNote(name, reviewNote{Kind: noteError, Severity: "error", Text: e}, true)
	}
}
