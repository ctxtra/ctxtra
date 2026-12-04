package source

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ctxtra/ctxtra/internal/fsutil"
	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/trust"
)

var (
	ErrSymlink = errors.New("a symlink, which a repo source leaves out")
	ErrGit     = errors.New(".git is not a path of a source")
	errNested  = errors.New("in a nested repository or submodule, which a repo source leaves out")
)

// StoredFiles opens files relative to a generation's root.
func StoredFiles(dir string) fs.FS { return commitFS{dir: paths.Real(dir)} }

// CheckoutFiles applies the same rules to a working folder and hides
// nested repositories as the commit's store would.
func CheckoutFiles(dir string) fs.FS { return commitFS{dir: paths.Real(dir), checkout: true} }

// CanonicalPath reports the path that name leads to in the source, if known.
func CanonicalPath(fsys fs.FS, name string) string {
	if f, ok := fsys.(interface{ CanonicalPath(string) string }); ok {
		return f.CanonicalPath(name)
	}
	return name
}

type commitFS struct {
	dir      string
	checkout bool
}

func (f commitFS) root(name string) (*os.Root, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	if err := commitPathError(name); err != nil {
		return nil, err
	}
	return os.OpenRoot(f.dir)
}

func commitPathError(name string) error {
	for part := range strings.SplitSeq(name, "/") {
		if strings.EqualFold(part, ".git") {
			return ErrGit
		}
	}
	return nil
}

func (f commitFS) checked(root *os.Root, name string) (string, fs.FileInfo, error) {
	local := filepath.FromSlash(name)
	info, err := root.Stat(local)
	if err != nil {
		for p := name; p != "."; p = path.Dir(p) {
			part := filepath.FromSlash(p)
			if fi, err := root.Lstat(part); err == nil && fi.Mode()&fs.ModeSymlink != 0 {
				if _, err := root.Stat(part); err != nil {
					return "", nil, ErrSymlink
				}
			}
		}
		return "", nil, err
	}
	real, err := filepath.EvalSymlinks(filepath.Join(f.dir, local))
	if err != nil {
		return "", nil, err
	}
	rel, err := filepath.Rel(f.dir, real)
	if err != nil {
		return "", nil, err
	}
	if err := commitPathError(filepath.ToSlash(rel)); err != nil {
		return "", nil, ErrSymlink
	}
	if f.checkout {
		if rel != local && !f.checkoutLinks(root, local) {
			return "", nil, ErrSymlink
		}
		for p := rel; p != "."; p = filepath.Dir(p) {
			if _, err := root.Lstat(filepath.Join(p, ".git")); err == nil {
				if rel != local {
					return "", nil, ErrSymlink
				}
				return "", nil, errNested
			}
		}
	}
	return rel, info, nil
}

// checkoutLinks excludes routes through checkout entries absent from the
// stored commit, even when a later component leads back to a regular file.
func (f commitFS) checkoutLinks(root *os.Root, local string) bool {
	links, err := trust.Links(filepath.Join(f.dir, local))
	if err != nil {
		return false
	}
	top, err := root.Stat(".")
	if err != nil {
		return false
	}
	for _, link := range links {
		rel, err := filepath.Rel(f.dir, link)
		if err != nil {
			return false
		}
		target, err := root.Readlink(rel)
		if err != nil || !validLinkTarget(filepath.ToSlash(target)) {
			return false
		}
		probe := filepath.Dir(rel)
		for part := range strings.SplitSeq(filepath.ToSlash(target), "/") {
			probe += string(filepath.Separator) + part
			if _, err := root.Lstat(probe + string(filepath.Separator) + ".git"); err == nil {
				if info, err := root.Stat(probe); err != nil || !os.SameFile(info, top) {
					return false
				}
			}
		}
	}
	return true
}

func (f commitFS) CanonicalPath(name string) string {
	root, err := f.root(name)
	if err != nil {
		return name
	}
	defer root.Close()
	for p := name; p != "."; p = path.Dir(p) {
		if rel, _, err := f.checked(root, p); err == nil {
			return path.Join(filepath.ToSlash(rel), strings.TrimPrefix(name, p))
		}
	}
	return name
}

func (f commitFS) Stat(name string) (fs.FileInfo, error) {
	root, err := f.root(name)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	_, info, err := f.checked(root, name)
	return info, err
}

func (f commitFS) Open(name string) (fs.File, error) {
	root, err := f.root(name)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	rel, _, err := f.checked(root, name)
	if err != nil {
		return nil, err
	}
	file, err := fsutil.OpenFileInRoot(root, rel)
	if err != nil {
		return nil, err
	}
	return &commitFile{File: file, fs: f, name: name}, nil
}

type commitFile struct {
	*os.File
	fs   commitFS
	name string
}

func (f *commitFile) ReadDir(n int) ([]fs.DirEntry, error) {
	entries, err := f.File.ReadDir(n)
	return slices.DeleteFunc(entries, func(e fs.DirEntry) bool {
		if strings.EqualFold(e.Name(), ".git") {
			return true
		}
		if f.fs.checkout && e.IsDir() {
			_, err := f.fs.Stat(path.Join(f.name, e.Name()))
			return errors.Is(err, errNested)
		}
		return false
	}), err
}
