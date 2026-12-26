package catalog

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bmatcuk/doublestar/v4"

	"github.com/ctxtra/ctxtra/internal/config"
	"github.com/ctxtra/ctxtra/internal/fsutil"
	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/source"
	"github.com/ctxtra/ctxtra/internal/trust"
)

// Kind is what a path entry adds.
type Kind int

const (
	// Files: instruction files.
	Files Kind = iota
	// Skills: skill folders, each with a SKILL.md.
	Skills
)

// maxGlobEntries bounds the folder entries one pattern may visit.
const maxGlobEntries = fsutil.MaxTraversalEntries

var errGlobLimit = errors.New("the pattern visits more than 10,000 folder entries")

// maxManifestBytes limits a manifest, which is read apart from the
// session's files.
const maxManifestBytes = 1 << 20

var readBounded = fsutil.ReadBounded

// Item is a file or a skill folder that an entry adds.
type Item struct {
	// Path is where it is: on disk, or in ctxtra's store for a repo source.
	Path string
	// Source is the source it is in, and Rel its slash-separated path from
	// the source's top; both "" for a path on disk.
	Source, Rel string
	// stored: in ctxtra's store, an update snapshot, or a checkout check.
	stored bool
}

// Child is the file name in folder it.
func (it Item) Child(name string) Item {
	c := it
	c.Path = filepath.Join(it.Path, name)
	if it.Rel != "" {
		c.Rel = path.Join(it.Rel, name)
	}
	return c
}

// Ref is how the config names it: SOURCE:PATH, or the path on disk.
func (it Item) Ref() string {
	if it.Source != "" {
		return it.Source + ":" + it.Rel
	}
	return it.Path
}

// Paths are the files or skill folders that positive entry e of an
// instructions or skills list adds, sorted, and the errors of what it
// couldn't add: folders the trust rules refuse leave out only what is in
// them. An entry that names a source whose content can't be used gives
// *Unavailable.
func (c *Catalog) Paths(e config.Entry, kind Kind) ([]Item, []error) {
	if !e.InSource {
		base, rest := c.diskBase(e.Value)
		root, pattern := path.Dir(rest), path.Base(rest)
		if hasMeta(rest) {
			root, pattern = doublestar.SplitPattern(rest)
		}
		dir := filepath.Join(base, filepath.FromSlash(root))
		found, errs := c.glob(nil, dir, pattern, e.Value, kind, true, nil)
		items := make([]Item, len(found))
		for i, rel := range found {
			items[i] = Item{Path: filepath.Join(dir, filepath.FromSlash(rel))}
		}
		return items, errs
	}
	s := c.sources[e.Source]
	pattern := path.Clean(e.Value)
	switch {
	case s == nil:
		return nil, []error{fmt.Errorf("%s: the config has no source %s", e.Text, e.Source)}
	case s.State != Active:
		return nil, []error{&Unavailable{s}}
	case pattern == ".." || strings.HasPrefix(pattern, "../"):
		return nil, []error{fmt.Errorf("%s: the path leaves its source", e.Text)}
	}
	if err := c.use(s); err != nil {
		return nil, []error{fmt.Errorf("%s: %w", e.Text, err)}
	}
	_, err := s.symlinkPaths()
	if err != nil {
		return nil, []error{fmt.Errorf("%s: %w", e.Text, err)}
	}
	found, errs := c.glob(s.contentFS(), s.Top, pattern, s.Name+":"+pattern, kind, s.Live(), s.linkTree)
	if !s.Live() {
		for _, err := range errs {
			var u *Unreadable
			if errors.As(err, &u) {
				if rel, ok := paths.Rel(s.Top, u.Path); ok {
					u.Ref = s.Name + ":" + rel
				}
			}
		}
	}
	items := make([]Item, len(found))
	for i, rel := range found {
		items[i] = c.sourceItem(s, rel)
	}
	return items, errs
}

// diskBase splits a path on disk as the config writes it into the folder it
// starts from, taken as it is, and the rest as written, slash-separated:
// absolute, starting with ~, or relative to the folder of the config's real
// file. Glob characters in the home or config folder's name stay literal.
func (c *Catalog) diskBase(p string) (base, rest string) {
	switch {
	case p == "~" || strings.HasPrefix(p, "~/"):
		base, rest = paths.Home(), strings.TrimPrefix(strings.TrimPrefix(p, "~"), "/")
	case filepath.IsAbs(p):
		base, rest = "/", strings.TrimPrefix(filepath.ToSlash(p), "/")
	default:
		base, rest = c.base, filepath.ToSlash(p)
	}
	return base, path.Clean("./" + rest)
}

// DiskPattern is the absolute pattern of a path on disk as the config
// writes it, with glob characters of the folder it starts from escaped.
func (c *Catalog) DiskPattern(p string) string {
	base, rest := c.diskBase(p)
	return path.Join(EscapeMeta(filepath.ToSlash(base)), rest)
}

// EscapeMeta is s with glob characters escaped, so that a pattern matches
// it literally.
func EscapeMeta(s string) string {
	var b strings.Builder
	for _, r := range s {
		if strings.ContainsRune(`*?[]{}\`, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// Read returns the content and checked path of it, with rd's limits. A nil
// rd uses a manifest's limit. A file outside ctxtra's store is read only
// when the trust rules allow it; when they don't, the error is *Untrusted.
func (c *Catalog) Read(it Item, rd *fsutil.Reader) ([]byte, string, error) {
	limit := maxManifestBytes
	if rd != nil {
		limit = math.MaxInt // rd's own limit
	}
	return c.readMax(it, rd, limit)
}

// readMax is read with at most limit bytes for this file.
func (c *Catalog) readMax(it Item, rd *fsutil.Reader, limit int) ([]byte, string, error) {
	p := it.Path
	if it.Source != "" {
		if err := c.sources[it.Source].repoPathError(it.Rel); err != nil {
			return nil, "", err
		}
	}
	if it.stored {
		fsys := c.sources[it.Source].contentFS()
		if rd == nil {
			data, err := fsutil.ReadFSBounded(fsys, it.Rel, limit)
			return data, filepath.Clean(p), err
		}
		p = filepath.Clean(p)
		data, err := rd.ReadFSMax(fsys, it.Rel, p, limit)
		return data, p, err
	}
	var err error
	if from, real, ok := c.overlaid(p); ok {
		if from, err = c.trust.Resolve(from); err != nil {
			return nil, "", &Untrusted{err}
		}
		var data []byte
		if rd == nil {
			data, err = readBounded(from, limit)
		} else {
			data, err = rd.ReadMax(from, limit)
		}
		return data, real, err
	}
	p, err = c.trust.Resolve(p)
	if err != nil {
		return nil, "", &Untrusted{err}
	}
	var data []byte
	if rd == nil {
		data, err = readBounded(p, limit)
	} else {
		data, err = rd.ReadMax(p, limit)
	}
	return data, p, err
}

// Untrusted is the error of a file that others can change, outside a
// trusted dir source, or that a symlink leads to.
type Untrusted struct{ Err error }

func (u *Untrusted) Error() string { return u.Err.Error() }
func (u *Untrusted) Unwrap() error { return u.Err }

// IsUntrusted reports whether err is a file the trust rules refuse.
func IsUntrusted(err error) bool {
	var u *Untrusted
	var t *trust.Error
	var d *trust.DeniedError
	return errors.As(err, &u) || errors.As(err, &t) || errors.As(err, &d)
}

func hasMeta(p string) bool { return strings.ContainsAny(p, `*?[{\`) }

// glob is what pattern, slash-separated and relative to root, matches, as
// sorted relative paths. live is a folder read from disk: symlinks are
// followed, to files for the trust check when the file is read and to
// folders after it. A folder the trust rules refuse isn't listed, and an
// entry that can't be read, such as a symlink to itself, is left out: their
// errors come with what the rest of the pattern found. Going over the
// traversal limits fails the whole pattern. ref is the pattern as the
// config names it.
func (c *Catalog) glob(fsys fs.FS, root, pattern, ref string, kind Kind, live bool, links *symlinkTree) ([]string, []error) {
	t := c.newTree(fsys, root, live, links, maxGlobEntries)
	t.pattern = hasMeta(pattern)
	what := map[Kind]string{Files: "file", Skills: "skill folder with a SKILL.md"}[kind]
	if !t.pattern {
		if t.match(pattern, kind) {
			return []string{pattern}, nil
		}
		if len(t.skipped) > 0 {
			return nil, t.skipped
		}
		full := ref
		if live {
			full = paths.Tilde(filepath.Join(root, filepath.FromSlash(pattern)))
		}
		if kind == Skills && t.isDir(pattern) {
			// A folder without a SKILL.md is the parent of the skill
			// folders in it.
			found, errs := c.glob(fsys, root, path.Join(EscapeMeta(pattern), "*"), ref, kind, live, links)
			if len(found) == 0 && len(errs) == 1 && strings.Contains(errs[0].Error(), " matches no ") {
				errs = []error{fmt.Errorf("%s has no SKILL.md, and no folder in it has one", full)}
			}
			return found, errs
		}
		return nil, []error{fmt.Errorf("%s is not a %s", full, what)}
	}
	opts := []doublestar.GlobOption{doublestar.WithFailOnIOErrors()}
	if !live {
		opts = append(opts, doublestar.WithNoFollow())
	}
	var found []string
	err := doublestar.GlobWalk(t, pattern, func(p string, d fs.DirEntry) error {
		if t.left < 0 {
			return errGlobLimit
		}
		if t.match(p, kind) {
			found = append(found, p)
		}
		if t.left < 0 {
			return errGlobLimit
		}
		return nil
	}, opts...)
	if t.left < 0 && err == nil {
		err = errGlobLimit
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, append(t.skipped, err)
	}
	if len(found) == 0 && len(t.skipped) == 0 {
		return nil, []error{fmt.Errorf("%s matches no %s", ref, what)}
	}
	slices.Sort(found)
	return slices.Compact(found), t.skipped
}

// newTree is the folder root for a walk that visits at most left entries;
// see glob for fsys, live and links.
func (c *Catalog) newTree(fsys fs.FS, root string, live bool, links *symlinkTree, left int) *tree {
	t := &tree{FS: fsys, root: root, trust: c.trust, live: live, left: left,
		ids: map[string]fileID{}, skippedPaths: map[string]bool{}, overlaid: c.overlaid}
	if links != nil {
		t.links, t.linkPaths = links.links, links.paths
	}
	if live {
		t.FS = os.DirFS(root)
	} else if t.FS == nil {
		t.FS = source.StoredFiles(root)
	}
	return t
}

// tree is a folder for glob, with a bound on the entries it visits.
type tree struct {
	fs.FS
	root        string
	trust       *trust.Policy
	live        bool
	pattern     bool
	links       map[string]bool
	linkPaths   []string
	extraDirs   map[string]map[string]fs.DirEntry
	virtualDirs map[string]bool
	left        int
	// skipped are the errors of entries left out, once each: folders the
	// trust rules refuse, and entries that can't be read, such as a symlink
	// to itself.
	skipped      []error
	skippedPaths map[string]bool
	// ids are the folders listed, by their path, for finding symlink
	// cycles.
	ids map[string]fileID
	// overlaid is Catalog.overlaid, for live folders.
	overlaid func(string) (string, string, bool)
}

// statLive is os.Stat of full, in the catalog's overlay if it is there.
func (t *tree) statLive(full string) (fs.FileInfo, error) {
	if t.overlaid != nil {
		if from, _, ok := t.overlaid(full); ok {
			full = from
		}
	}
	return os.Stat(full)
}

// fileID is what makes two paths the same folder.
type fileID struct{ fi os.FileInfo }

func (t *tree) id(name string) (os.FileInfo, bool) {
	if id, ok := t.ids[name]; ok {
		return id.fi, id.fi != nil
	}
	fi, err := t.stat(filepath.Join(t.root, filepath.FromSlash(name)))
	if err != nil {
		fi = nil
	}
	t.ids[name] = fileID{fi}
	return fi, fi != nil
}

// match reports whether p is a file or a folder with a SKILL.md file.
func (t *tree) match(p string, kind Kind) bool {
	full := filepath.Join(t.root, filepath.FromSlash(p))
	fi, err := t.stat(full)
	if err != nil {
		if kind == Skills && !t.live && os.IsNotExist(err) {
			if linkErr := t.repoPathError(path.Join(p, "SKILL.md")); linkErr != nil {
				t.skip(filepath.Join(full, "SKILL.md"), linkErr)
				return false
			}
		}
		t.skip(full, err)
		return false
	}
	if kind == Files {
		return fi.Mode().IsRegular()
	}
	if !fi.IsDir() {
		return false
	}
	md := filepath.Join(full, "SKILL.md")
	skill, err := t.stat(md)
	if err != nil {
		t.skip(md, err)
		return false
	}
	return skill.Mode().IsRegular()
}

// isDir reports whether p, relative to the tree's root, is a folder.
func (t *tree) isDir(p string) bool {
	full := filepath.Join(t.root, filepath.FromSlash(p))
	fi, err := t.stat(full)
	return err == nil && fi.IsDir()
}

func (t *tree) stat(full string) (fs.FileInfo, error) {
	if t.live {
		return t.statLive(full)
	}
	rel, err := filepath.Rel(t.root, full)
	if err != nil {
		return nil, err
	}
	rel = filepath.ToSlash(rel)
	if err := t.repoPathError(rel); err != nil {
		return nil, err
	}
	fi, err := fs.Stat(t.FS, rel)
	if os.IsNotExist(err) {
		if exists, lookupErr := t.virtualDirectory(rel); lookupErr != nil {
			return nil, lookupErr
		} else if exists {
			return virtualDir(path.Base(rel)), nil
		}
	}
	return fi, err
}

func (t *tree) spend(n int) error {
	t.left -= n
	if t.left < 0 {
		return errGlobLimit
	}
	return nil
}

func (t *tree) Open(name string) (fs.File, error) {
	if err := t.spend(1); err != nil {
		return nil, err
	}
	return t.FS.Open(name)
}

func (t *tree) Stat(name string) (fs.FileInfo, error) {
	if err := t.spend(1); err != nil {
		return nil, err
	}
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "stat", Path: name, Err: fs.ErrInvalid}
	}
	full := filepath.Join(t.root, filepath.FromSlash(name))
	fi, err := t.stat(full)
	if err != nil {
		t.skip(full, err)
		return nil, &fs.PathError{Op: "stat", Path: name, Err: fs.ErrNotExist}
	}
	return fi, nil
}

// skip records why entry full of the tree is left out; one that doesn't
// exist needs no error.
func (t *tree) skip(full string, err error) {
	if errors.Is(err, fs.ErrNotExist) || t.skippedPaths[full] {
		return
	}
	t.skippedPaths[full] = true
	var pe *fs.PathError
	if errors.As(err, &pe) {
		err = pe.Err
	}
	t.skipped = append(t.skipped, &Unreadable{Path: full, Err: err})
}

// Unreadable is the error of a file or folder that a pattern found and
// couldn't read, such as a symlink to itself: only it is left out.
type Unreadable struct {
	Path string
	// Ref names the path within its source, when there is one.
	Ref string
	Err error
}

func (u *Unreadable) Error() string {
	name := u.Ref
	if name == "" {
		name = paths.Tilde(u.Path)
	}
	return name + " can't be read: " + u.Err.Error()
}
func (u *Unreadable) Unwrap() error { return u.Err }

func (t *tree) ReadDir(name string) ([]fs.DirEntry, error) {
	if strings.Count(name, "/") > 64 {
		return nil, errors.New("the pattern goes more than 64 folders deep")
	}
	if t.live {
		// A folder the trust rules refuse isn't listed: its file names
		// could be someone else's too.
		dir := filepath.Join(t.root, filepath.FromSlash(name))
		probe := filepath.Join(dir, ".ctxtra-glob")
		if err := t.trust.Check(probe); err != nil {
			var te *trust.Error
			if errors.As(err, &te) {
				te.Path = dir
				if te.Via == probe || filepath.Base(te.Via) == ".ctxtra-glob" {
					te.Via = filepath.Dir(te.Via)
				}
			}
			if !t.skippedPaths[dir] {
				t.skippedPaths[dir] = true
				t.skipped = append(t.skipped, &Untrusted{err})
			}
			return nil, nil
		}
	}
	full := filepath.Join(t.root, filepath.FromSlash(name))
	if err := t.repoPathError(name); err != nil {
		t.skip(full, err)
		return nil, nil
	}
	children, err := t.linkChildren(name)
	if err != nil {
		return nil, err
	}
	if fsutil.FolderCycle(name, t.id) {
		return nil, nil
	}
	f, err := t.FS.Open(name)
	var entries []fs.DirEntry
	if err != nil {
		if !os.IsNotExist(err) || len(children) == 0 {
			t.skip(full, err)
			return nil, nil
		}
	} else {
		defer f.Close()
		d, ok := f.(fs.ReadDirFile)
		if !ok {
			return nil, nil
		}
		entries, err = d.ReadDir(max(t.left, 0) + 1)
		if err != nil && err != io.EOF {
			t.skip(full, err)
			return nil, nil
		}
	}
	if err := t.spend(len(entries) + 1); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for i, entry := range entries {
		seen[entry.Name()] = true
		if !t.live && entry.Type()&fs.ModeSymlink != 0 {
			if err := t.spend(1); err != nil {
				return nil, err
			}
			if fi, err := fs.Stat(t.FS, path.Join(name, entry.Name())); err == nil {
				entries[i] = fs.FileInfoToDirEntry(fi)
			} else {
				entries[i] = virtualDir(entry.Name())
			}
		}
	}
	for child, entry := range children {
		if !seen[child] {
			entries = append(entries, entry)
		}
	}
	if !t.live {
		entries = slices.DeleteFunc(entries, func(d fs.DirEntry) bool { return strings.EqualFold(d.Name(), ".git") })
	}
	slices.SortFunc(entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	return entries, nil
}
