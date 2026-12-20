package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/ctxtra/ctxtra/internal/agent/registry"
	"github.com/ctxtra/ctxtra/internal/catalog"
	"github.com/ctxtra/ctxtra/internal/config"
	"github.com/ctxtra/ctxtra/internal/edit"
	"github.com/ctxtra/ctxtra/internal/manifest"
	"github.com/ctxtra/ctxtra/internal/mcp/creds"
	"github.com/ctxtra/ctxtra/internal/resolve"
	"github.com/ctxtra/ctxtra/internal/tui"
)

// browseFiles is how many .md files of each source Browse lists at most.
const browseFiles = 1000

// browseHead is how much of a file Browse reads for its first heading and
// its preview of browsePreview lines.
const (
	browseHead    = 4 << 10
	browsePreview = 3
)

// Browse lists what the sources that this machine can read offer, with the
// bindings that use each item. It reads local files only.
func (b tuiBackend) Browse(ctx context.Context) (*tui.BrowseData, error) {
	env := loadEnv()
	if err := env.Fatal(); err != nil {
		return nil, err
	}
	used := browseUses(env, b.dir)
	out := &tui.BrowseData{Limit: browseFiles}
	for _, cs := range env.Catalog.Sources() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if cs.State != catalog.Active {
			continue
		}
		out.Items = append(out.Items, sourceOffers(env, cs, used)...)
		files, more, err := env.Catalog.Markdown(cs.Name, browseFiles)
		if err != nil {
			continue
		}
		if more {
			out.Capped = append(out.Capped, tui.NewLine(cs.Name))
		}
		for _, f := range files {
			ref := cs.Name + ":" + f.Rel
			it := tui.BrowseItem{Kind: tui.Instruction, Source: tui.NewLine(cs.Name), Name: tui.NewLine(f.Rel), Ref: ref,
				Hidden: catalog.WellKnown(f.Rel), UsedBy: used.of(tui.Instruction, ref)}
			if data, _, err := env.Catalog.ReadStart(f, browseHead); err == nil {
				it.Title, it.Preview = tui.NewLine(firstHeading(data)), tui.NewText(firstLines(data, browsePreview))
			}
			out.Items = append(out.Items, it)
		}
	}
	return out, nil
}

// sourceOffers are the collections, skills, servers and repo sets of
// source cs.
func sourceOffers(env *resolve.Env, cs *catalog.Source, used browseUse) []tui.BrowseItem {
	var out []tui.BrowseItem
	src := tui.NewLine(cs.Name)
	m, _ := env.Catalog.Manifest(cs)
	if m != nil {
		data := manifestData(env, cs.Name)
		for _, c := range m.Collections {
			ref := cs.Name + ":" + c.Name
			it := tui.BrowseItem{Kind: tui.Collection, Source: src, Name: tui.NewLine(c.Name), Ref: ref, UsedBy: used.of(tui.Collection, ref)}
			if text, err := config.ManifestText(data, config.Collections, c.Name); err == nil {
				it.Preview = tui.NewText(text)
			}
			out = append(out, it)
		}
	}
	if sm, err := env.Catalog.SkillMap(cs); err == nil {
		for _, sk := range sm.Skills {
			out = append(out, tui.BrowseItem{Kind: tui.Skill, Source: src, Name: tui.NewLine(sk.Name), Path: tui.NewLine(sk.Dir),
				Title: tui.NewLine(sk.Description), Ref: cs.Name + ":" + sk.Name, UsedBy: used.of(tui.Skill, cs.Name+":"+sk.Dir)})
		}
	}
	servers, _ := env.Catalog.SourceServers(cs.Name)
	store := creds.Open()
	for _, s := range servers {
		name := strings.TrimPrefix(s.ID, cs.Name+":")
		it := tui.BrowseItem{Kind: tui.Server, Source: src, Name: tui.NewLine(name), Ref: s.ID, UsedBy: used.of(tui.Server, s.ID),
			Unapproved: s.Pinned && store.Unapproved(s.Server) != ""}
		if m != nil {
			for _, d := range m.MCPServers {
				if d.Name == name {
					it.Title = tui.NewLine(d.Notes)
				}
			}
		}
		if s.URL != "" {
			it.About = tui.NewLine("remote · " + s.URL)
		} else {
			it.About = tui.NewLine("local · " + strings.Join(s.Command, " "))
		}
		out = append(out, it)
	}
	if m != nil {
		for _, rs := range m.RepoSets {
			var texts []string
			for _, e := range rs.Entries {
				texts = append(texts, e.Text)
			}
			out = append(out, tui.BrowseItem{Kind: tui.RepoSet, Source: src, Name: tui.NewLine(rs.Name), Ref: cs.Name + ":" + rs.Name,
				About: tui.NewLine(strings.Join(texts, ", ")), UsedBy: used.repoSet(cs.Name, rs.Name)})
		}
	}
	return out
}

// manifestData is the text of source name's manifest, nil when it can't
// be read.
func manifestData(env *resolve.Env, name string) []byte {
	items, _ := env.Catalog.Paths(config.Entry{Text: name + ":" + manifest.FileName, InSource: true, Source: name, Value: manifest.FileName}, catalog.Files)
	if len(items) != 1 {
		return nil
	}
	data, _, err := env.Catalog.ReadStart(items[0], 1<<20)
	if err != nil {
		return nil
	}
	return data
}

// browseUse is which bindings use what: the files, skill folders, servers
// and collections each binding adds, as a session where its conditions hold
// gets them, and the repo-sets entries that bindings write.
type browseUse struct {
	by       map[string][]tui.Line
	repoSets []repoSetUse
}

type repoSetUse struct {
	binding string
	entry   config.Entry
}

func useKey(k tui.EntryKind, ref string) string { return fmt.Sprint(int(k), ":", ref) }

// of are the bindings that add the item of kind k: SOURCE:PATH for a file
// or a skill's folder, the ID of a server, SOURCE:NAME of a collection.
func (u browseUse) of(k tui.EntryKind, ref string) []tui.Line { return u.by[useKey(k, ref)] }

// repoSet are the bindings whose repo-sets entries name repo set name of
// source src.
func (u browseUse) repoSet(src, name string) []tui.Line {
	var out []tui.Line
	for _, r := range u.repoSets {
		if r.entry.InSource && r.entry.Source == src && catalog.NameMatch(r.entry.Value, name) {
			if l := tui.NewLine(r.binding); len(out) == 0 || out[len(out)-1] != l {
				out = append(out, l)
			}
		}
	}
	return out
}

func browseUses(env *resolve.Env, dir string) browseUse {
	u := browseUse{by: map[string][]tui.Line{}}
	for _, cb := range env.Config.Bindings {
		if cb.Name == "" || cb.Broken() {
			continue
		}
		if cb.Location != nil {
			for _, e := range cb.Location.RepoSets {
				if !e.Not {
					u.repoSets = append(u.repoSets, repoSetUse{cb.Name, e})
				}
			}
		}
		for key := range bindingAdds(env, cb, dir) {
			u.by[key] = append(u.by[key], tui.NewLine(cb.Name))
		}
	}
	return u
}

// bindingAdds are the use keys of what binding cb adds where its
// conditions hold, resolved alone from dir; none when it is left out.
func bindingAdds(env *resolve.Env, cb *config.Binding, dir string) map[string]bool {
	out := map[string]bool{}
	res := env.Alone(cb, resolve.Input{Dir: dir})
	if slices.ContainsFunc(res.Trace, func(t resolve.Trace) bool { return t.Reason != "" }) {
		return out
	}
	for _, h := range append(res.Files, res.Dropped...) {
		if h.Source != "" {
			out[useKey(tui.Instruction, h.Source+":"+h.SourcePath)] = true
		}
	}
	for _, h := range res.Skills {
		if h.Source != "" {
			out[useKey(tui.Skill, h.Source+":"+path.Dir(h.SourcePath))] = true
		}
	}
	for _, s := range res.MCPServers {
		out[useKey(tui.Server, s.ID)] = true
	}
	if x, _ := env.Catalog.Expand(cb.Collections); x != nil {
		for _, c := range x.Used {
			out[useKey(tui.Collection, c)] = true
		}
	}
	return out
}

// itemKey is the use key of it.
func itemKey(it tui.BrowseItem) string {
	if it.Kind == tui.Skill {
		src, _, _ := strings.Cut(it.Ref, ":")
		return useKey(tui.Skill, src+":"+it.Path.String())
	}
	return useKey(it.Kind, it.Ref)
}

// firstLines are the first n lines of data with text, after a front
// matter.
func firstLines(data []byte, n int) string {
	var out []string
	for _, l := range withoutFrontMatter(strings.Split(string(data), "\n")) {
		if l = strings.TrimRight(l, " \t\r"); strings.TrimSpace(l) != "" {
			if out = append(out, l); len(out) == n {
				break
			}
		}
	}
	return strings.Join(out, "\n")
}

// withoutFrontMatter are lines without a front matter at their start.
func withoutFrontMatter(lines []string) []string {
	if len(lines) > 0 && strings.TrimSpace(lines[0]) == "---" {
		for i := 1; i < len(lines); i++ {
			if strings.TrimSpace(lines[i]) == "---" {
				return lines[i+1:]
			}
		}
	}
	return lines
}

// firstHeading is the text of the first Markdown heading in data, after a
// front matter and outside code blocks; "" for none.
func firstHeading(data []byte) string {
	lines := withoutFrontMatter(strings.Split(string(data), "\n"))
	fence, prev := "", ""
	for _, l := range lines {
		t := strings.TrimSpace(l)
		// A line of = or - under a paragraph line underlines it as a
		// heading.
		if fence == "" && prev != "" && t != "" && (strings.Trim(t, "=") == "" || strings.Trim(t, "-") == "") {
			return prev
		}
		prev = ""
		switch {
		case fence != "":
			if strings.HasPrefix(t, fence) {
				fence = ""
			}
		case strings.HasPrefix(t, "```"), strings.HasPrefix(t, "~~~"):
			fence = t[:3]
		case strings.HasPrefix(t, "#"):
			text := strings.TrimLeft(t, "#")
			if n := len(t) - len(text); n <= 6 && (text == "" || text[0] == ' ' || text[0] == '\t') {
				if text = strings.TrimSpace(strings.TrimRight(strings.TrimSpace(text), "#")); text != "" {
					return text
				}
			}
		case t != "" && !strings.HasPrefix(t, "- ") && !strings.HasPrefix(t, "* ") && !strings.HasPrefix(t, ">"):
			prev = t
		}
	}
	return ""
}

// BrowseFile reads the start of it's file: a file, or a skill's SKILL.md.
func (b tuiBackend) BrowseFile(ctx context.Context, it tui.BrowseItem) (tui.FilePreview, error) {
	if err := ctx.Err(); err != nil {
		return tui.FilePreview{}, err
	}
	src, rel, _ := strings.Cut(it.Ref, ":")
	switch it.Kind {
	case tui.Instruction:
	case tui.Skill:
		rel = path.Join(it.Path.String(), "SKILL.md")
	default:
		return tui.FilePreview{}, errors.New("this item has no file")
	}
	env := loadEnv()
	if err := env.Fatal(); err != nil {
		return tui.FilePreview{}, err
	}
	items, errs := env.Catalog.Paths(config.Entry{Text: src + ":" + rel, InSource: true, Source: src, Value: catalog.EscapeMeta(rel)}, catalog.Files)
	if len(items) != 1 {
		if len(errs) > 0 {
			return tui.FilePreview{}, errs[0]
		}
		return tui.FilePreview{}, fmt.Errorf("%s:%s is not a file", src, rel)
	}
	data, size, err := env.Catalog.ReadStart(items[0], contextPreviewLimit+1)
	if err != nil {
		return tui.FilePreview{}, err
	}
	text := string(data)
	if len(data) > contextPreviewLimit {
		text = strings.ToValidUTF8(string(data[:contextPreviewLimit]), "") + "\n… cut"
	}
	return tui.FilePreview{Text: tui.NewText(text), Bytes: size}, nil
}

// AddToBinding adds it to binding name, at the end of the binding's list
// for its kind. A server must be approved first, as binding add asks.
func (b tuiBackend) AddToBinding(_ context.Context, name string, it tui.BrowseItem) error {
	src, rest, _ := strings.Cut(it.Ref, ":")
	key, value := "", it.Ref
	switch it.Kind {
	case tui.Instruction:
		key, value = "instructions", src+":"+catalog.EscapeMeta(rest)
	case tui.Skill:
		key = "skills"
	case tui.Collection:
		key = "collections"
	case tui.Server:
		key = "mcp-servers"
		if s, ok := loadEnv().Catalog.Server(it.Ref); ok && s.Pinned && creds.Open().Unapproved(s.Server) != "" {
			return fmt.Errorf("%s isn't approved on this machine: approve it on MCP servers first", it.Ref)
		}
	default:
		return errors.New("a binding can't add this item")
	}
	var out bytes.Buffer
	s := newSources(IO{In: strings.NewReader(""), Out: &out, Err: &out})
	added := false
	err := s.write(func(tx *edit.Tx) error {
		var err error
		if added, err = tx.Config.AppendTo(config.Bindings, name, key, value); err != nil || !added {
			return err
		}
		// A ! entry or an error of the binding can still leave the item out.
		env := resolve.LoadData(s.file, tx.Config.Bytes(), registry.Names())
		if cb := env.Config.Binding(name); cb == nil || !bindingAdds(env, cb, b.dir)[itemKey(it)] {
			return fmt.Errorf("the binding %s would still not add %s: a ! entry or an error of the binding leaves it out; nothing changed", name, it.Ref)
		}
		return nil
	})
	if err == nil && !added {
		err = fmt.Errorf("the binding %s already has %s in %s", name, value, key)
	}
	return err
}
