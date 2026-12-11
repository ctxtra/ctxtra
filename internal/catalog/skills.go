package catalog

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ctxtra/ctxtra/internal/config"
	"github.com/ctxtra/ctxtra/internal/fix"
	"github.com/ctxtra/ctxtra/internal/fsutil"
	"github.com/ctxtra/ctxtra/internal/manifest"
	"github.com/ctxtra/ctxtra/internal/skillmap"
)

// Limits of the search of a dir source, which runs when a session uses its
// names: each search, and all of one catalog's searches together. Until
// they are measured, a search has a pattern's limit of folder entries.
const (
	maxSearchEntries = maxGlobEntries
	maxSearchBytes   = 16 << 20
	maxSearchTotal   = 4 * maxGlobEntries
)

// ErrNoSkillMap is a downloaded commit without the skill map that source
// download writes.
var ErrNoSkillMap = errors.New("the accepted commit has no skill map yet")

// EntryFix is the fix of an entry's error err: download a commit without a
// skill map.
func EntryFix(err error) fix.Fix {
	if errors.Is(err, ErrNoSkillMap) {
		return fix.Fix{Kind: fix.Download}
	}
	return fix.Fix{}
}

// SkillMap is the skill map of active source s: the stored one of its
// accepted commit, the one given for another commit in a review, or a
// search of a dir source, read once. A source that offers no names, such
// as one whose stored commit has no valid map or whose search is over its
// limits, gives an error that says so.
func (c *Catalog) SkillMap(s *Source) (*skillmap.Map, error) {
	if s.State != Active {
		return nil, &Unavailable{s}
	}
	if !s.skillsRead {
		s.skillsRead = true
		s.skills, s.skillsErr = c.readSkillMap(s)
	}
	return s.skills, s.skillsErr
}

func (c *Catalog) readSkillMap(s *Source) (*skillmap.Map, error) {
	if err := c.use(s); err != nil {
		return nil, err
	}
	var m *skillmap.Map
	switch {
	case s.givenSkills != nil:
		m = s.givenSkills
	case s.fsys != nil:
		m = skillmap.Search(skillmap.CaseExact(s.fsys), skillmap.Options{})
	case s.Live():
		// Past the session's total, a search fails at once; skills that
		// the manifest declares need none.
		left := max(maxSearchTotal-c.searched.entries, 1)
		lf := &liveFS{c: c, top: s.Top, cap: min(maxSearchEntries, left)}
		m = skillmap.Search(lf, skillmap.Options{MaxEntries: min(maxSearchEntries, left), MaxBytes: maxSearchBytes})
		c.searched.entries += lf.listed
		if m.Failed() != "" && !m.Declared && left < maxSearchEntries {
			return m, fmt.Errorf("source %s offers no skill names: the session's searches list more than %d folder entries together; "+
				"declare its skills in its %s, or bind them by folder with skill-dirs", s.Name, maxSearchTotal, manifest.FileName)
		}
	default:
		var err error
		if m, err = skillmap.Read(s.Top); err != nil {
			if errors.Is(err, skillmap.ErrNoMap) {
				return nil, fmt.Errorf("source %s: %w; run `ctxtra source download`", s.Name, ErrNoSkillMap)
			}
			return nil, fmt.Errorf("source %s: its skill map can't be read: %v", s.Name, err)
		}
	}
	if m.Failed() != "" {
		hint := ""
		if !m.Declared {
			hint = fmt.Sprintf("; declare its skills in its %s, or bind them by folder with skill-dirs", manifest.FileName)
		}
		return m, fmt.Errorf("source %s offers no skill names: %s%s", s.Name, m.Failed(), hint)
	}
	return m, nil
}

// WithSkillMap is the catalog with source name's skill map m: what another
// commit of it has, for the review of an update. It is for a catalog made
// by WithFiles.
func (c *Catalog) WithSkillMap(name string, m *skillmap.Map) *Catalog {
	if s := c.sources[name]; s != nil {
		s.givenSkills = m
	}
	return c
}

// searchUse is what a catalog's searches of dir sources spent.
type searchUse struct{ entries int }

// NameError is the error of a skill name that a source or the config
// doesn't have. Hint is how to bind a skill with that name that takes
// none, or names close to it.
type NameError struct {
	Ref  string
	Msg  string
	Hint string
}

func (e *NameError) Error() string {
	if e.Hint == "" {
		return e.Msg
	}
	return e.Msg + "; " + e.Hint
}

// Names are the skill folders that positive entry e of a skills list, as
// the config writes it, names: a skill of a source's map, or one the
// config declares, each in name order for a pattern. A source whose
// content can't be used gives *Unavailable.
func (c *Catalog) Names(e config.Entry) ([]Item, []error) {
	found, errs := c.named(e)
	var items []Item
	for _, f := range found {
		items = append(items, f.Item)
	}
	return items, errs
}

// Named is a skill that a name entry resolves to: its folder, and the
// skills with its name that it hides.
type Named struct {
	Item
	Name   string
	Hidden []Item
}

// ResolveNames is Names with the hidden skills of each name.
func (c *Catalog) ResolveNames(e config.Entry) ([]Named, []error) { return c.named(e) }

func (c *Catalog) named(e config.Entry) ([]Named, []error) {
	if !e.InSource {
		return c.declared(e)
	}
	s := c.sources[e.Source]
	switch {
	case s == nil:
		return nil, []error{fmt.Errorf("%s: the config has no source %s", e.Text, e.Source)}
	case s.State != Active:
		return nil, []error{&Unavailable{s}}
	}
	m, err := c.SkillMap(s)
	if err != nil {
		return nil, []error{fmt.Errorf("%s: %w", e.Text, err)}
	}
	var out []Named
	var errs []error
	for i := range m.Skills {
		sk := &m.Skills[i]
		if !nameMatch(e.Value, sk.Name) {
			continue
		}
		it, err := c.mapItem(s, sk)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", e.Text, err))
			continue
		}
		n := Named{Item: it, Name: sk.Name}
		for _, o := range m.Hidden(sk.Name) {
			n.Hidden = append(n.Hidden, c.sourceItem(s, o.Dir))
		}
		out = append(out, n)
	}
	if len(out) == 0 && len(errs) == 0 {
		errs = append(errs, c.unknownName(e, s, m))
	}
	return out, errs
}

// unknownName is the error of entry e, which names no skill of map m of
// source s.
func (c *Catalog) unknownName(e config.Entry, s *Source, m *skillmap.Map) error {
	ne := &NameError{Ref: e.Text, Msg: fmt.Sprintf("%s: source %s has no skill %s", e.Text, s.Name, e.Value)}
	if hasMeta(e.Value) {
		ne.Msg = fmt.Sprintf("%s matches no skill of source %s", e.Text, s.Name)
		return ne
	}
	switch o := m.Unnamed(e.Value); {
	case o != nil && o.Dir == "":
		ne.Hint = "its skill can't be used: " + o.Message
		return ne
	case o != nil:
		ne.Hint = fmt.Sprintf("its skill in %s takes no name (%s); bind it by folder: skill-dirs: ['%s:%s']", o.Dir, o.Message, s.Name, o.Dir)
		return ne
	}
	if close := m.Close(e.Value); len(close) > 0 {
		for i, n := range close {
			close[i] = s.Name + ":" + n
		}
		ne.Hint = "did you mean " + strings.Join(close, " or ") + "?"
	}
	return ne
}

// declared are the config's own skills that bare entry e names.
func (c *Catalog) declared(e config.Entry) ([]Named, []error) {
	var out []Named
	var errs []error
	var known []string
	for _, d := range c.conf.Skills {
		if d.Err == nil {
			known = append(known, d.Name)
		}
		if !nameMatch(e.Value, d.Name) {
			continue
		}
		if d.Err != nil {
			errs = append(errs, fmt.Errorf("%s: the config's skill %s has errors", e.Text, d.Name))
			continue
		}
		it, err := c.Folder(d.Folder)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: the config's skill %s: %w", e.Text, d.Name, err))
			continue
		}
		out = append(out, Named{Item: it, Name: d.Name})
	}
	if len(out) == 0 && len(errs) == 0 {
		ne := &NameError{Ref: e.Text, Msg: fmt.Sprintf("%s: the config declares no skill %s", e.Text, e.Value)}
		m := &skillmap.Map{}
		for _, n := range known {
			m.Skills = append(m.Skills, skillmap.Skill{Name: n})
		}
		switch close := m.Close(e.Value); {
		case hasMeta(e.Value):
			ne.Msg = fmt.Sprintf("%s matches no skill that the config declares", e.Text)
		case len(close) > 0:
			ne.Hint = "did you mean " + strings.Join(close, " or ") + "?"
		}
		errs = append(errs, ne)
	}
	slices.SortStableFunc(out, func(a, b Named) int { return strings.Compare(a.Name, b.Name) })
	return out, errs
}

// Folder is the one skill folder that a declared skill's folder f names,
// literally: a path on disk or SOURCE:PATH. It needs a regular SKILL.md.
func (c *Catalog) Folder(f config.Entry) (Item, error) {
	if !f.InSource {
		base, rest := c.diskBase(f.Value)
		dir := filepath.Join(base, filepath.FromSlash(rest))
		found, errs := c.glob(nil, filepath.Dir(dir), EscapeMeta(filepath.Base(dir)), f.Value, Skills, true, nil)
		switch {
		case len(found) == 0:
			return Item{}, firstErr(errs, f.Value)
		case len(found) != 1 || found[0] != filepath.Base(dir):
			// The skill folders in it, not the folder itself.
			return Item{}, firstErr(nil, f.Value)
		}
		return Item{Path: dir}, nil
	}
	s := c.sources[f.Source]
	switch {
	case s == nil:
		return Item{}, fmt.Errorf("the config has no source %s", f.Source)
	case s.State != Active:
		return Item{}, &Unavailable{s}
	}
	rel := path.Clean(f.Value)
	found, errs := c.Paths(config.Entry{Text: f.Text, InSource: true, Source: s.Name, Value: EscapeMeta(rel)}, Skills)
	if len(found) != 1 || found[0].Rel != rel {
		return Item{}, firstErr(errs, f.Text)
	}
	return found[0], nil
}

func firstErr(errs []error, what string) error {
	if len(errs) > 0 {
		return errs[0]
	}
	return fmt.Errorf("%s is not a skill folder with a SKILL.md", what)
}

// mapItem is the folder of sk in source s, checked as a path entry of the
// source would be: it holds a regular SKILL.md that the trust rules allow.
func (c *Catalog) mapItem(s *Source, sk *skillmap.Skill) (Item, error) {
	if sk.Dir == "." {
		return c.sourceItem(s, "."), nil
	}
	found, errs := c.Paths(config.Entry{Text: s.Name + ":" + sk.Dir, InSource: true, Source: s.Name, Value: EscapeMeta(sk.Dir)}, Skills)
	if len(found) != 1 {
		return Item{}, firstErr(errs, s.Name+":"+sk.Dir)
	}
	return found[0], nil
}

// sourceItem is folder rel of source s.
func (c *Catalog) sourceItem(s *Source, rel string) Item {
	return Item{Path: filepath.Join(s.Top, filepath.FromSlash(rel)), Source: s.Name, Rel: rel, stored: !s.Live()}
}

// liveFS is a dir source's folder for the search: what the trust rules let
// a path entry of the source read, and no more. A link that they refuse is
// listed, so the search reports it, but nothing behind it is read.
type liveFS struct {
	c   *Catalog
	top string
	// cap bounds the entries of one folder that are read.
	cap int
	// listed counts the entries listed, for the catalog's total.
	listed int
}

func (l *liveFS) full(name string) (string, error) {
	if !fs.ValidPath(name) {
		return "", &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	return filepath.Join(l.top, filepath.FromSlash(name)), nil
}

// resolve is the real path of name, when the trust rules allow reading it.
func (l *liveFS) resolve(name string) (string, error) {
	full, err := l.full(name)
	if err != nil {
		return "", err
	}
	if from, _, ok := l.c.overlaid(full); ok {
		full = from
	}
	real, err := l.c.trust.Resolve(full)
	if err != nil {
		return "", &Untrusted{err}
	}
	return real, nil
}

func (l *liveFS) Open(name string) (fs.File, error) {
	real, err := l.resolve(name)
	if err != nil {
		return nil, err
	}
	return os.Open(real)
}

func (l *liveFS) Stat(name string) (fs.FileInfo, error) {
	real, err := l.resolve(name)
	if err != nil {
		return nil, err
	}
	return os.Stat(real)
}

func (l *liveFS) ReadFile(name string) ([]byte, error) {
	real, err := l.resolve(name)
	if err != nil {
		return nil, err
	}
	return fsutil.ReadBounded(real, config.MaxFileBytes)
}

// ReadDir lists folder name, a link to a folder as a folder. A folder the
// trust rules refuse can't be listed: its file names could be someone
// else's too.
func (l *liveFS) ReadDir(name string) ([]fs.DirEntry, error) {
	real, err := l.resolve(name)
	if err != nil {
		return nil, err
	}
	if err := l.c.trust.Check(filepath.Join(real, ".ctxtra-glob")); err != nil {
		return nil, &Untrusted{err}
	}
	f, err := os.Open(real)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	entries, err := f.ReadDir(l.cap + 1)
	if err != nil && err != io.EOF {
		return nil, err
	}
	if len(entries) > l.cap {
		l.listed += len(entries)
		return nil, fmt.Errorf("the search lists more than %d folder entries: %w", l.cap, skillmap.ErrLimit)
	}
	slices.SortFunc(entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	l.listed += len(entries) + 1
	for i, e := range entries {
		if e.Type()&fs.ModeSymlink == 0 {
			continue
		}
		if fi, err := os.Stat(filepath.Join(real, e.Name())); err == nil && fi.IsDir() {
			entries[i] = linkedDir{e.Name()}
		}
	}
	return entries, nil
}

// linkedDir is a link to a folder, listed as a folder.
type linkedDir struct{ name string }

func (d linkedDir) Name() string               { return d.name }
func (d linkedDir) IsDir() bool                { return true }
func (d linkedDir) Type() fs.FileMode          { return fs.ModeDir }
func (d linkedDir) Info() (fs.FileInfo, error) { return nil, errors.New("a link") }

// NameUse is how a positive skills entry resolved: each name it matched,
// with its folder and the skills hidden behind it.
type NameUse struct {
	Entry string
	Named []Named
}

// paths are the folders that u resolved to.
func (u NameUse) paths() []string {
	var out []string
	for _, n := range u.Named {
		out = append(out, n.Path)
	}
	return out
}

// SkillEntries are the skill folders that the positive entries of a skills
// list and then of a skill-dirs list add, as the config writes them, each
// once, at its first position.
func (c *Catalog) SkillEntries(names, dirs []config.Entry) ([]Item, []NameUse, []EntryError) {
	var items []Item
	var uses []NameUse
	var errs []EntryError
	for _, e := range names {
		if e.Err != nil || e.Not {
			continue
		}
		found, ferrs := c.named(e)
		for _, err := range ferrs {
			errs = append(errs, EntryError{e, err})
		}
		if len(found) > 0 {
			uses = append(uses, NameUse{Entry: e.Text, Named: found})
		}
		for _, n := range found {
			items = addItem(items, n.Item)
		}
	}
	for _, e := range dirs {
		if e.Err != nil || e.Not {
			continue
		}
		found, ferrs := c.Paths(e, Skills)
		for _, err := range ferrs {
			errs = append(errs, EntryError{e, err})
		}
		items = addItems(items, found)
	}
	return items, uses, errs
}

// SkillExclusion is a ! entry of a skills or skill-dirs list, as the config
// writes it, resolved: a name to the folder that takes it; a folder by its
// path as text, and a folder without a SKILL.md also to the skill folders in
// it, as the entry would add them.
type SkillExclusion struct {
	Entry config.Entry
	// name: an entry of skills. paths are the folders it resolves to.
	name  bool
	paths map[string]bool
}

// Excludes reports whether x leaves out skill folder it.
func (x SkillExclusion) Excludes(c *Catalog, it Item) bool {
	return x.paths[it.Path] || !x.name && c.Excludes(x.Entry, it)
}

// SkillExclusions resolves the ! entries of a skills list and a skill-dirs
// list. A name exclusion that can't be checked, because its source or its
// map can't be read, is an error, and closed is true: what the lists add
// must then be left out, as it may hold what the entry would remove. One of
// a source that isn't on this machine removes nothing, as entries that use
// such a source add nothing.
func (c *Catalog) SkillExclusions(names, dirs []config.Entry) (out []SkillExclusion, errs []EntryError, closed bool) {
	for _, e := range names {
		if e.Err != nil || !e.Not {
			continue
		}
		x := SkillExclusion{Entry: e, name: true, paths: map[string]bool{}}
		found, ferrs := c.named(e)
		for _, err := range ferrs {
			var u *Unavailable
			var ne *NameError
			switch {
			case errors.As(err, &ne), errors.As(err, &u) && u.Source.State == NotHere:
			default:
				errs = append(errs, EntryError{e, fmt.Errorf("%w; it can't be checked, so the skills it could leave out are left out too", err)})
				closed = true
			}
		}
		for _, n := range found {
			x.paths[n.Path] = true
		}
		out = append(out, x)
	}
	for _, e := range dirs {
		if e.Err != nil || !e.Not {
			continue
		}
		x := SkillExclusion{Entry: e, paths: map[string]bool{}}
		if !hasMeta(e.Value) {
			pos := e
			pos.Not, pos.Text = false, strings.TrimPrefix(e.Text, "!")
			found, ferrs := c.Paths(pos, Skills)
			for _, it := range found {
				x.paths[it.Path] = true
			}
			for _, err := range ferrs {
				// A folder that can't be listed or read may hold what the
				// entry would leave out.
				if errors.Is(err, errGlobLimit) || errors.As(err, new(*Unreadable)) || IsUntrusted(err) {
					errs = append(errs, EntryError{e, fmt.Errorf("%s: %w; it can't be checked, so the skills it could leave out are left out too", e.Text, err)})
					closed = true
				}
			}
		}
		out = append(out, x)
	}
	return out, errs, closed
}
