package importline

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/bmatcuk/doublestar/v4"

	"github.com/ctxtra/ctxtra/internal/skillmap"
)

// Skill is a folder that an installer finds.
type Skill struct {
	// Name is the installer's name for it: the frontmatter's name for npx,
	// the folder's name for gh.
	Name string
	// Dir is its folder, slash-separated, relative to the repository's
	// top: "." for the top.
	Dir string
	// Internal: its SKILL.md marks it as internal; the skills CLI finds it
	// only when the line names it.
	Internal bool
	// Namespace and Convention are gh's: the folder above a namespaced
	// skill or a plugin's, and the path rule that found it.
	Namespace, Convention string
}

// DisplayName is the skill's name as its installer lists it: gh puts the
// namespace and some of its path rules in front.
func (s Skill) DisplayName() string {
	name := s.Name
	if s.Namespace != "" {
		name = s.Namespace + "/" + name
	}
	switch s.Convention {
	case "plugins":
		return "[plugins] " + name
	case "root":
		return "[root] " + name
	case "hidden-dir", "hidden-dir-namespaced":
		return "[hidden-dir] " + name
	}
	return name
}

// skipDirs are folders the skills CLI never enters.
var skipDirs = []string{"node_modules", ".git", "dist", "build", "__pycache__"}

// Depths of the skills CLI's search, from the folder it starts in.
const (
	knownDepth    = 3
	shallowDepth  = 1
	fallbackDepth = 5
)

// maxSmallFile bounds the files that choose folders to search.
const maxSmallFile = 1 << 20

// finder finds skills as the skills CLI 1.9.1 does, in fsys from base.
type finder struct {
	fsys     fs.FS
	base     string
	internal bool
	found    []Skill
	// read are the folders whose SKILL.md was read; names the names found.
	read, names map[string]bool
	// locked are the names in the repository's skills-lock.json.
	locked map[string]bool
}

// find lists the skills under base. internal includes the ones marked as
// internal; full searches the whole tree too, also below a skill found at
// base.
func find(fsys fs.FS, base string, internal, full bool) []Skill {
	f := &finder{fsys: fsys, base: base, internal: internal, read: map[string]bool{}, names: map[string]bool{}}
	f.readLock()
	if f.isSkill(base) {
		f.add(base)
		if len(f.found) > 0 && !full {
			return f.found
		}
	}
	type known struct {
		dir   string
		depth int
	}
	dirs := []known{{base, shallowDepth}}
	for _, d := range []string{"skills", "skills/.curated", "skills/.experimental", "skills/.system"} {
		dirs = append(dirs, known{path.Join(base, d), knownDepth})
	}
	for _, d := range skillmap.AgentDirs {
		dirs = append(dirs, known{path.Join(base, d), knownDepth})
	}
	for _, d := range f.skillsShDirs() {
		dirs = append(dirs, known{d, knownDepth})
	}
	for _, d := range f.pluginDirs() {
		dirs = append(dirs, known{d, shallowDepth})
	}
	for _, k := range dirs {
		f.walk(k.dir, 1, k.depth)
	}
	if len(f.found) == 0 || full {
		f.fallback(base, 0)
	}
	return f.found
}

// walk visits the folders in dir: a folder with a SKILL.md is a skill and
// isn't entered.
func (f *finder) walk(dir string, depth, max int) {
	entries, _ := fs.ReadDir(f.fsys, dir)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		child := path.Join(dir, e.Name())
		if f.isSkill(child) {
			f.add(child)
			continue
		}
		if depth < max && !slices.Contains(skipDirs, e.Name()) {
			f.walk(child, depth+1, max)
		}
	}
}

// fallback visits the whole tree under dir, five levels deep.
func (f *finder) fallback(dir string, depth int) {
	if depth > fallbackDepth {
		return
	}
	if f.isSkill(dir) {
		f.add(dir)
	}
	entries, _ := fs.ReadDir(f.fsys, dir)
	for _, e := range entries {
		if e.IsDir() && !slices.Contains(skipDirs, e.Name()) {
			f.fallback(path.Join(dir, e.Name()), depth+1)
		}
	}
}

func (f *finder) isSkill(dir string) bool {
	fi, err := fs.Stat(f.fsys, path.Join(dir, "SKILL.md"))
	return err == nil && fi.Mode().IsRegular()
}

// add adds the skill in dir, once: one whose SKILL.md has a name and a
// description, unless an earlier one has its name.
func (f *finder) add(dir string) {
	if f.read[dir] {
		return
	}
	f.read[dir] = true
	data, err := fs.ReadFile(f.fsys, path.Join(dir, "SKILL.md"))
	if err != nil {
		return
	}
	md, err := skillmap.ParseSkillMD(string(data))
	if err != nil || md.Name == "" || md.Internal && !f.internal || f.installed(dir, md.Name) || f.names[md.Name] {
		return
	}
	f.names[md.Name] = true
	f.found = append(f.found, Skill{Name: md.Name, Dir: path.Clean(dir), Internal: md.Internal})
}

// readLock reads the names of the repository's skills-lock.json, at its
// top whatever folder the search starts in. Only versions 1 and 2 are read.
func (f *finder) readLock() {
	var lock struct {
		Version any            `json:"version"`
		Skills  map[string]any `json:"skills"`
	}
	if !f.readJSON("skills-lock.json", &lock) || lock.Version != float64(1) && lock.Version != float64(2) {
		return
	}
	f.locked = map[string]bool{}
	for name := range lock.Skills {
		f.locked[normal(name)] = true
	}
}

// installed reports whether the skill in dir, called name, is a copy
// installed for an agent: under an agent folder, with its name or its
// folder's name in skills-lock.json.
func (f *finder) installed(dir, name string) bool {
	if len(f.locked) == 0 || !slices.ContainsFunc(skillmap.AgentDirs, func(a string) bool { return dir == a || strings.HasPrefix(dir, a+"/") }) {
		return false
	}
	return f.locked[normal(name)] || f.locked[normal(path.Base(dir))]
}

// readJSON reads file into v, and reports whether it parses.
func (f *finder) readJSON(file string, v any) bool {
	fi, err := fs.Stat(f.fsys, file)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxSmallFile {
		return false
	}
	data, err := fs.ReadFile(f.fsys, file)
	return err == nil && json.Unmarshal(data, v) == nil
}

// skillsShDirs are the folders that base's skills.sh.json names.
func (f *finder) skillsShDirs() []string {
	var doc struct {
		Paths []any `json:"paths"`
	}
	if !f.readJSON(path.Join(f.base, "skills.sh.json"), &doc) {
		return nil
	}
	var out []string
	for _, p := range doc.Paths {
		if dir, ok := relPath(p); ok && dir != "." {
			out = append(out, path.Join(f.base, dir))
		}
	}
	return out
}

// pluginDirs are the folders of the plugins of base's
// .claude-plugin/marketplace.json whose source is a path, then of its
// .claude-plugin/plugin.json: the parents of the skills each lists, then
// its skills folder.
func (f *finder) pluginDirs() []string {
	var out []string
	add := func(dir string, skills []any) {
		for _, s := range skills {
			if rel, ok := relPath(s); ok {
				out = append(out, path.Dir(path.Join(dir, rel)))
			}
		}
		out = append(out, path.Join(dir, "skills"))
	}
	var market struct {
		Metadata map[string]any   `json:"metadata"`
		Plugins  []map[string]any `json:"plugins"`
	}
	if f.readJSON(path.Join(f.base, ".claude-plugin/marketplace.json"), &market) {
		root, ok := ".", true
		if v, has := market.Metadata["pluginRoot"]; has {
			root, ok = relPath(v)
		}
		for _, p := range market.Plugins {
			if !ok || p == nil {
				continue
			}
			dir := root
			if src, has := p["source"]; has {
				rel, valid := relPath(src)
				if !valid {
					continue
				}
				dir = path.Join(root, rel)
			}
			list, _ := p["skills"].([]any)
			add(path.Join(f.base, dir), list)
		}
	}
	var plugin map[string]any
	if f.readJSON(path.Join(f.base, ".claude-plugin/plugin.json"), &plugin) {
		list, _ := plugin["skills"].([]any)
		add(f.base, list)
	}
	return out
}

// relPath is v as a folder, cleaned, when it is a path that starts with ./
// and has no .. and no \.
func relPath(v any) (string, bool) {
	p, ok := v.(string)
	if !ok || !strings.HasPrefix(p, "./") || strings.Contains(p, `\`) || slices.Contains(strings.Split(p, "/"), "..") {
		return "", false
	}
	return path.Clean(p), true
}

// ErrNoPath is the error of a line whose path isn't a folder of the
// repository.
var ErrNoPath = errors.New("not a folder of the repository")

// NotFoundError is a name of the line that the installer doesn't find.
type NotFoundError struct {
	Name string
	// Found are the skills the installer finds, to choose from.
	Found []Skill
}

func (e *NotFoundError) Error() string {
	return fmt.Sprintf("the skills CLI finds no skill %s here", e.Name)
}

// SelectNpx finds the skills the skills CLI finds for l in fsys, a commit
// of l's repository, and the ones it selects: all of them for --all or a
// lone skill, the ones l names, or none when l names none and there are
// several, for the user to pick from. A name it doesn't find is a
// *NotFoundError.
func SelectNpx(fsys fs.FS, l *Line) (found, selected []Skill, err error) {
	from := "."
	if l.Path != "" {
		from = path.Clean(l.Path)
		if fi, err := fs.Stat(fsys, from); err != nil || !fi.IsDir() {
			return nil, nil, fmt.Errorf("%s: %w", l.Path, ErrNoPath)
		}
	}
	// A line that names a skill finds the internal ones too.
	named := slices.ContainsFunc(l.Skills, func(s string) bool { return !isPattern(s) })
	found = find(fsys, from, named, false)
	missing := func(fs []Skill) string {
		for _, s := range l.Skills {
			if len(match(fs, s)) == 0 {
				return s
			}
		}
		return ""
	}
	if missing(found) != "" {
		found = find(fsys, from, named, true)
	}
	switch {
	case l.All:
		return found, found, nil
	case len(l.Skills) == 0 && len(found) == 1:
		return found, found, nil
	case len(l.Skills) == 0:
		return found, nil, nil
	}
	if name := missing(found); name != "" {
		return found, nil, &NotFoundError{Name: name, Found: found}
	}
	in := map[string]bool{}
	for _, s := range l.Skills {
		for _, m := range match(found, s) {
			in[m.Dir] = true
		}
	}
	for _, s := range found {
		if in[s.Dir] {
			selected = append(selected, s)
		}
	}
	return found, selected, nil
}

var (
	reSpace   = regexp.MustCompile(`[\s_]+`)
	reGlob    = regexp.MustCompile(`[*?\[\]{}]`)
	reExtGlob = regexp.MustCompile(`[!+@]\(`)
)

// normal is a name as the skills CLI compares names.
func normal(s string) string { return reSpace.ReplaceAllString(strings.ToLower(s), "-") }

func isPattern(s string) bool { return reGlob.MatchString(s) || reExtGlob.MatchString(s) }

// match is the skills that sel selects, as the skills CLI matches: the
// name in any case, then the name written as a skill name, then sel as a
// pattern, which leaves out internal skills.
func match(skills []Skill, sel string) []Skill {
	var out []Skill
	for _, s := range skills {
		if strings.EqualFold(s.Name, sel) {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		for _, s := range skills {
			if normal(s.Name) == normal(sel) {
				out = append(out, s)
			}
		}
	}
	if len(out) == 0 && isPattern(sel) {
		for _, s := range skills {
			if ok, _ := doublestar.Match(strings.ToLower(sel), strings.ToLower(s.Name)); ok && !s.Internal {
				out = append(out, s)
			}
		}
	}
	return out
}
