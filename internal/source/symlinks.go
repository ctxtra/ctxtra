package source

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/ctxtra/ctxtra/internal/fsutil"
	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/trust"
)

// Source paths cannot contain .git, so the generation's metadata cannot
// replace a file from the commit.
const symlinksFile = ".git/ctxtra-symlinks"
const linkSupportFile = ".git/ctxtra-links-v1"

func writeLink(dir, name, target string) error {
	file := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	if !validLinkTarget(target) {
		return nil
	}
	err := os.Symlink(filepath.FromSlash(target), file)
	if errors.Is(err, syscall.ENAMETOOLONG) {
		return nil
	}
	return err
}

func validLinkTarget(target string) bool {
	return target != "" && len(target) <= maxPathBytes && !filepath.IsAbs(target) &&
		filepath.VolumeName(target) == "" && !strings.ContainsAny(target, "\\\x00") && commitPathError(target) == nil
}

// validateLinks runs before store metadata is written. The private tree
// contains only names from the selected commit folder.
func validateLinks(dir string, entries []Entry) (map[string]string, []Skipped, error) {
	if !hasLinks(entries) {
		return nil, nil, nil
	}
	dir = paths.Real(dir)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	known := map[string]bool{".": true}
	for _, e := range entries {
		for p := e.Path; !known[p]; p = path.Dir(p) {
			known[p] = true
		}
	}
	links := map[string]string{}
	var omitted []Skipped
	recheck := false
	for _, e := range entries {
		if !e.Link {
			continue
		}
		name := filepath.FromSlash(e.Path)
		if _, err := root.Stat(name); err == nil {
			// The root check controls containment. The resolved name lets
			// snapshots read the corresponding Git blob on demand.
			target, err := filepath.EvalSymlinks(filepath.Join(dir, name))
			if err != nil {
				return nil, nil, err
			}
			rel, err := filepath.Rel(dir, target)
			if err != nil {
				return nil, nil, err
			}
			if target := filepath.ToSlash(rel); known[target] {
				links[e.Path] = target
				continue
			}
			recheck = true
		}
		omitted = append(omitted, Skipped{e.Path, "symlink"})
	}
	for _, e := range omitted {
		if err := root.Remove(filepath.FromSlash(e.Path)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, nil, err
		}
	}
	if recheck {
		// A case-insensitive disk may have resolved a chain through one
		// of the links just removed.
		for _, e := range entries {
			if _, ok := links[e.Path]; !ok {
				continue
			}
			name := filepath.FromSlash(e.Path)
			if _, err := root.Stat(name); err != nil {
				if err := root.Remove(name); err != nil {
					return nil, nil, err
				}
				delete(links, e.Path)
				omitted = append(omitted, Skipped{e.Path, "symlink"})
			}
		}
	}
	return links, omitted, nil
}

func hasLinks(entries []Entry) bool {
	for _, e := range entries {
		if e.Link {
			return true
		}
	}
	return false
}

// snapshotLinks validates the layout without reading regular Git blobs.
func (r *Repo) snapshotLinks(ctx context.Context, entries []Entry) (map[string]string, []Skipped, error) {
	if !hasLinks(entries) {
		return nil, nil, nil
	}
	dir, err := os.MkdirTemp(filepath.Dir(r.dir), ".links-")
	if err != nil {
		return nil, nil, err
	}
	defer os.RemoveAll(dir)
	var links []Entry
	for _, e := range entries {
		if e.Link {
			links = append(links, e)
		} else if err := writeFile(dir, e, nil); err != nil {
			return nil, nil, err
		}
	}
	if err := r.readBlobs(ctx, links, func(e Entry, data []byte) error {
		return writeLink(dir, e.Path, string(data))
	}); err != nil {
		return nil, nil, err
	}
	return validateLinks(dir, entries)
}

func writeSymlinks(dir string, skipped []Skipped) error {
	links := []string{}
	for _, entry := range skipped {
		if entry.Kind == "symlink" {
			links = append(links, entry.Path)
		}
	}
	data := strings.Join(links, "\n")
	if len(links) != 0 {
		data += "\n"
	}
	if err := fsutil.WriteFile(filepath.Join(dir, filepath.FromSlash(symlinksFile)), []byte(data), 0o400); err != nil {
		return err
	}
	return fsutil.WriteFile(filepath.Join(dir, filepath.FromSlash(linkSupportFile)), nil, 0o400)
}

// NeedsLinkRefresh reports whether a download predates support for links
// and omitted at least one.
func NeedsLinkRefresh(url, subdir, commit string) bool {
	return needsLinkRefresh(GenDir(url, subdir, commit))
}

func needsLinkRefresh(dir string) bool {
	if _, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(linkSupportFile))); !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	links, err := StoredSymlinks(dir)
	return err == nil && len(links) != 0
}

// StoredSymlinks reads the paths omitted from a generation, without
// consulting the cache or opening any link or link target.
func StoredSymlinks(dir string) ([]string, error) {
	file := filepath.Join(dir, filepath.FromSlash(symlinksFile))
	if _, err := trust.Stored(dir, file); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	b, err := fsutil.ReadBounded(file, MaxEntries*(maxPathBytes+1))
	if err != nil {
		return nil, err
	}
	data := strings.TrimSuffix(string(b), "\n")
	if data == "" {
		return nil, nil
	}
	links := strings.Split(data, "\n")
	if len(links) > MaxEntries {
		return nil, fmt.Errorf("more than %d stored symlink paths", MaxEntries)
	}
	for _, link := range links {
		if err := CheckPath(link); err != nil {
			return nil, err
		}
	}
	return links, nil
}

// SymlinkPaths are the paths a snapshot leaves out, relative to its top.
func (s *Snapshot) SymlinkPaths() ([]string, error) {
	var links []string
	for _, entry := range s.Skipped {
		if entry.Kind == "symlink" {
			links = append(links, entry.Path)
		}
	}
	return links, nil
}
