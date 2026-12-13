package source

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"path"
	"slices"
	"strings"
	"sync"
	"time"
)

// Snapshot is the folder subdir of one commit, read from ctxtra's copy of
// the repository in the cache: what the update review reads. Its paths
// and links match the generation that accepting the commit would write.
type Snapshot struct {
	r      *Repo
	ctx    context.Context
	files  map[string]Entry
	dirs   map[string][]fs.DirEntry
	links  map[string]string
	routes map[string][]string
	// Skipped are the symlinks and submodules the store leaves out.
	Skipped []Skipped

	mu    sync.Mutex
	blobs map[string][]byte
}

// Snapshot reads the files of commit's folder subdir, after checking the
// whole commit against the limits, as Materialize does. ctx bounds every
// later read too.
func (r *Repo) Snapshot(ctx context.Context, commit, subdir string) (*Snapshot, error) {
	entries, skipped, err := r.Files(ctx, commit, subdir)
	if err != nil {
		return nil, err
	}
	links, routes, omitted, err := r.snapshotLinks(ctx, entries)
	if err != nil {
		return nil, err
	}
	s := &Snapshot{r: r, ctx: ctx, files: map[string]Entry{}, dirs: map[string][]fs.DirEntry{".": nil},
		links: links, routes: routes, Skipped: append(skipped, omitted...), blobs: map[string][]byte{}}
	slices.SortFunc(s.Skipped, func(a, b Skipped) int { return strings.Compare(a.Path, b.Path) })
	for _, e := range entries {
		s.addDir(path.Dir(e.Path))
		if e.Link {
			continue
		}
		s.files[e.Path] = e
		dir := path.Dir(e.Path)
		s.dirs[dir] = append(s.dirs[dir], entryInfo{name: path.Base(e.Path), size: e.Size, mode: fileMode(e)})
	}
	for name := range links {
		dir := path.Dir(name)
		s.dirs[dir] = append(s.dirs[dir], entryInfo{name: path.Base(name), mode: fs.ModeSymlink})
	}
	for _, list := range s.dirs {
		slices.SortFunc(list, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	}
	return s, nil
}

func (s *Snapshot) addDir(dir string) {
	if _, known := s.dirs[dir]; known {
		return
	}
	parent := path.Dir(dir)
	s.addDir(parent)
	s.dirs[dir] = nil
	s.dirs[parent] = append(s.dirs[parent], entryInfo{name: path.Base(dir), dir: true, id: dir})
}

// CanonicalPath returns the commit path reached through any kept links.
func (s *Snapshot) CanonicalPath(name string) string {
	return s.TracePath(name, nil)
}

// TracePath returns the commit path reached by name and visits each link it uses.
func (s *Snapshot) TracePath(name string, use func(string)) string {
	if len(s.links) == 0 {
		return name
	}
	dir := "."
	for part := range strings.SplitSeq(name, "/") {
		dir = path.Join(dir, part)
		if target, ok := s.links[dir]; ok {
			if use != nil {
				for _, link := range s.routes[dir] {
					use(link)
				}
			}
			dir = target
		}
	}
	return dir
}

// File is the regular entry reached by name.
func (s *Snapshot) File(name string) (Entry, bool) {
	e, ok := s.files[s.CanonicalPath(name)]
	return e, ok
}

// LinkTargets reports the files and folders reached by links within dirs.
func (s *Snapshot) LinkTargets(dirs []string, use func(string)) (files, folders []string) {
	if len(s.links) == 0 || len(dirs) == 0 {
		return nil, nil
	}
	queue := slices.Clone(dirs)
	seen := map[string]bool{}
	seenTargets := map[string]bool{}
	for i := 0; i < len(queue); i++ {
		dir := s.CanonicalPath(queue[i])
		if seen[dir] {
			continue
		}
		seen[dir] = true
		for _, child := range s.dirs[dir] {
			name := path.Join(dir, child.Name())
			if target, ok := s.links[name]; ok {
				for _, link := range s.routes[name] {
					use(link)
				}
				if seenTargets[target] {
					continue
				}
				seenTargets[target] = true
				if _, isDir := s.dirs[target]; isDir {
					folders = append(folders, target)
					queue = append(queue, target)
				} else {
					files = append(files, target)
				}
			} else if child.IsDir() {
				queue = append(queue, name)
			}
		}
	}
	return files, folders
}

// Entries are the regular files of the snapshot, sorted by path.
func (s *Snapshot) Entries() []Entry {
	out := make([]Entry, 0, len(s.files))
	for _, e := range s.files {
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b Entry) int { return strings.Compare(a.Path, b.Path) })
	return out
}

func fileMode(e Entry) fs.FileMode {
	if e.Exec {
		return 0o500
	}
	return 0o400
}

// Open opens a file or folder of the snapshot.
func (s *Snapshot) Open(name string) (fs.File, error) {
	fi, err := s.Stat(name)
	if err != nil {
		return nil, err
	}
	if fi.IsDir() {
		return &dirFile{info: fi.(entryInfo), entries: s.dirs[s.CanonicalPath(name)]}, nil
	}
	data, err := s.ReadFile(name)
	if err != nil {
		return nil, err
	}
	return &file{info: fi.(entryInfo), data: data}, nil
}

// Stat describes a file or folder of the snapshot.
func (s *Snapshot) Stat(name string) (fs.FileInfo, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "stat", Path: name, Err: fs.ErrInvalid}
	}
	real := s.CanonicalPath(name)
	if e, ok := s.files[real]; ok {
		return entryInfo{name: path.Base(name), size: e.Size, mode: fileMode(e)}, nil
	}
	if _, ok := s.dirs[real]; ok {
		return entryInfo{name: path.Base(name), dir: true, id: real}, nil
	}
	return nil, &fs.PathError{Op: "stat", Path: name, Err: fs.ErrNotExist}
}

// ReadDir lists a folder of the snapshot, sorted by name.
func (s *Snapshot) ReadDir(name string) ([]fs.DirEntry, error) {
	fi, err := s.Stat(name)
	switch {
	case err != nil:
		return nil, err
	case !fi.IsDir():
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: fs.ErrInvalid}
	}
	return slices.Clone(s.dirs[s.CanonicalPath(name)]), nil
}

// ReadFile is the content of a file of the snapshot, read from git once.
func (s *Snapshot) ReadFile(name string) ([]byte, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "read", Path: name, Err: fs.ErrInvalid}
	}
	real := s.CanonicalPath(name)
	e, ok := s.files[real]
	if !ok {
		if _, dir := s.dirs[real]; dir {
			return nil, &fs.PathError{Op: "read", Path: name, Err: fs.ErrInvalid}
		}
		return nil, &fs.PathError{Op: "read", Path: name, Err: fs.ErrNotExist}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if b, ok := s.blobs[e.OID]; ok {
		return bytes.Clone(b), nil
	}
	b, err := s.r.ReadBlob(s.ctx, e)
	if err != nil {
		return nil, &fs.PathError{Op: "read", Path: name, Err: err}
	}
	s.blobs[e.OID] = b
	return bytes.Clone(b), nil
}

type entryInfo struct {
	name string
	size int64
	mode fs.FileMode
	dir  bool
	id   string
}

func (i entryInfo) Name() string { return i.name }
func (i entryInfo) Size() int64  { return i.size }
func (i entryInfo) Mode() fs.FileMode {
	if i.dir {
		return fs.ModeDir | 0o500
	}
	return i.mode
}
func (i entryInfo) ModTime() time.Time         { return time.Time{} }
func (i entryInfo) IsDir() bool                { return i.dir }
func (i entryInfo) Sys() any                   { return nil }
func (i entryInfo) Type() fs.FileMode          { return i.Mode().Type() }
func (i entryInfo) Info() (fs.FileInfo, error) { return i, nil }
func (i entryInfo) SameFile(other fs.FileInfo) bool {
	o, ok := other.(entryInfo)
	return ok && i.dir && o.dir && i.id == o.id
}

type file struct {
	info entryInfo
	data []byte
	off  int
}

func (f *file) Stat() (fs.FileInfo, error) { return f.info, nil }
func (f *file) Close() error               { return nil }
func (f *file) Read(p []byte) (int, error) {
	if f.off >= len(f.data) {
		return 0, io.EOF
	}
	n := copy(p, f.data[f.off:])
	f.off += n
	return n, nil
}

type dirFile struct {
	info    entryInfo
	entries []fs.DirEntry
	off     int
}

func (d *dirFile) Stat() (fs.FileInfo, error) { return d.info, nil }
func (d *dirFile) Close() error               { return nil }
func (d *dirFile) Read([]byte) (int, error) {
	return 0, &fs.PathError{Op: "read", Path: d.info.name, Err: fs.ErrInvalid}
}

func (d *dirFile) ReadDir(n int) ([]fs.DirEntry, error) {
	left := d.entries[d.off:]
	if n > 0 && len(left) == 0 {
		return nil, io.EOF
	}
	if n > 0 && n < len(left) {
		left = left[:n]
	}
	d.off += len(left)
	return slices.Clone(left), nil
}

// ReadBlob is the content of the regular file e of a commit in the cache.
func (r *Repo) ReadBlob(ctx context.Context, e Entry) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	return r.gitMax(ctx, true, nil, int(e.Size), "cat-file", "blob", e.OID)
}
