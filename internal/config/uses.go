package config

import (
	"slices"
	"strings"
)

// SourceUses are the parts of the config that name a source: what removing
// the source takes out of the config so that nothing names it any more.
type SourceUses struct {
	Source string
	// Missing is set when the config has no source of that name: only the
	// parts that still name it go.
	Missing bool
	// Parts are the parts that lose entries or go, by section in file
	// order: skills, mcp-servers, collections, bindings.
	Parts []UsePart
	// Bindings are the bindings that name the source, in file order: those
	// in Parts, and those that name a collection of the config that names
	// it.
	Bindings []string
}

// UsePart is a part of the config that names a source.
type UsePart struct {
	Section Section
	Name    string
	// Gone is set when the whole part goes; Why says why.
	Gone bool
	Why  string
	// Entries are the entries that go from a part that stays.
	Entries []UseEntry
}

// UseEntry is an entry that goes from a part.
type UseEntry struct {
	// Key is the entry's list, such as instructions or location.repo-sets.
	Key  string
	Text string
}

// SourceUses are the uses of source name in c.
//
// An entry goes when it is SOURCE:VALUE of the source, or names a part of
// the config that goes: a skill whose folder is in the source, an MCP
// server that uses one of its servers, or a collection left with nothing.
// ! entries left with nothing to leave out go too, so the part stays
// without errors. A binding left with nothing goes, and so does one whose
// location has no dirs and no positive repository entry but the source's
// repo sets: it applied only there. Patterns over names stay, and so do bindings without a name.
func (c *Config) SourceUses(name string) *SourceUses {
	u := &SourceUses{Source: name, Missing: c.Source(name) == nil}
	if u.Missing && CheckName(name) != nil {
		// No entry can name it, and "" would match the MCP servers that use
		// no source.
		return u
	}
	of := func(e Entry) bool { return e.InSource && e.Source == name }
	skills, servers, colls := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, s := range c.Skills {
		if of(s.Folder) {
			skills[s.Name] = true
			u.Parts = append(u.Parts, UsePart{Section: Skills, Name: s.Name, Gone: true, Why: "its folder is " + s.Folder.Text})
		}
	}
	for _, s := range c.MCPServers {
		if s.UseSource == name {
			servers[s.Name] = true
			u.Parts = append(u.Parts, UsePart{Section: MCPServers, Name: s.Name, Gone: true, Why: "it is " + s.Use()})
		}
	}
	drop := func(key string, e Entry) bool {
		if of(e) {
			return true
		}
		if e.InSource {
			return false
		}
		switch key {
		case "skills":
			return skills[e.Value]
		case "mcp-servers":
			return servers[e.Value]
		case "collections":
			return colls[e.Value]
		}
		return false
	}
	// A collection that goes takes the entries that name it with it, which
	// can leave another collection with nothing.
	collParts := map[string]UsePart{}
	for changed := true; changed; {
		changed = false
		for _, col := range c.Collections {
			if colls[col.Name] {
				continue
			}
			p := UsePart{Section: Collections, Name: col.Name}
			p.Entries, p.Gone = contentUses(col.Content, drop)
			if p.Gone {
				p.Why, colls[col.Name], changed = "nothing else is left in it", true, true
			}
			collParts[col.Name] = p
		}
	}
	// used are the collections of the config that name the source, also
	// through other collections.
	used := map[string]bool{}
	for changed := true; changed; {
		changed = false
		for _, col := range c.Collections {
			if !used[col.Name] && (len(collParts[col.Name].Entries) > 0 || colls[col.Name] ||
				slices.ContainsFunc(col.Collections, func(e Entry) bool { return !e.InSource && used[e.Value] })) {
				used[col.Name], changed = true, true
			}
		}
	}
	for _, col := range c.Collections {
		p := collParts[col.Name]
		if p.Gone {
			p.Entries = nil
		}
		if p.Gone || len(p.Entries) > 0 {
			u.Parts = append(u.Parts, p)
		}
	}
	for _, b := range c.Bindings {
		if b.Name == "" {
			continue
		}
		p := UsePart{Section: Bindings, Name: b.Name}
		p.Entries, p.Gone = contentUses(b.Content, drop)
		if p.Gone {
			p.Why = "nothing else is left in it"
		}
		if why, gone, entries := locationUses(b.Location, of); gone && !p.Gone {
			p.Gone, p.Why = true, why
		} else {
			p.Entries = append(p.Entries, entries...)
		}
		if p.Gone {
			p.Entries = nil
		}
		if p.Gone || len(p.Entries) > 0 {
			u.Parts = append(u.Parts, p)
			u.Bindings = append(u.Bindings, b.Name)
		} else if slices.ContainsFunc(b.Collections, func(e Entry) bool { return !e.InSource && used[e.Value] }) {
			u.Bindings = append(u.Bindings, b.Name)
		}
	}
	return u
}

// contentUses are the entries of c that go, and whether nothing is left.
func contentUses(c Content, drop func(key string, e Entry) bool) ([]UseEntry, bool) {
	lists := []struct {
		key  string
		list []Entry
	}{{"collections", c.Collections}, {"instructions", c.Instructions}, {"skills", c.Skills},
		{"skill-dirs", c.SkillDirs}, {"mcp-servers", c.MCPServers}}
	gone := make([][]bool, len(lists))
	some := false
	for i, l := range lists {
		gone[i] = make([]bool, len(l.list))
		for j, e := range l.list {
			gone[i][j] = drop(l.key, e)
			some = some || gone[i][j]
		}
	}
	if !some {
		return nil, false
	}
	// left reports whether list i keeps a positive entry; dropAll drops
	// what it keeps.
	left := func(i int) bool {
		for j, e := range lists[i].list {
			if !e.Not && !gone[i][j] {
				return true
			}
		}
		return false
	}
	dropAll := func(i int) {
		for j := range gone[i] {
			gone[i][j] = true
		}
	}
	// ! entries leave out what collections add: without collections, they
	// have nothing to leave out.
	if !left(0) {
		dropAll(0)
		for _, i := range []int{1, 4} {
			if !left(i) {
				dropAll(i)
			}
		}
		if !left(2) && !left(3) {
			dropAll(2)
			dropAll(3)
		}
	}
	var out []UseEntry
	empty := true
	for i, l := range lists {
		for j, e := range l.list {
			if gone[i][j] {
				out = append(out, UseEntry{Key: l.key, Text: e.Text})
			} else {
				empty = false
			}
		}
	}
	return out, empty
}

// locationUses are the entries of l that go: the source's repo sets, and
// when that leaves the repository check without a positive entry, its !
// entries, which have nothing left to leave out. The folder check stays:
// either check can make the location hold. gone is set when no check is
// left, so the binding would apply everywhere instead of in those sets.
func locationUses(l *Location, of func(Entry) bool) (why string, gone bool, out []UseEntry) {
	if l == nil {
		return "", false, nil
	}
	var sets []string
	positive := slices.ContainsFunc(l.Repos, func(r RepoEntry) bool { return !r.Not })
	for _, e := range l.RepoSets {
		switch {
		case !of(e):
			positive = positive || !e.Not
		case !e.Not:
			sets = append(sets, e.Text)
			fallthrough
		default:
			out = append(out, UseEntry{Key: "location.repo-sets", Text: e.Text})
		}
	}
	if len(sets) == 0 || positive {
		return "", false, out
	}
	if len(l.Dirs) == 0 {
		return "it applies only in " + strings.Join(sets, ", "), true, nil
	}
	for _, r := range l.Repos {
		out = append(out, UseEntry{Key: "location.repos", Text: r.Text})
	}
	for _, e := range l.RepoSets {
		if !of(e) {
			out = append(out, UseEntry{Key: "location.repo-sets", Text: e.Text})
		}
	}
	return "", false, out
}

// Remove takes the source, unless it is missing, and its uses out of the
// config that ed edits.
func (u *SourceUses) Remove(ed *Editor) error {
	for _, p := range u.Parts {
		if p.Gone {
			if err := ed.Remove(p.Section, p.Name); err != nil {
				return err
			}
			continue
		}
		var keys []string
		texts := map[string][]string{}
		for _, e := range p.Entries {
			if texts[e.Key] == nil {
				keys = append(keys, e.Key)
			}
			texts[e.Key] = append(texts[e.Key], e.Text)
		}
		for _, k := range keys {
			if err := ed.RemoveItems(p.Section, p.Name, strings.Split(k, "."), texts[k]); err != nil {
				return err
			}
		}
	}
	if u.Missing {
		return nil
	}
	return ed.Remove(Sources, u.Source)
}

// MissingSources are the valid source names, sorted, that SOURCE:VALUE
// entries and MCP servers of the config use but that no source of the
// config has.
func (c *Config) MissingSources() []string {
	var out []string
	add := func(name string) {
		if CheckName(name) == nil && c.Source(name) == nil && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	entries := func(list []Entry) {
		for _, e := range list {
			if e.InSource {
				add(e.Source)
			}
		}
	}
	content := func(ct Content) {
		for _, l := range [][]Entry{ct.Collections, ct.Instructions, ct.Skills, ct.SkillDirs, ct.MCPServers} {
			entries(l)
		}
	}
	for _, s := range c.Skills {
		entries([]Entry{s.Folder})
	}
	for _, s := range c.MCPServers {
		add(s.UseSource)
	}
	for _, col := range c.Collections {
		content(col.Content)
	}
	for _, b := range c.Bindings {
		content(b.Content)
		if b.Location != nil {
			entries(b.Location.RepoSets)
		}
	}
	slices.Sort(out)
	return out
}
