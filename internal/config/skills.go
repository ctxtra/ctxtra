package config

import (
	"fmt"
	"strings"

	"github.com/ctxtra/ctxtra/internal/yamlx"
)

// DeclaredSkill is an entry of a top-level skills map, in the config or a
// manifest: a name for one skill folder.
type DeclaredSkill struct {
	// Name is the key: the name that bindings and collections use.
	Name string
	Pos  yamlx.Pos
	// Folder is the folder as written: a path on disk or SOURCE:PATH in the
	// config, a folder under the source in a manifest. Glob characters in it
	// are literal.
	Folder Entry
	// Err is why the entry can't be used, nil when it can. A broken entry
	// leaves out only itself.
	Err *yamlx.Error
}

// DecodeSkills reads the entries of the top-level skills map p. A key that
// is there twice is an error, and both are left out.
func DecodeSkills(d *yamlx.Doc, p yamlx.Pair, owner Owner) ([]*DeclaredSkill, []*yamlx.Error) {
	pairs, errs := NamedMap(d, p, "skill")
	var out []*DeclaredSkill
	for _, e := range pairs {
		s := decodeSkill(d, e, owner)
		if s.Err != nil {
			errs = append(errs, s.Err)
		}
		out = append(out, s)
	}
	return out, errs
}

func decodeSkill(d *yamlx.Doc, p yamlx.Pair, owner Owner) *DeclaredSkill {
	s := &DeclaredSkill{Name: p.Key, Pos: yamlx.At(p.K)}
	r := yamlx.NewReader(d, yamlx.Part{Kind: "skill", Name: p.Key}, yamlx.BrokenEntry, p.K, p.V)
	defer func() {
		if s.Err == nil && len(r.Errs) > 0 {
			s.Err = r.Errs[0]
		}
	}()
	if len(r.Errs) > 0 {
		return s
	}
	if err := CheckName(p.Key); err != nil {
		r.Fail(p.K, "%v", err)
		return s
	}
	text, ok := r.Text(p.V, p.Key)
	if !ok {
		return s
	}
	s.Folder = splitEntry(text)
	s.Folder.Pos = yamlx.At(p.V)
	if msg := checkFolder(s.Folder, owner); msg != "" {
		r.Fail(p.V, "%s", msg)
	}
	return s
}

// checkFolder checks the folder of a declared skill: one folder, in its
// source or on disk.
func checkFolder(e Entry, owner Owner) string {
	switch {
	case e.Not:
		return fmt.Sprintf("%s: a declared skill is one folder; leave out a skill in a binding or collection instead", e.Text)
	case e.InSource && owner == InManifest:
		return fmt.Sprintf("%s: a manifest declares only folders in its own source, without a source name", e.Text)
	case e.InSource:
		if msg := checkSource(e); msg != "" {
			return msg
		}
	}
	v := e.Value
	if v == "" {
		return "the folder is empty"
	}
	if e.InSource || owner == InManifest {
		if strings.HasPrefix(v, "/") || strings.HasPrefix(v, "~") {
			return fmt.Sprintf("%s: a folder in a source is relative to its top", e.Text)
		}
		if leaves(v) {
			return fmt.Sprintf("%s: the folder leaves its source", e.Text)
		}
	}
	return ""
}
