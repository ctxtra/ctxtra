// Package skillmap finds the skills of a source and keeps the map from each
// skill's name to its folder. The search is the skills CLI's (1.9.1), so a
// name is the one skills.sh shows. A repo source's map is computed once for
// each commit in ctxtra's store and kept with its files; a dir source is
// searched when a session or a command uses its names.
package skillmap

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ctxtra/ctxtra/internal/fsutil"
	"github.com/ctxtra/ctxtra/internal/trust"
)

// Version is the format of the map file that this binary reads and writes.
const Version = 1

// File is where a stored commit keeps its map, under its top. No commit can
// have a .git path, so nothing from the repository can replace it.
const File = ".git/ctxtra-skills"

// maxFileBytes bounds the map file: the store's limit of files, each a
// skill with a long path and description.
const maxFileBytes = 64 << 20

// Map is what ctxtra knows of a source's skills.
type Map struct {
	Version int `json:"version"`
	// Declared: the source's manifest has a top-level skills key, which
	// gives exactly its skills; the source is not searched.
	Declared bool `json:"declared,omitempty"`
	// Skills are every candidate, in search order: those that take a name,
	// those hidden behind another with the same name, and those that take
	// no name, with the reason.
	Skills []Skill `json:"skills"`
	// Failed says why the source offers no names, such as a search over its
	// limits or a manifest that can't be read; "" when it does.
	Failed string `json:"failed,omitempty"`
	// Errors are problems of single skills, such as a declared folder
	// without a SKILL.md or a link the trust rules refuse.
	Errors []string `json:"errors,omitempty"`
}

// Skill is a folder with a SKILL.md that the search found or the manifest
// declares.
type Skill struct {
	// Name is the name it takes, or would take: the declared key, or its
	// SKILL.md name, or its folder's, written as Name writes it. "" when it
	// has none.
	Name string `json:"name,omitempty"`
	// Written is the SKILL.md name as written, when it isn't Name.
	Written string `json:"written,omitempty"`
	// Dir is its folder, slash-separated, relative to the source's top:
	// "." for the top.
	Dir         string `json:"dir"`
	Description string `json:"description,omitempty"`
	// Found is how it was found: Top, Folder, SkillsSh, Plugin, Fallback or
	// Declared.
	Found string `json:"found"`
	// In is the folder searched when it was found, "" for the top and the
	// fallback.
	In string `json:"in,omitempty"`
	// Plugin is the plugin whose folders it was found in.
	Plugin string `json:"plugin,omitempty"`
	// Reason is why it takes no name, "" when it takes one; Detail says
	// more. A Hidden skill's name is taken by the skill in HiddenBy.
	Reason   string `json:"reason,omitempty"`
	Detail   string `json:"detail,omitempty"`
	HiddenBy string `json:"hiddenBy,omitempty"`
}

// How a skill was found.
const (
	Top      = "top"
	Folder   = "folder"
	SkillsSh = "skills.sh.json"
	Plugin   = "plugin"
	Fallback = "fallback"
	Declared = "declared"
)

// Why a skill takes no name.
const (
	// Hidden: an earlier skill in the search order has the name.
	Hidden = "hidden"
	// Invalid: a session would refuse its SKILL.md.
	Invalid = "invalid"
	// Unreadable: its SKILL.md can't be read, such as a link the trust
	// rules refuse.
	Unreadable = "unreadable"
	// Internal: its metadata marks it as a tool for working on the source.
	Internal = "internal"
	// Installed: skills-lock.json lists it, under an agent folder: an
	// installed copy.
	Installed = "installed"
	// Nameless: a skill at the source's top without a name; its folder's
	// name isn't part of the source.
	Nameless = "nameless"
	// BadName: its name is empty or too long once written as a name.
	BadName = "bad-name"
	// Broken: a declared folder that can't be used.
	Broken = "broken"
	// Beyond: only the search of the whole source finds it, and that
	// search doesn't count when the known folders have skills.
	Beyond = "beyond"
)

// Named reports whether s takes its name.
func (s *Skill) Named() bool { return s.Reason == "" }

// Lookup is the skill that takes name, nil when none does.
func (m *Map) Lookup(name string) *Skill {
	for i := range m.Skills {
		if s := &m.Skills[i]; s.Named() && s.Name == name {
			return s
		}
	}
	return nil
}

// Others are the skills with name that don't take it: hidden behind the
// one that does, or taking no name.
func (m *Map) Others(name string) []*Skill {
	var out []*Skill
	for i := range m.Skills {
		if s := &m.Skills[i]; !s.Named() && s.Name == name {
			out = append(out, s)
		}
	}
	return out
}

// Named are the skills that take a name, in name order.
func (m *Map) Named() []*Skill {
	var out []*Skill
	for i := range m.Skills {
		if s := &m.Skills[i]; s.Named() {
			out = append(out, s)
		}
	}
	slices.SortFunc(out, func(a, b *Skill) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// Close are the names that take a name and are close to name: a typo, or
// one that holds the other, closest first.
func (m *Map) Close(name string) []string {
	if len(name) > 2*MaxName {
		return nil // no name is close, and the distances would cost
	}
	type near struct {
		name string
		d    int
	}
	var found []near
	for _, s := range m.Named() {
		d := distance(name, s.Name)
		if d <= 2 || strings.Contains(s.Name, name) || strings.Contains(name, s.Name) {
			found = append(found, near{s.Name, d})
		}
	}
	slices.SortStableFunc(found, func(a, b near) int { return cmp.Compare(a.d, b.d) })
	var out []string
	for _, n := range found[:min(len(found), 3)] {
		out = append(out, n.name)
	}
	return out
}

// distance is the Levenshtein distance of a and b, in bytes.
func distance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}

// ErrNoMap is the error of Read for a stored commit without a valid map.
var ErrNoMap = errors.New("the stored commit has no skill map")

// Read reads the map of the stored commit whose top is dir. A map that is
// missing, can't be parsed or has another version is ErrNoMap.
func Read(dir string) (*Map, error) {
	file := filepath.Join(dir, filepath.FromSlash(File))
	if _, err := trust.Stored(dir, file); err != nil {
		if os.IsNotExist(err) {
			return nil, ErrNoMap
		}
		return nil, err
	}
	data, err := fsutil.ReadBounded(file, maxFileBytes)
	if err != nil {
		return nil, err
	}
	var m Map
	if err := json.Unmarshal(data, &m); err != nil || m.Version != Version {
		return nil, ErrNoMap
	}
	return &m, nil
}

// Write writes m as the map of the stored commit whose top is dir,
// replacing the one there as a whole.
func Write(dir string, m *Map) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if len(data) > maxFileBytes {
		return fmt.Errorf("the skill map is larger than %d bytes", maxFileBytes)
	}
	return fsutil.WriteFile(filepath.Join(dir, filepath.FromSlash(File)), append(data, '\n'), 0o400)
}
