package fsutil

import (
	"io/fs"
	"os"
	"path"
)

// MaxTraversalEntries bounds entries visited through directory patterns and links.
const MaxTraversalEntries = 10000

// FolderCycle reports whether name leads back to one of its ancestors.
func FolderCycle(name string, stat func(string) (fs.FileInfo, bool)) bool {
	if name == "." {
		return false
	}
	fi, ok := stat(name)
	if !ok || !fi.IsDir() {
		return false
	}
	for dir := path.Dir(name); ; dir = path.Dir(dir) {
		if parent, ok := stat(dir); ok && sameFile(fi, parent) {
			return true
		}
		if dir == "." {
			return false
		}
	}
}

func sameFile(a, b fs.FileInfo) bool {
	if info, ok := a.(interface{ SameFile(fs.FileInfo) bool }); ok {
		return info.SameFile(b)
	}
	return os.SameFile(a, b)
}

// IsDir reports whether entry is a directory or a link to one.
func IsDir(fsys fs.FS, name string, entry fs.DirEntry) bool {
	if entry.Type()&fs.ModeSymlink != 0 {
		info, err := fs.Stat(fsys, name)
		return err == nil && info.IsDir()
	}
	return entry.IsDir()
}
