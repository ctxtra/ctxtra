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

	"github.com/ctxtra/ctxtra/internal/config"
	"github.com/ctxtra/ctxtra/internal/skillmap"
)

// Plugin is the form of a plugin import: ctxtra import plugin NAME@CATALOG.
const Plugin Installer = "plugin"

// CatalogFiles are the plugin catalogs a repository can hold, in the order
// ctxtra reads them: Claude Code's, Codex's, Copilot's. The first that
// lists the plugin wins.
var CatalogFiles = []string{
	".claude-plugin/marketplace.json",
	".agents/plugins/marketplace.json",
	".github/plugin/marketplace.json",
}

// ParsePlugin reads NAME@CATALOG[#REF]: the plugin's name, and the catalog's
// repository with its ref. It splits at the first @: a plugin's name has
// none, and git@ addresses keep theirs.
func ParsePlugin(spec string) (name string, catalog *Line, err error) {
	name, addr, ok := strings.Cut(spec, "@")
	if !ok || name == "" || addr == "" {
		return "", nil, refuse("write the plugin as NAME@CATALOG, where CATALOG is the git repository with the catalog, such as acme/agent-plugins")
	}
	if strings.ContainsFunc(name, func(r rune) bool { return r == '/' || r == ':' || r < ' ' }) {
		return "", nil, refuse("%q is not a plugin's name; write the plugin as NAME@CATALOG", name)
	}
	base, _, _ := strings.Cut(addr, "#")
	lower := strings.ToLower(base)
	if p, _, _ := strings.Cut(lower, "?"); strings.HasSuffix(p, ".json") {
		return "", nil, refuse("%s is a catalog file's address: ctxtra reads only catalogs in a git repository; give the repository, such as OWNER/REPO", base)
	}
	if strings.HasPrefix(base, "/") || strings.HasPrefix(base, ".") || strings.HasPrefix(base, "~") || reDrive.MatchString(base) {
		return "", nil, refuse("%s is a folder on this machine: ctxtra reads only catalogs in a git repository it fetches", base)
	}
	if u, ok := webAddress(base); ok && strings.Contains(lower, "://") && u.host != "github.com" && u.host != "www.github.com" &&
		u.host != "gitlab.com" && !reGitSuffix.MatchString(base) {
		return "", nil, refuse("%s is not a git repository's address: ctxtra reads only catalogs in a git repository", base)
	}
	l, err := npxSource(addr)
	if err != nil {
		return "", nil, err
	}
	switch {
	case l.Path != "" || l.Tree != nil:
		return "", nil, refuse("%s names a folder: a catalog is the repository, such as %s; a ref goes after #", addr, catalogShort(l))
	case len(l.Skills) > 0 || l.RefFrom == At:
		return "", nil, refuse("write the catalog's ref after #, not @: %s@%s#REF", name, catalogShort(l))
	}
	l.Installer = Plugin
	return name, l, nil
}

// catalogShort is the catalog's repository as a line writes it.
func catalogShort(l *Line) string {
	if l.GitHub != "" {
		return l.GitHub
	}
	return l.Repo
}

// PluginEntry is the catalog's entry for a plugin: where its files are.
type PluginEntry struct {
	// Name is the plugin's name in the catalog; Asked the name the line
	// gave, when the catalog renamed it to Name.
	Name, Asked string
	// File is the catalog file with the entry.
	File string
	// Kind is the entry's source: path, local, github, url or git-subdir.
	Kind string
	// Repo is the plugin's repository, "" for the catalog's own. GitHub is
	// its OWNER/REPO when it is on github.com.
	Repo, GitHub string
	// Folder is the plugin's folder in its repository, "." for the top.
	Folder string
	// Ref and Sha are the entry's branch or tag, and its commit.
	Ref, Sha string
	// Skills are the folders the entry lists in skills.
	Skills []string
}

// CatalogRoot reports whether the entry's source is the top of the
// catalog's own repository.
func (e *PluginEntry) CatalogRoot() bool { return e.Repo == "" && e.Folder == "." }

type catalogFile struct {
	Metadata struct {
		PluginRoot string `json:"pluginRoot"`
	} `json:"metadata"`
	Plugins []catalogEntry `json:"plugins"`
	// Renames maps an old name to the new one, or to null for a plugin
	// removed from the catalog.
	Renames map[string]*string `json:"renames"`
}

type catalogEntry struct {
	Name   string          `json:"name"`
	Source json.RawMessage `json:"source"`
	Skills json.RawMessage `json:"skills"`
}

type entrySource struct {
	Source, Repo, URL, Path, Ref, Sha string
}

// maxRenames bounds a chain of renames.
const maxRenames = 8

// FindPlugin reads the catalogs of a repository's tree and returns the
// entry for the plugin name, following the catalogs' renames. A catalog
// that isn't valid JSON is skipped; ctxtra reads the next.
func FindPlugin(fsys fs.FS, name string) (*PluginEntry, error) {
	var files []string
	cats := map[string]*catalogFile{}
	var bad []string
	for _, f := range CatalogFiles {
		data, err := fs.ReadFile(fsys, f)
		if err != nil {
			continue
		}
		var c catalogFile
		if err := json.Unmarshal(data, &c); err != nil {
			bad = append(bad, f)
			continue
		}
		files = append(files, f)
		cats[f] = &c
	}
	if len(files) == 0 {
		if len(bad) > 0 {
			return nil, fmt.Errorf("the catalog %s isn't valid JSON", strings.Join(bad, ", "))
		}
		return nil, fmt.Errorf("the repository has no plugin catalog: ctxtra reads %s", strings.Join(CatalogFiles, ", "))
	}
	for _, f := range files {
		if e := cats[f].entry(name); e != nil {
			return entryOf(f, cats[f], e)
		}
	}
	for _, f := range files {
		c := cats[f]
		to, ok := c.Renames[name]
		if !ok {
			continue
		}
		for range maxRenames {
			if to == nil {
				return nil, fmt.Errorf("%s says the plugin %s was removed from the catalog", f, name)
			}
			if e := c.entry(*to); e != nil {
				p, err := entryOf(f, c, e)
				if p != nil {
					p.Asked = name
				}
				return p, err
			}
			if to, ok = c.Renames[*to]; !ok {
				break
			}
		}
		return nil, fmt.Errorf("%s renames the plugin %s, but lists no plugin of the new name", f, name)
	}
	var names []string
	for _, f := range files {
		for _, e := range cats[f].Plugins {
			names = append(names, e.Name)
		}
	}
	slices.Sort(names)
	return nil, &NotFoundError{Name: name, Found: plain(slices.Compact(names))}
}

// plain are names as skills, for NotFoundError's list.
func plain(names []string) []Skill {
	out := make([]Skill, len(names))
	for i, n := range names {
		out[i] = Skill{Name: n}
	}
	return out
}

func (c *catalogFile) entry(name string) *catalogEntry {
	i := slices.IndexFunc(c.Plugins, func(e catalogEntry) bool { return e.Name == name })
	if i < 0 {
		return nil
	}
	return &c.Plugins[i]
}

// reGitHubURL is a github.com repository's https address.
var reGitHubURL = regexp.MustCompile(`(?i)^https://(?:www\.)?github\.com/([^/]+)/([^/]+?)(?:\.git)?/?$`)

// ErrNotGit is an entry whose plugin isn't in a git repository, such as an
// npm package: ctxtra can't import it, and other entries still work.
var ErrNotGit = errors.New("not in a git repository")

// entryOf reads entry e of catalog file f.
func entryOf(f string, c *catalogFile, e *catalogEntry) (*PluginEntry, error) {
	p := &PluginEntry{Name: e.Name, File: f}
	var s entrySource
	var bare string
	if json.Unmarshal(e.Source, &bare) == nil {
		s = entrySource{Source: "path", Path: bare}
		// A bare name is a folder under the catalog's plugin root.
		if root := c.Metadata.PluginRoot; root != "" && !strings.ContainsAny(bare, "/") && bare != "." {
			s.Path = path.Join(root, bare)
		}
	} else if err := json.Unmarshal(e.Source, &s); err != nil || s.Source == "" {
		return nil, fmt.Errorf("%s: the entry %s has a source ctxtra can't read", f, e.Name)
	}
	p.Kind, p.Ref, p.Sha = s.Source, s.Ref, s.Sha
	switch s.Source {
	case "path", "local":
		p.Ref, p.Sha = "", ""
	case "github":
		if !reGhRepo.MatchString(s.Repo) {
			return nil, fmt.Errorf("%s: the entry %s names no OWNER/REPO in repo", f, e.Name)
		}
		p.GitHub = s.Repo
		p.Repo = "https://github.com/" + s.Repo + ".git"
	case "url", "git-subdir":
		if s.URL == "" {
			return nil, fmt.Errorf("%s: the entry %s has no url", f, e.Name)
		}
		p.Repo = s.URL
		if m := reGitHubURL.FindStringSubmatch(s.URL); m != nil {
			p.GitHub = m[1] + "/" + m[2]
		}
	default:
		return nil, fmt.Errorf("the plugin %s comes as %s, %w: ctxtra imports only plugins from git repositories", e.Name, s.Source, ErrNotGit)
	}
	if p.Sha != "" && !FullCommit.MatchString(p.Sha) {
		return nil, fmt.Errorf("%s: the entry %s has a sha that isn't a full commit ID", f, e.Name)
	}
	folder, ok := cleanFolder(s.Path)
	if !ok {
		return nil, fmt.Errorf("%s: the entry %s points outside its repository", f, e.Name)
	}
	p.Folder = folder
	p.Skills = strList(e.Skills)
	return p, nil
}

// SelfReference makes an entry that names the catalog's own repository,
// without a ref or sha, an entry of the catalog's repository.
func (e *PluginEntry) SelfReference(catalogRepo string) {
	if e.Repo != "" && e.Ref == "" && e.Sha == "" && config.RepoID(e.Repo) == config.RepoID(catalogRepo) {
		e.Repo, e.GitHub = "", ""
	}
}

// cleanFolder is p as a folder of the repository, "." for its top; false
// when p leaves the repository.
func cleanFolder(p string) (string, bool) {
	c := path.Clean(strings.TrimSpace(p))
	if c == ".." || strings.HasPrefix(c, "../") || strings.HasPrefix(c, "/") {
		return "", false
	}
	return c, true
}

// strList reads a string or a list of strings.
func strList(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var one string
	if json.Unmarshal(raw, &one) == nil {
		return []string{one}
	}
	var many []string
	_ = json.Unmarshal(raw, &many)
	return many
}

// PluginSkills are the folders of the plugin in folder of fsys that are its
// skills, by Claude Code's rule: its skills/*, plus the folders that its
// plugin.json and the catalog's entry list, each a skill's folder or a
// folder of skills' folders. An entry at the catalog's top that lists
// skills has only those. A plugin with a SKILL.md at its top and no other
// skills is one skill. onlyDefault reports whether the skills are exactly
// its skills/*.
func PluginSkills(fsys fs.FS, e *PluginEntry) (dirs []string, onlyDefault bool) {
	isSkill := func(d string) bool {
		fi, err := fs.Stat(fsys, path.Join(d, "SKILL.md"))
		return err == nil && fi.Mode().IsRegular()
	}
	children := func(d string) []string {
		var out []string
		ents, _ := fs.ReadDir(fsys, d)
		for _, x := range ents {
			if c := path.Join(d, x.Name()); x.IsDir() && isSkill(c) {
				out = append(out, c)
			}
		}
		return out
	}
	expand := func(p string) []string {
		d, ok := cleanFolder(path.Join(e.Folder, p))
		switch {
		case !ok:
			return nil
		case isSkill(d):
			return []string{d}
		}
		return children(d)
	}
	var listed []string
	if data, err := fs.ReadFile(fsys, path.Join(e.Folder, ".claude-plugin/plugin.json")); err == nil {
		var m struct {
			Skills json.RawMessage `json:"skills"`
		}
		if json.Unmarshal(data, &m) == nil {
			listed = strList(m.Skills)
		}
	}
	listed = append(listed, e.Skills...)
	set := map[string]bool{}
	def := children(path.Join(e.Folder, "skills"))
	onlyListed := e.CatalogRoot() && len(e.Skills) > 0
	if onlyListed {
		for _, p := range e.Skills {
			for _, d := range expand(p) {
				set[d] = true
			}
		}
	} else {
		for _, d := range def {
			set[d] = true
		}
		for _, p := range listed {
			for _, d := range expand(p) {
				set[d] = true
			}
		}
		if len(set) == 0 && len(listed) == 0 && isSkill(e.Folder) {
			set[e.Folder] = true
		}
	}
	for d := range set {
		dirs = append(dirs, d)
	}
	slices.Sort(dirs)
	onlyDefault = !onlyListed && len(def) > 0 && len(dirs) == len(def)
	return dirs, onlyDefault
}

// pluginParts are the parts of a plugin other than skills, by the file or
// folder that holds them, and how a plan names them.
var pluginParts = []struct{ file, name string }{
	{"commands", "commands"},
	{"agents", "agents"},
	{"hooks", "hooks"},
	{".mcp.json", "MCP servers"},
	{"mcp.json", "MCP servers"},
	{".lsp.json", "LSP servers"},
}

// PluginParts names the parts of the plugin in folder that aren't skills:
// ctxtra doesn't add them.
func PluginParts(fsys fs.FS, folder string) []string {
	var out []string
	for _, p := range pluginParts {
		if _, err := fs.Stat(fsys, path.Join(folder, p.file)); err == nil && !slices.Contains(out, p.name) {
			out = append(out, p.name)
		}
	}
	return out
}

// PluginSkill is a skill folder of a plugin, with the name in its SKILL.md,
// or the folder's name when it has none.
func PluginSkill(fsys fs.FS, dir string) Skill {
	name := path.Base(dir)
	if data, err := fs.ReadFile(fsys, path.Join(dir, "SKILL.md")); err == nil {
		if md, err := skillmap.ParseSkillMD(string(data)); err == nil && md.Name != "" {
			name = md.Name
		}
	}
	return Skill{Name: name, Dir: dir}
}

// MatchPlugin is the skill of a plugin that --skill sel names: by its name,
// as the skills CLI matches names, or by its folder's name.
func MatchPlugin(skills []Skill, sel string) (Skill, bool) {
	if m := match(skills, sel); len(m) > 0 {
		return m[0], true
	}
	i := slices.IndexFunc(skills, func(s Skill) bool { return path.Base(s.Dir) == sel })
	if i < 0 {
		return Skill{}, false
	}
	return skills[i], true
}
