package skillmap

import (
	"io/fs"
	"path"
	"strings"
)

// CaseExact is fsys with each name counting only as its folder lists it. On
// a disk that ignores case, such as macOS's, a stored commit's Skills folder
// would also open as skills: the search must find the same skills there as
// in the commit, on every machine.
func CaseExact(fsys fs.FS) fs.FS { return &exactFS{fsys: fsys, dirs: map[string]map[string]bool{}} }

type exactFS struct {
	fsys fs.FS
	list func(string) ([]fs.DirEntry, error)
	// dirs are the names in each folder listed, nil for a folder that
	// can't be listed.
	dirs map[string]map[string]bool
}

// check says why name isn't there as written, nil when it is.
func (e *exactFS) check(op, name string) error {
	if !fs.ValidPath(name) {
		return &fs.PathError{Op: op, Path: name, Err: fs.ErrInvalid}
	}
	if name == "." {
		return nil
	}
	dir := "."
	for part := range strings.SplitSeq(name, "/") {
		names, err := e.names(dir)
		if err != nil {
			return err
		}
		if !names[part] {
			return &fs.PathError{Op: op, Path: name, Err: fs.ErrNotExist}
		}
		dir = path.Join(dir, part)
	}
	return nil
}

func (e *exactFS) names(dir string) (map[string]bool, error) {
	if names, ok := e.dirs[dir]; ok {
		return names, nil
	}
	var names map[string]bool
	entries, err := e.readDir(dir)
	if err == ErrLimit {
		return nil, err
	}
	if err == nil {
		names = make(map[string]bool, len(entries))
		for _, entry := range entries {
			names[entry.Name()] = true
		}
	}
	e.dirs[dir] = names
	return names, nil
}

func (e *exactFS) readDir(dir string) ([]fs.DirEntry, error) {
	if e.list != nil {
		return e.list(dir)
	}
	return fs.ReadDir(e.fsys, dir)
}

func (e *exactFS) Open(name string) (fs.File, error) {
	if err := e.check("open", name); err != nil {
		return nil, err
	}
	return e.fsys.Open(name)
}

func (e *exactFS) Stat(name string) (fs.FileInfo, error) {
	if err := e.check("stat", name); err != nil {
		return nil, err
	}
	return fs.Stat(e.fsys, name)
}

func (e *exactFS) ReadDir(name string) ([]fs.DirEntry, error) {
	if err := e.check("readdir", name); err != nil {
		return nil, err
	}
	return e.readDir(name)
}

func (e *exactFS) ReadFile(name string) ([]byte, error) {
	if err := e.check("read", name); err != nil {
		return nil, err
	}
	return fs.ReadFile(e.fsys, name)
}
