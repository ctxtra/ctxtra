package skillmap

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"slices"
	"strings"

	"github.com/ctxtra/ctxtra/internal/config"
	"github.com/ctxtra/ctxtra/internal/fsutil"
	"github.com/ctxtra/ctxtra/internal/manifest"
	"github.com/ctxtra/ctxtra/internal/yamlx"
)

// Options give limits for one search. Zero uses the traversal limit for
// entries and leaves bytes unlimited.
type Options struct {
	// MaxEntries bounds the folder entries the search lists.
	MaxEntries int
	// MaxBytes bounds the bytes of the files it reads.
	MaxBytes int
}

// ErrLimit is the error of an fs.FS that won't list a folder that is over
// the search's limits: the search stops, as over its own limits.
var ErrLimit = errors.New("over the search's limits")

// maxSmallFile bounds the files that choose folders to search, and the
// manifest.
const maxSmallFile = 1 << 20

// skipDirs are never entered.
var skipDirs = []string{"node_modules", ".git", "dist", "build", "__pycache__"}

// Depths of the search, from the known folder it starts in.
const (
	knownDepth    = 3
	shallowDepth  = 1
	fallbackDepth = 5
)

// Search is the skill map of the source whose files fsys has at its top.
// A manifest with a top-level skills key gives exactly the skills it
// declares; otherwise the source is searched as the skills CLI 1.9.1
// searches a repository. fsys must not follow links that the source's trust
// rules refuse; its errors are reported for the folder or skill they are
// in.
func Search(fsys fs.FS, opt Options) *Map {
	limit := fsutil.MaxTraversalEntries
	if opt.MaxEntries > 0 {
		limit = min(limit, opt.MaxEntries)
	}
	s := &searcher{fsys: fsys, opt: opt, limit: limit, m: &Map{Version: Version, Skills: []Skill{}},
		seen: map[string]bool{}, names: map[string]string{}}
	var exact *exactFS
	if f, ok := fsys.(*exactFS); ok {
		exact = &exactFS{fsys: f.fsys, dirs: map[string]map[string]bool{}}
		s.fsys = exact
	}
	if !s.declared() {
		if exact != nil {
			exact.list = func(dir string) ([]fs.DirEntry, error) { return s.listExact(exact.fsys, dir) }
		}
		s.search()
	}
	if s.over != "" {
		return &Map{Version: Version, Declared: s.m.Declared, Skills: []Skill{}, Diagnostics: []Diagnostic{{Severity: Error, Message: s.over}}}
	}
	slices.SortStableFunc(s.m.Skills, func(a, b Skill) int { return strings.Compare(a.Name, b.Name) })
	return s.m
}

type searcher struct {
	fsys  fs.FS
	opt   Options
	m     *Map
	limit int
	// entries and bytes are what the search has spent; over says why it
	// stopped, "" until it does.
	entries, bytes int
	over           string
	// seen are the folders whose SKILL.md was read.
	seen map[string]bool
	// names are the folders of the skills that take each name.
	names map[string]string
	// locked are the names that skills-lock.json lists.
	locked map[string]bool
}

// known is a folder that the search visits, and how deep.
type known struct {
	dir   string
	depth int
}

func (s *searcher) search() {
	s.readLock()
	if ok, err := s.skillFile("."); ok && s.candidate(".", err) {
		return
	}
	dirs := []known{{".", shallowDepth}}
	for _, d := range []string{"skills", "skills/.curated", "skills/.experimental", "skills/.system"} {
		dirs = append(dirs, known{d, knownDepth})
	}
	for _, d := range AgentDirs {
		dirs = append(dirs, known{d, knownDepth})
	}
	dirs = append(dirs, s.skillsShDirs()...)
	dirs = append(dirs, s.pluginDirs()...)
	for _, k := range dirs {
		if s.over != "" {
			return
		}
		s.walk(k.dir, 1, k)
	}
	// A search with limits, of a live folder in a session, doesn't look
	// for skills beyond it: that would spend its budget on what it can't
	// bind.
	if len(s.names) == 0 || s.opt.MaxEntries == 0 && s.opt.MaxBytes == 0 {
		s.fallback(".", 0, len(s.names) > 0)
	}
}

// walk visits the folders in dir, from depth: a folder with a SKILL.md is a
// candidate and isn't entered.
func (s *searcher) walk(dir string, depth int, k known) {
	for _, e := range s.readDir(dir) {
		if s.over != "" {
			return
		}
		child := path.Join(dir, e.Name())
		if !fsutil.IsDir(s.fsys, child, e) {
			continue
		}
		if ok, err := s.skillFile(child); ok {
			s.candidate(child, err)
			continue
		}
		if depth >= k.depth || slices.Contains(skipDirs, e.Name()) {
			continue
		}
		s.walk(child, depth+1, k)
	}
}

// fallback visits the whole source, five levels deep, skills in skills
// included. With beyond, the known folders gave names, so the fallback
// doesn't count: the skills only it finds take no name, and are kept so the
// listing can show how to bind them by folder.
func (s *searcher) fallback(dir string, depth int, beyond bool) {
	if depth > fallbackDepth || s.over != "" {
		return
	}
	if ok, err := s.skillFile(dir); ok {
		if !beyond {
			s.candidate(dir, err)
		} else if !s.seen[dir] {
			s.seen[dir] = true
			name := ""
			if md, err := s.skillMD(dir, err); err == nil && md.Name != "" {
				name = Name(md.Name)
			} else if dir != "." {
				name = Name(path.Base(dir))
			}
			if s.over == "" {
				s.skip(Notice, name, dir, "only the search of the whole source finds it, which runs when the known folders have no skill")
			}
		}
	}
	for _, e := range s.readDir(dir) {
		if s.over != "" {
			return
		}
		child := path.Join(dir, e.Name())
		if fsutil.IsDir(s.fsys, child, e) && !slices.Contains(skipDirs, e.Name()) {
			s.fallback(child, depth+1, beyond)
		}
	}
}

// candidate adds the skill in dir, once, with the name it takes or why it
// takes none; statErr is why its SKILL.md can't be read. It reports
// whether the skill takes a name.
func (s *searcher) candidate(dir string, statErr error) bool {
	if s.seen[dir] {
		return false
	}
	s.seen[dir] = true
	md, err := s.skillMD(dir, statErr)
	raw := md.Name
	if raw == "" && dir != "." {
		raw = path.Base(dir)
	}
	name := Name(raw)
	switch {
	case s.over != "":
	case err != nil && statErr != nil:
		s.skip(Warning, name, dir, fmt.Sprintf("SKILL.md can't be read: %v", err))
	case err != nil:
		s.skip(Warning, name, dir, fmt.Sprintf("a session would refuse its SKILL.md: %v", err))
	case md.Name == "" && dir == ".":
		s.skip(Warning, name, dir, "a skill at the source's top needs a name in its SKILL.md: the folder's name isn't part of the source")
	case nameProblem(name) != "":
		s.skip(Warning, name, dir, nameProblem(name))
	case md.Internal:
		s.skip(Notice, name, dir, "its SKILL.md marks it as internal (metadata.internal)")
	case s.installed(dir, raw):
		s.skip(Notice, name, dir, "skills-lock.json lists it: a copy installed for an agent")
	case s.names[name] != "":
		s.hide(name, dir)
	default:
		s.names[name] = dir
		s.m.Skills = append(s.m.Skills, Skill{Name: name, Dir: dir, Description: md.Description})
		return true
	}
	return false
}

// skip adds the skill in dir, which takes no name, with why.
func (s *searcher) skip(severity, name, dir, why string) {
	s.m.Diagnostics = append(s.m.Diagnostics, Diagnostic{Severity: severity, Message: why, Name: name, Dir: dir})
}

// hide adds the skill in dir, which an earlier skill with name hides.
func (s *searcher) hide(name, dir string) {
	by := s.names[name]
	s.m.Diagnostics = append(s.m.Diagnostics, Diagnostic{Severity: Notice, Message: by + " has the name " + name, Name: name, Dir: dir, HiddenBy: by})
}

// warn adds a problem of the source.
func (s *searcher) warn(msg string) {
	s.m.Diagnostics = append(s.m.Diagnostics, Diagnostic{Severity: Warning, Message: msg})
}

// skillFile reports whether dir has a SKILL.md file. One that is there but
// can't be checked, such as a link the trust rules refuse, counts, with
// its error.
func (s *searcher) skillFile(dir string) (bool, error) {
	if s.over != "" {
		return false, nil
	}
	fi, err := fs.Stat(s.fsys, path.Join(dir, "SKILL.md"))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	case err != nil:
		return true, err
	}
	return fi.Mode().IsRegular(), nil
}

// skillMD reads and parses the SKILL.md in dir as a session would.
func (s *searcher) skillMD(dir string, statErr error) (SkillMD, error) {
	if statErr != nil {
		return SkillMD{}, statErr
	}
	data, err := s.read(path.Join(dir, "SKILL.md"), config.MaxFileBytes)
	if err != nil {
		return SkillMD{}, err
	}
	return ParseSkillMD(string(data))
}

// installed reports whether the skill in dir, called raw, is an installed
// copy: under an agent folder, with its name or its folder's name in
// skills-lock.json.
func (s *searcher) installed(dir, raw string) bool {
	if len(s.locked) == 0 || !slices.ContainsFunc(AgentDirs, func(a string) bool { return dir == a || strings.HasPrefix(dir, a+"/") }) {
		return false
	}
	return s.locked[Name(raw)] || s.locked[Name(path.Base(dir))]
}

// readLock reads the names of a committed skills-lock.json. A file that
// doesn't parse, or has no version 1 or later, lists nothing.
func (s *searcher) readLock() {
	var lock struct {
		Version any            `json:"version"`
		Skills  map[string]any `json:"skills"`
	}
	data, err := s.read("skills-lock.json", maxSmallFile)
	if err != nil || json.Unmarshal(data, &lock) != nil {
		return
	}
	if v, ok := lock.Version.(float64); !ok || v < 1 {
		return
	}
	s.locked = map[string]bool{}
	for name := range lock.Skills {
		s.locked[Name(name)] = true
	}
}

// skillsShDirs are the folders that a top-level skills.sh.json names.
func (s *searcher) skillsShDirs() []known {
	var doc map[string]any
	if !s.readJSON("skills.sh.json", &doc) {
		return nil
	}
	list, _ := doc["paths"].([]any)
	var out []known
	for _, p := range list {
		if dir, ok := relPath(p); ok && dir != "." {
			out = append(out, known{dir, knownDepth})
		}
	}
	return out
}

// pluginDirs are the folders of the plugins of .claude-plugin/marketplace.json
// whose source is a path in the source, then of .claude-plugin/plugin.json:
// the parents of the skills each lists, then its skills folder.
func (s *searcher) pluginDirs() []known {
	var out []known
	add := func(base string, plugin map[string]any) {
		list, _ := plugin["skills"].([]any)
		for _, p := range list {
			if rel, ok := relPath(p); ok {
				out = append(out, known{path.Dir(path.Join(base, rel)), shallowDepth})
			}
		}
		out = append(out, known{path.Join(base, "skills"), shallowDepth})
	}
	var market map[string]any
	if s.readJSON(".claude-plugin/marketplace.json", &market) {
		root, ok := ".", true
		if meta, _ := market["metadata"].(map[string]any); meta != nil {
			if v, has := meta["pluginRoot"]; has {
				root, ok = relPath(v)
			}
		}
		plugins, _ := market["plugins"].([]any)
		for _, p := range plugins {
			plugin, _ := p.(map[string]any)
			if !ok || plugin == nil {
				continue
			}
			base := root
			if src, has := plugin["source"]; has {
				rel, valid := relPath(src)
				if !valid {
					continue
				}
				base = path.Join(root, rel)
			}
			add(base, plugin)
		}
	}
	var plugin map[string]any
	if s.readJSON(".claude-plugin/plugin.json", &plugin) {
		add(".", plugin)
	}
	return out
}

// relPath is v as a folder in the source, cleaned, when it is a path that
// starts with ./ and has no .. and no \.
func relPath(v any) (string, bool) {
	p, ok := v.(string)
	if !ok || !strings.HasPrefix(p, "./") || strings.Contains(p, `\`) || slices.Contains(strings.Split(p, "/"), "..") {
		return "", false
	}
	return path.Clean(p), true
}

// readJSON reads file into v, and reports whether it parses.
func (s *searcher) readJSON(file string, v any) bool {
	data, err := s.read(file, maxSmallFile)
	return err == nil && json.Unmarshal(data, v) == nil
}

// declared reads the manifest, and reports whether it decides the skills:
// it has a top-level skills key, or it can't be read.
func (s *searcher) declared() bool {
	data, err := s.read(manifest.FileName, maxSmallFile)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return false
	case err != nil:
		s.m.Declared, s.over = true, fmt.Sprintf("%s can't be read: %v", manifest.FileName, err)
		return true
	}
	mf := manifest.Parse(data)
	switch {
	case mf.Unreadable:
		s.m.Declared, s.over = true, fmt.Sprintf("%s can't be read: %v", manifest.FileName, mf.Errors[0])
		return true
	case !mf.HasSkills:
		return false
	}
	s.m.Declared = true
	// The folder limit is the search's: declared skills are what a large
	// source uses instead. The bytes limit stays, for what declare reads.
	s.opt.MaxEntries = 0
	for _, e := range mf.Errors {
		// The errors of the skills key itself; a declared skill's own error
		// comes with that skill.
		if e.Part == (yamlx.Part{Kind: "key", Name: "skills"}) || e.Part.Kind == "skill" && !slices.ContainsFunc(mf.Skills,
			func(d *config.DeclaredSkill) bool { return d.Err == e }) {
			s.warn(e.Error())
		}
	}
	for _, d := range mf.Skills {
		s.declare(d)
	}
	return true
}

// declare adds the declared skill d. A broken one takes no name, and has
// no folder to bind instead: its message names the folder.
func (s *searcher) declare(d *config.DeclaredSkill) {
	dir := path.Clean(d.Folder.Value)
	fail := func(msg string) { s.skip(Warning, d.Name, "", msg) }
	if d.Err != nil {
		fail(d.Err.Msg)
		return
	}
	fi, err := fs.Stat(s.fsys, dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		fail(dir + " is not in the source")
		return
	case err != nil:
		fail(fmt.Sprintf("%s can't be read: %v", dir, err))
		return
	case !fi.IsDir():
		fail(dir + " is not a folder")
		return
	}
	ok, statErr := s.skillFile(dir)
	switch {
	case statErr != nil:
		fail(fmt.Sprintf("%s can't be read: %v", path.Join(dir, "SKILL.md"), statErr))
		return
	case !ok:
		fail(dir + " has no SKILL.md")
		return
	}
	sk := Skill{Name: d.Name, Dir: dir}
	// Past the bytes it may read, a declared skill keeps its name, without
	// a description; a session still checks its SKILL.md.
	if s.opt.MaxBytes == 0 || s.bytes < s.opt.MaxBytes {
		md, err := s.skillMD(dir, nil)
		switch {
		case s.over != "":
			s.over = ""
			s.bytes = s.opt.MaxBytes
		case err != nil:
			fail(fmt.Sprintf("a session would refuse %s: %v", path.Join(dir, "SKILL.md"), err))
			return
		default:
			sk.Description = md.Description
		}
	}
	if s.names[sk.Name] != "" {
		s.hide(sk.Name, dir)
		return
	}
	s.names[sk.Name] = dir
	s.m.Skills = append(s.m.Skills, sk)
}

// readDir lists dir, sorted by name, within the limits. A folder that
// can't be listed lists nothing; one that isn't there or isn't a folder is
// no error.
func (s *searcher) readDir(dir string) []fs.DirEntry {
	if s.over != "" || fsutil.FolderCycle(dir, func(name string) (fs.FileInfo, bool) {
		fi, err := fs.Stat(s.fsys, name)
		return fi, err == nil
	}) {
		return nil
	}
	entries, err := fs.ReadDir(s.fsys, dir)
	if errors.Is(err, ErrLimit) {
		if s.over == "" {
			s.over = strings.TrimSuffix(err.Error(), ": "+ErrLimit.Error())
		}
		return nil
	}
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) && !isNotDir(s.fsys, dir) {
			s.warn(fmt.Sprintf("%s can't be read: %v", dir, err))
		}
		return nil
	}
	if _, exact := s.fsys.(*exactFS); !exact && s.spend(len(entries)+1) != nil {
		return nil
	}
	slices.SortFunc(entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	return entries
}

func (s *searcher) spend(n int) error {
	s.entries += n
	if s.entries > s.limit {
		s.over = fmt.Sprintf("the search lists more than %d folder entries", s.limit)
		return ErrLimit
	}
	return nil
}

// listExact charges the directory entries that a case-sensitive lookup
// reads, even when the search doesn't enter that directory.
func (s *searcher) listExact(fsys fs.FS, dir string) ([]fs.DirEntry, error) {
	if err := s.spend(1); err != nil {
		return nil, err
	}
	info, err := fs.Stat(fsys, dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, &fs.PathError{Op: "readdir", Path: dir, Err: fs.ErrInvalid}
	}
	f, err := fsys.Open(dir)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	d, ok := f.(fs.ReadDirFile)
	if !ok {
		return nil, &fs.PathError{Op: "readdir", Path: dir, Err: fs.ErrInvalid}
	}
	var entries []fs.DirEntry
	for {
		batch, err := d.ReadDir(s.limit - s.entries + 1)
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		if limitErr := s.spend(len(batch)); limitErr != nil {
			return nil, limitErr
		}
		entries = append(entries, batch...)
		if errors.Is(err, io.EOF) {
			return entries, nil
		}
	}
}

// isNotDir reports whether dir is there and isn't a folder.
func isNotDir(fsys fs.FS, dir string) bool {
	fi, err := fs.Stat(fsys, dir)
	return err == nil && !fi.IsDir()
}

// read reads file, at most limit bytes, within the search's limits.
func (s *searcher) read(file string, limit int) ([]byte, error) {
	fi, err := fs.Stat(s.fsys, file)
	switch {
	case err != nil:
		return nil, err
	case !fi.Mode().IsRegular():
		return nil, fmt.Errorf("%s is not a regular file", file)
	case fi.Size() > int64(limit):
		return nil, fmt.Errorf("%s is larger than %d bytes", file, limit)
	}
	data, err := fs.ReadFile(s.fsys, file)
	if err != nil {
		return nil, err
	}
	if len(data) > limit {
		return nil, fmt.Errorf("%s is larger than %d bytes", file, limit)
	}
	s.bytes += len(data)
	if s.opt.MaxBytes > 0 && s.bytes > s.opt.MaxBytes {
		s.over = fmt.Sprintf("the search reads more than %d bytes", s.opt.MaxBytes)
		return nil, errors.New(s.over)
	}
	return data, nil
}
