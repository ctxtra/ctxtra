package cli

import (
	"io/fs"
	"path"
	"slices"
	"strings"

	"github.com/bmatcuk/doublestar/v4"

	"github.com/ctxtra/ctxtra/internal/catalog"
	"github.com/ctxtra/ctxtra/internal/config"
	"github.com/ctxtra/ctxtra/internal/importline"
	"github.com/ctxtra/ctxtra/internal/skillmap"
)

// sourceFolders are the skill folders of one source at one commit, to tell
// which of them a binding's entries select, as sessions resolve them.
type sourceFolders struct {
	fsys fs.FS
	m    *skillmap.Map
	src  string
}

// isSkillDir reports whether dir holds a regular SKILL.md.
func isSkillDir(fsys fs.FS, dir string) bool {
	fi, err := fs.Stat(fsys, path.Join(dir, "SKILL.md"))
	return err == nil && fi.Mode().IsRegular()
}

// skillDirs are the skill folders that a skill-dirs path selects: what a
// pattern matches that holds a SKILL.md; a folder with a SKILL.md; else
// the skill folders directly in it.
func skillDirs(fsys fs.FS, p string) []string {
	p = path.Clean(p)
	if !strings.ContainsAny(p, `*?[{\`) {
		if isSkillDir(fsys, p) {
			return []string{p}
		}
		p = catalog.EscapeMeta(p) + "/*"
	}
	matches, err := doublestar.Glob(fsys, p, doublestar.WithNoFollow())
	if err != nil {
		return nil
	}
	return slices.DeleteFunc(matches, func(d string) bool { return !isSkillDir(fsys, d) })
}

// named are the folders of the skills whose names pattern matches.
func (f *sourceFolders) named(pattern string) []string {
	var out []string
	for _, s := range f.m.Skills {
		if ok, err := doublestar.Match(pattern, s.Name); err == nil && ok {
			out = append(out, s.Dir)
		}
	}
	return out
}

// covers reports whether the plain entries of binding b select every
// folder of dirs. A binding with an exclusion doesn't count: it may leave
// out what the import adds.
func (f *sourceFolders) covers(b *config.Binding, dirs []string) bool {
	entries := slices.Concat(b.Skills, b.SkillDirs)
	if slices.ContainsFunc(entries, func(x config.Entry) bool { return x.Not }) {
		return false
	}
	has := map[string]bool{}
	for _, e := range b.Skills {
		if e.InSource && e.Source == f.src {
			for _, d := range f.named(e.Value) {
				has[d] = true
			}
		}
	}
	for _, e := range b.SkillDirs {
		if e.InSource && e.Source == f.src {
			for _, d := range skillDirs(f.fsys, e.Value) {
				has[d] = true
			}
		}
	}
	return !slices.ContainsFunc(dirs, func(d string) bool { return !has[d] })
}

func (f *sourceFolders) coveringBinding(bindings []*config.Binding, dirs []string) string {
	for _, b := range bindings {
		if f.covers(b, dirs) {
			return b.Name
		}
	}
	return ""
}

// dirsPattern is the skill-dirs pattern for the selected folders of an npx
// --all with a path: their common folder, at or under the line's path, with
// /*, when that gives exactly those folders.
func dirsPattern(fsys fs.FS, linePath string, selected []importline.Skill) (string, bool) {
	if len(selected) == 0 {
		return "", false
	}
	parent := path.Dir(selected[0].Dir)
	want := map[string]bool{}
	for _, s := range selected {
		if path.Dir(s.Dir) != parent {
			return "", false
		}
		want[s.Dir] = true
	}
	under := path.Clean(linePath)
	if parent != under && !strings.HasPrefix(parent, under+"/") {
		return "", false
	}
	pattern := catalog.EscapeMeta(parent) + "/*"
	got := skillDirs(fsys, pattern)
	if len(got) != len(want) || slices.ContainsFunc(got, func(d string) bool { return !want[d] }) {
		return "", false
	}
	return pattern, true
}
