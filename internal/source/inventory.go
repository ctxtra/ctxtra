package source

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/ctxtra/ctxtra/internal/fsutil"
)

// Inventory is a skill folder's files and omissions at their visible paths.
type Inventory struct {
	Files   []string
	Skipped []Skipped
}

// Inventory follows links inside dir. Each visited path spends from left.
// A caller can share left across several selected skill folders.
func (s *Snapshot) Inventory(dir string, left *int, omissions bool) (Inventory, error) {
	target := s.CanonicalPath(dir)
	w := inventoryWalk{snap: s, left: left, ancestors: map[string]bool{}, omissions: omissions}
	for p := dir; p != "."; p = path.Dir(p) {
		w.ancestors[s.CanonicalPath(path.Dir(p))] = true
	}
	if err := w.walk(dir, target, true); err != nil {
		return Inventory{}, err
	}
	slices.Sort(w.result.Files)
	slices.SortFunc(w.result.Skipped, func(a, b Skipped) int { return strings.Compare(a.Path, b.Path) })
	return w.result, nil
}

type inventoryWalk struct {
	snap      *Snapshot
	left      *int
	ancestors map[string]bool
	omissions bool
	result    Inventory
}

func (w *inventoryWalk) spend(n int) error {
	*w.left -= n
	if *w.left < 0 {
		return fmt.Errorf("the traversal visits more than %d folder entries", fsutil.MaxTraversalEntries)
	}
	return nil
}

func (w *inventoryWalk) walk(dir, target string, linked bool) error {
	if strings.Count(dir, "/") > maxPathDepth {
		return fmt.Errorf("the traversal goes more than %d folders deep", maxPathDepth)
	}
	entries := w.snap.dirs[target]
	if err := w.spend(len(entries) + 1); err != nil {
		return err
	}
	if linked && w.omissions {
		if err := w.addSkipped(dir, target); err != nil {
			return err
		}
	}
	w.ancestors[target] = true
	defer delete(w.ancestors, target)
	for _, e := range entries {
		name, real := path.Join(dir, e.Name()), path.Join(target, e.Name())
		dest, isLink := w.snap.links[real]
		if isLink {
			real = dest
		}
		if _, ok := w.snap.dirs[real]; ok {
			if !w.ancestors[real] {
				if err := w.walk(name, real, isLink); err != nil {
					return err
				}
			}
		} else if _, ok := w.snap.files[real]; ok {
			w.result.Files = append(w.result.Files, name)
		}
	}
	return nil
}

func (w *inventoryWalk) addSkipped(dir, target string) error {
	prefix := ""
	if target != "." {
		prefix = target + "/"
	}
	start, _ := slices.BinarySearchFunc(w.snap.Skipped, prefix, func(e Skipped, prefix string) int {
		return strings.Compare(e.Path, prefix)
	})
	for _, e := range w.snap.Skipped[start:] {
		rel, ok := strings.CutPrefix(e.Path, prefix)
		if !ok {
			break
		}
		if err := w.spend(1); err != nil {
			return err
		}
		w.result.Skipped = append(w.result.Skipped, Skipped{Path: path.Join(dir, rel), Kind: e.Kind})
	}
	return nil
}
