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
	"github.com/ctxtra/ctxtra/internal/fsutil"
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
	if isDownload(lower) {
		return "", nil, refuse("%s is a file to download: ctxtra reads only catalogs in a git repository", base)
	}
	if u, ok := webAddress(base); ok && (strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://")) &&
		u.host != "github.com" && u.host != "www.github.com" && u.host != "gitlab.com" {
		// Any other web address is a git server's, as for source add
		// --repo: git says when it isn't one.
		l := &Line{Installer: Plugin, Repo: base}
		if _, ref, ok := strings.Cut(addr, "#"); ok && ref != "" {
			l.Ref, l.RefFrom = ref, Fragment
		}
		return name, l, nil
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
	// Declares are the keys of other parts the entry declares, such as
	// mcpServers.
	Declares []string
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
	// The plugin's other parts, when the entry declares them.
	Commands   json.RawMessage `json:"commands"`
	Agents     json.RawMessage `json:"agents"`
	Hooks      json.RawMessage `json:"hooks"`
	MCPServers json.RawMessage `json:"mcpServers"`
	LSPServers json.RawMessage `json:"lspServers"`
}

// declared are the keys of the plugin's other parts that e declares.
func (e *catalogEntry) declared() []string {
	var out []string
	for k, v := range map[string]json.RawMessage{"commands": e.Commands, "agents": e.Agents, "hooks": e.Hooks,
		"mcpServers": e.MCPServers, "lspServers": e.LSPServers} {
		if declares(v) {
			out = append(out, k)
		}
	}
	return out
}

// declares reports whether a part's value declares something: not null,
// nor an empty string, list or object.
func declares(v json.RawMessage) bool {
	switch strings.TrimSpace(string(v)) {
	case "", "null", `""`, "[]", "{}":
		return false
	}
	return true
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
	p.Declares = e.declared()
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
			if c := path.Join(d, x.Name()); fsutil.IsDir(fsys, c, x) && isSkill(c) {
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

// pluginParts are the parts of a plugin other than skills: the files or
// folders that hold them, the key of plugin.json or the catalog's entry
// that declares them, and how a plan names them.
var pluginParts = []struct {
	files     []string
	key, name string
}{
	{[]string{"commands"}, "commands", "commands"},
	{[]string{"agents"}, "agents", "agents"},
	{[]string{"hooks"}, "hooks", "hooks"},
	{[]string{".mcp.json", "mcp.json"}, "mcpServers", "MCP servers"},
	{[]string{".lsp.json"}, "lspServers", "LSP servers"},
}

// pluginManifests are where a plugin's plugin.json can be: Claude Code's,
// Agent Plugins' at the plugin's top, Codex's and Copilot's.
var pluginManifests = []string{".claude-plugin/plugin.json", "plugin.json", ".codex-plugin/plugin.json", ".github/plugin/plugin.json"}

// PluginParts names the parts of the plugin of entry e that aren't skills,
// in its folder, its plugin.json or the entry: ctxtra doesn't add them.
func PluginParts(fsys fs.FS, e *PluginEntry) []string {
	declared := slices.Clone(e.Declares)
	for _, f := range pluginManifests {
		data, err := fs.ReadFile(fsys, path.Join(e.Folder, f))
		if err != nil {
			continue
		}
		var m map[string]json.RawMessage
		if json.Unmarshal(data, &m) == nil {
			for k, v := range m {
				if declares(v) {
					declared = append(declared, k)
				}
			}
		}
	}
	var out []string
	for _, p := range pluginParts {
		has := slices.Contains(declared, p.key)
		for _, f := range p.files {
			if _, err := fs.Stat(fsys, path.Join(e.Folder, f)); err == nil {
				has = true
			}
		}
		if has {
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

// MatchPlugin are the skills of a plugin that --skill sel selects: a
// folder of the repository, written with a /, selects that skill; else by
// their names, as the skills CLI matches names and patterns, else by their
// folders' names.
func MatchPlugin(skills []Skill, sel string) []Skill {
	if strings.Contains(sel, "/") {
		if i := slices.IndexFunc(skills, func(s Skill) bool { return s.Dir == path.Clean(sel) }); i >= 0 {
			return []Skill{skills[i]}
		}
	}
	if m := match(skills, sel); len(m) > 0 {
		return m
	}
	var out []Skill
	for _, s := range skills {
		if path.Base(s.Dir) == sel {
			out = append(out, s)
		}
	}
	return out
}

// PluginSelector is what --skill takes to select s alone out of a plugin's
// skills: its name, else its folder's name, else its folder, with a / so
// that it isn't read as a name.
func PluginSelector(skills []Skill, s Skill) string {
	for _, sel := range []string{s.Name, path.Base(s.Dir)} {
		if m := MatchPlugin(skills, sel); len(m) == 1 && m[0].Dir == s.Dir {
			return sel
		}
	}
	if !strings.Contains(s.Dir, "/") {
		return "./" + s.Dir
	}
	return s.Dir
}
