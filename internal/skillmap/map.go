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
const Version = 2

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
	// Skills are the skills that take a name, in name order.
	Skills []Skill `json:"skills"`
	// Diagnostics are the skills that take no name, in search order, and
	// the problems of the source.
	Diagnostics []Diagnostic `json:"diagnostics,omitempty"`
}

// Skill is a folder with a SKILL.md that takes a name.
type Skill struct {
	// Name is the declared key, or its SKILL.md name, or its folder's,
	// written as Name writes it.
	Name string `json:"name"`
	// Dir is its folder, slash-separated, relative to the source's top:
	// "." for the top.
	Dir string `json:"dir"`
	// Description is its SKILL.md description, "" when it isn't read.
	Description string `json:"description"`
}

// Severities of a diagnostic.
const (
	// Error: the source offers no names.
	Error = "error"
	// Warning: a skill that something is wrong with, or a problem of the
	// source that leaves out only part of it.
	Warning = "warning"
	// Notice: a skill that takes no name by design.
	Notice = "notice"
)

// Diagnostic is a skill that takes no name, or a problem of the source.
type Diagnostic struct {
	Severity string `json:"severity"`
	Message  string `json:"message"`
	// Name is the name the skill would take, "" when it has none.
	Name string `json:"name,omitempty"`
	// Dir is the skill's folder: "" for a problem of the source, and for a
	// declared skill whose entry names no usable folder.
	Dir string `json:"dir,omitempty"`
	// HiddenBy is the folder of the skill that has the name, for a skill
	// that takes no name only because an earlier one has it.
	HiddenBy string `json:"hidden_by,omitempty"`
}

// String is d as one line: the skill's folder, or its name, and why it
// takes no name, or the problem.
func (d Diagnostic) String() string {
	switch {
	case d.Dir != "":
		return d.Dir + ": " + d.Message
	case d.Name != "":
		return "skill " + d.Name + ": " + d.Message
	}
	return d.Message
}

// Failed says why the source offers no names, such as a search over its
// limits or a manifest that can't be read; "" when it does.
func (m *Map) Failed() string {
	for _, d := range m.Diagnostics {
		if d.Severity == Error {
			return d.Message
		}
	}
	return ""
}

// Lookup is the skill that takes name, nil when none does.
func (m *Map) Lookup(name string) *Skill {
	for i := range m.Skills {
		if m.Skills[i].Name == name {
			return &m.Skills[i]
		}
	}
	return nil
}

// Hidden are the skills hidden behind the one that takes name.
func (m *Map) Hidden(name string) []Diagnostic {
	var out []Diagnostic
	for _, d := range m.Diagnostics {
		if d.HiddenBy != "" && d.Name == name {
			out = append(out, d)
		}
	}
	return out
}

// Unnamed is the first skill that would take name and takes none for a
// reason of its own, nil when there is none.
func (m *Map) Unnamed(name string) *Diagnostic {
	for i, d := range m.Diagnostics {
		if d.Name != "" && d.HiddenBy == "" && d.Name == name {
			return &m.Diagnostics[i]
		}
	}
	return nil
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
	for _, s := range m.Skills {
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
