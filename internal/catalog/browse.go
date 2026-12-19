package catalog

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"

	"github.com/ctxtra/ctxtra/internal/fsutil"
)

// maxBrowseEntries bounds the folder entries that Markdown visits in one
// source.
const maxBrowseEntries = maxSearchTotal

// Markdown is up to limit .md files of source name, in path order: each
// folder's files and folders by name, a folder's content before the names
// after it. more reports that the source has more, or more folder entries
// than a listing visits. Files and folders that can't be read, or that the
// trust rules refuse, are left out. A source whose content can't be used
// gives *Unavailable.
func (c *Catalog) Markdown(name string, limit int) (items []Item, more bool, err error) {
	s := c.sources[name]
	switch {
	case s == nil:
		return nil, false, errors.New("the config has no source " + name)
	case s.State != Active:
		return nil, false, &Unavailable{s}
	}
	if err := c.use(s); err != nil {
		return nil, false, err
	}
	if _, err := s.symlinkPaths(); err != nil {
		return nil, false, err
	}
	t := c.newTree(s.contentFS(), s.Top, s.Live(), s.linkTree, maxBrowseEntries)
	var walk func(dir string) bool
	walk = func(dir string) bool {
		entries, err := t.ReadDir(dir)
		if err != nil {
			more = more || errors.Is(err, errGlobLimit)
			return !more
		}
		for _, e := range entries {
			p := path.Join(dir, e.Name())
			switch {
			case strings.EqualFold(e.Name(), ".git"):
			case e.IsDir() || e.Type()&fs.ModeSymlink != 0 && t.isDir(p):
				if !walk(p) {
					return false
				}
			case strings.EqualFold(path.Ext(p), ".md") && t.match(p, Files):
				if len(items) == limit {
					more = true
					return false
				}
				items = append(items, c.sourceItem(s, p))
			}
		}
		return true
	}
	walk(".")
	return items, more, nil
}

// ReadStart is the first n bytes of file it, with the checks of Read, and
// the file's size.
func (c *Catalog) ReadStart(it Item, n int) ([]byte, int64, error) {
	var f fs.File
	if it.Source != "" {
		if err := c.sources[it.Source].repoPathError(it.Rel); err != nil {
			return nil, 0, err
		}
	}
	if it.stored {
		var err error
		if f, err = c.sources[it.Source].contentFS().Open(it.Rel); err != nil {
			return nil, 0, err
		}
	} else {
		p := it.Path
		if from, _, ok := c.overlaid(p); ok {
			p = from
		}
		p, err := c.trust.Resolve(p)
		if err != nil {
			return nil, 0, &Untrusted{err}
		}
		of, err := fsutil.OpenRegular(p, os.O_RDONLY, 0)
		if err != nil {
			return nil, 0, err
		}
		f = of
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, 0, err
	}
	if !st.Mode().IsRegular() {
		return nil, 0, errors.New(it.Ref() + " is not a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(n)))
	return data, st.Size(), err
}

// wellKnown are the names of files that a repository keeps for itself, such
// as its readme and license, in lower case and without their extension.
var wellKnown = map[string]bool{
	"readme": true, "agents": true, "claude": true, "gemini": true, "changelog": true, "license": true,
	"licence": true, "contributing": true, "code_of_conduct": true, "security": true,
}

// WellKnown reports whether rel, a slash-separated path in a source, is a
// file that the source's repository keeps for itself rather than as
// context: a readme, a license or an agent's own instruction file in any
// folder, or anything in .github. Names compare in any case, with or
// without an extension.
func WellKnown(rel string) bool {
	for dir := range strings.SplitSeq(path.Dir(rel), "/") {
		if strings.EqualFold(dir, ".github") {
			return true
		}
	}
	base := path.Base(rel)
	return wellKnown[strings.ToLower(strings.TrimSuffix(base, path.Ext(base)))]
}
