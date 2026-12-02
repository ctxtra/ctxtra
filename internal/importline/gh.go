package importline

import (
	"fmt"
	"io/fs"
	"net/url"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// ghFlags are the options of `gh skill install`, as gh 2.101.0 reads them.
// Any other option is refused.
var ghFlags = []flagDef{
	{long: "all", kind: boolFlag, use: used},
	{long: "pin", kind: stringFlag, use: used},
	{long: "agent", kind: stringFlag, use: dropped},
	{long: "scope", kind: stringFlag, use: dropped},
	{long: "dir", kind: stringFlag, use: dropped},
	{long: "force", short: "f", kind: boolFlag, use: dropped},
	{long: "allow-hidden-dirs", kind: boolFlag, use: refused},
	{long: "upstream", kind: boolFlag, use: refused},
	{long: "from-local", kind: boolFlag, use: refused, why: "add a folder on this machine with `ctxtra source add --dir`"},
}

// ghOther are gh's skill commands that aren't installs, and the ctxtra
// command that does the same.
var ghOther = map[string]string{
	"update": "ctxtra source update",
	"list":   "ctxtra binding list", "ls": "ctxtra binding list",
	"preview": "ctxtra source skills", "show": "ctxtra source skills",
}

// reGhRepo is a repository's owner and name on github.com.
var reGhRepo = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`)

// ParseGh reads the words of a line after gh. own are ctxtra's options of
// import: one of them in the line was meant for ctxtra, before gh.
func ParseGh(words, own []string) (*Line, error) {
	if len(words) == 0 || words[0] != "skill" && words[0] != "skills" {
		if len(words) > 0 {
			return nil, refuse("ctxtra reads only `gh skill install` lines, not `gh %s`", words[0])
		}
		return nil, refuse("ctxtra reads only `gh skill install` lines")
	}
	if len(words) < 2 {
		return nil, refuse("ctxtra reads only `gh skill install` lines")
	}
	if sub := words[1]; sub != "install" && sub != "add" {
		if c, ok := ghOther[sub]; ok {
			return nil, refuse("ctxtra reads only skill install lines; for `gh skill %s`, use %s", sub, c)
		}
		return nil, refuse("ctxtra reads only `gh skill install` lines, not `gh skill %s`", sub)
	}
	vals, args, err := scanFlags(words[2:], ghFlags, own, Gh)
	if err != nil {
		return nil, err
	}
	switch {
	case len(args) == 0:
		return nil, refuse("the line names no repository")
	case len(args) > 2:
		return nil, refuse("unexpected word %q after the skill", args[2])
	}
	repo, err := ghRepo(args[0])
	if err != nil {
		return nil, err
	}
	l := &Line{Installer: Gh}
	owner, name, _ := strings.Cut(repo, "/")
	l.setGitHub(owner, name)
	pin := vals.values["pin"]
	if len(args) == 2 {
		skill := args[1]
		// gh splits at the last @, and only when a name comes before it.
		if i := strings.LastIndex(skill, "@"); i > 0 {
			if len(pin) > 0 {
				return nil, refuse("--pin and a version after the skill's name can't go together; gh refuses them too")
			}
			skill, l.Ref = skill[:i], skill[i+1:]
		}
		l.Skills = []string{skill}
	}
	if len(pin) > 0 {
		l.Ref = pin[len(pin)-1]
	}
	if l.Ref != "" {
		l.RefFrom = Pin
	}
	for _, f := range vals.order {
		switch f {
		case "all":
			if len(l.Skills) > 0 {
				return nil, refuse("--all and a skill can't go together; gh refuses them too")
			}
			l.All = true
		case "pin":
		default:
			l.Dropped = append(l.Dropped, vals.spelled[f])
		}
	}
	return l, nil
}

// ghRepo reads gh's repository argument, as gh does: OWNER/REPO,
// HOST/OWNER/REPO or the repository's address, on github.com only. It is
// OWNER/REPO.
func ghRepo(s string) (string, error) {
	var host, repo string
	if strings.HasPrefix(s, "git@") || slices.ContainsFunc([]string{"ssh:", "git+ssh:", "git:", "http:", "git+https:", "https:"},
		func(p string) bool { return strings.HasPrefix(s, p) }) {
		raw := s
		if !strings.Contains(raw, "://") {
			// The scp-like form, git@host:owner/repo.
			raw = "ssh://" + strings.Replace(raw, ":", "/", 1)
		}
		u, err := url.Parse(raw)
		if err != nil || u.Hostname() == "" {
			return "", refuse("%s isn't a repository address gh reads", s)
		}
		parts := strings.SplitN(strings.Trim(u.Path, "/"), "/", 3)
		if len(parts) != 2 {
			return "", refuse("%s names no repository: gh takes OWNER/REPO or the repository's address", s)
		}
		host, repo = u.Hostname(), parts[0]+"/"+strings.TrimSuffix(parts[1], ".git")
	} else {
		parts := strings.SplitN(s, "/", 4)
		if slices.Contains(parts, "") || len(parts) < 2 || len(parts) > 3 {
			return "", refuse("%s isn't OWNER/REPO", s)
		}
		host = "github.com"
		if len(parts) == 3 {
			host, parts = parts[0], parts[1:]
		}
		repo = parts[0] + "/" + strings.TrimSuffix(parts[1], ".git")
	}
	if h := strings.TrimPrefix(strings.ToLower(host), "www."); h != "github.com" {
		return "", refuse("ctxtra reads gh lines for github.com only, not %s: add the repository with `ctxtra source add --repo`", host)
	}
	if !reGhRepo.MatchString(repo) {
		return "", refuse("%s isn't OWNER/REPO", s)
	}
	return repo, nil
}

// IsGhPath reports whether gh reads a skill argument as a path in the
// repository rather than a name.
func IsGhPath(name string) bool {
	name = strings.TrimSuffix(name, "/")
	switch {
	case name == "":
		return false
	case strings.HasSuffix(name, "/SKILL.md"),
		strings.HasPrefix(name, "skills/"), strings.HasPrefix(name, "plugins/"),
		strings.Contains(name, "/skills/"), strings.Contains(name, "/plugins/"),
		strings.Count(name, "/") >= 2:
		return true
	}
	return false
}

// reGhName is a name gh accepts for a skill's folder and a namespace.
var reGhName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._\- ]*$`)

func ghValidName(name string) bool {
	return len(name) > 0 && len(name) <= 64 && !strings.Contains(name, "/") && !strings.Contains(name, "..") && reGhName.MatchString(name)
}

// ghMatch is the skill whose SKILL.md is at file, by gh's path rules: nil
// when none of them fits.
func ghMatch(file string) *Skill {
	if path.Base(file) != "SKILL.md" {
		return nil
	}
	dir := path.Dir(file)
	parent := path.Dir(dir)
	grand := path.Dir(parent)
	name := path.Base(dir)
	if !ghValidName(name) {
		return nil
	}
	s := &Skill{Name: name, Dir: dir}
	namespaced := func(ns, conv string) *Skill {
		if !ghValidName(ns) {
			return nil
		}
		s.Namespace, s.Convention = ns, conv
		return s
	}
	hidden, plugins := hasHiddenSegment(file), slices.Contains(strings.Split(file, "/"), "plugins")
	switch {
	case parent == "skills":
		s.Convention = "skills"
		return s
	case grand == "skills":
		return namespaced(path.Base(parent), "skills-namespaced")
	case path.Base(parent) == "skills" && path.Dir(grand) == "plugins":
		return namespaced(path.Base(grand), "plugins")
	case path.Base(parent) == "skills" && !hidden && !plugins:
		s.Convention = "skills"
		return s
	case path.Base(grand) == "skills" && !hidden && !plugins:
		return namespaced(path.Base(parent), "skills-namespaced")
	case parent == "." && name != "skills" && name != "plugins" && !strings.HasPrefix(name, "."):
		s.Convention = "root"
		return s
	}
	// Hidden folders: gh finds them, and installs them only with
	// --allow-hidden-dirs.
	switch {
	case !hidden:
		return nil
	case path.Base(parent) == "skills":
		s.Convention = "hidden-dir"
		return s
	case path.Base(grand) == "skills":
		return namespaced(path.Base(parent), "hidden-dir-namespaced")
	}
	return nil
}

func hasHiddenSegment(p string) bool {
	return slices.ContainsFunc(strings.Split(p, "/"), func(s string) bool { return strings.HasPrefix(s, ".") })
}

func (s Skill) hidden() bool { return strings.HasPrefix(s.Convention, "hidden-dir") }

// findGh lists the skills gh finds in fsys, a commit's tree, in gh's order:
// by the name it lists. Skills in hidden folders are left out.
func findGh(fsys fs.FS) (found []Skill, hidden int) {
	seen := map[string]bool{}
	_ = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		s := ghMatch(p)
		if s == nil || seen[s.Dir] {
			return nil
		}
		seen[s.Dir] = true
		if s.hidden() {
			hidden++
		} else {
			found = append(found, *s)
		}
		return nil
	})
	sort.SliceStable(found, func(i, j int) bool { return found[i].DisplayName() < found[j].DisplayName() })
	return found, hidden
}

// SelectGh finds the skills gh finds for l in fsys, a commit of l's
// repository, and the ones it selects: all of them for --all or a lone
// skill, the one l names by name or path, or none when l names none and
// there are several, for the user to pick from. A skill it doesn't find is
// a *NotFoundError.
func SelectGh(fsys fs.FS, l *Line) (found, selected []Skill, err error) {
	found, hidden := findGh(fsys)
	if len(l.Skills) == 1 && IsGhPath(l.Skills[0]) {
		// gh looks a path up without searching, hidden folders too.
		s, err := ghAtPath(fsys, l.Skills[0])
		if err != nil {
			return found, nil, err
		}
		return found, []Skill{*s}, nil
	}
	if len(found) == 0 && hidden > 0 {
		return nil, nil, fmt.Errorf("gh finds %d skills only in hidden folders, such as .claude/skills, and installs them only with --allow-hidden-dirs, which ctxtra doesn't read", hidden)
	}
	switch {
	case l.All:
		if err := GhCollisions(found); err != nil {
			return found, nil, err
		}
		return found, found, nil
	case len(l.Skills) == 0 && len(found) == 1:
		return found, found, nil
	case len(l.Skills) == 0:
		return found, nil, nil
	}
	m, err := MatchGh(found, l.Skills[0])
	if err != nil {
		return found, nil, err
	}
	return found, []Skill{m}, nil
}

// MatchGh is the skill that gh selects by name: the one that it lists by
// that name, else the only one whose folder has the name.
func MatchGh(found []Skill, name string) (Skill, error) {
	for _, s := range found {
		if s.DisplayName() == name {
			return s, nil
		}
	}
	var m []Skill
	for _, s := range found {
		if s.Name == name {
			m = append(m, s)
		}
	}
	switch len(m) {
	case 0:
		return Skill{}, &NotFoundError{Name: name, Found: found}
	case 1:
		return m[0], nil
	}
	var names []string
	for _, s := range m {
		names = append(names, s.DisplayName())
	}
	return Skill{}, fmt.Errorf("gh finds several skills named %s: %s; name one as gh lists it, or by its folder", name, strings.Join(names, ", "))
}

// GhCollisions is gh's refusal of skills that would install into one
// folder: gh installs them by the folder's name.
func GhCollisions(skills []Skill) error {
	by := map[string][]string{}
	var names []string
	for _, s := range skills {
		if by[s.Name] == nil {
			names = append(names, s.Name)
		}
		by[s.Name] = append(by[s.Name], s.DisplayName())
	}
	var clash []string
	for _, n := range names {
		if len(by[n]) > 1 {
			clash = append(clash, n+" ("+strings.Join(by[n], ", ")+")")
		}
	}
	if len(clash) == 0 {
		return nil
	}
	sort.Strings(clash)
	return fmt.Errorf("gh refuses to install these together, since they share a name: %s; import them one by one", strings.Join(clash, "; "))
}

// ghAtPath is the skill at the path p, as gh looks it up: the folder,
// without a trailing SKILL.md, must hold a SKILL.md.
func ghAtPath(fsys fs.FS, p string) (*Skill, error) {
	dir := strings.TrimSuffix(strings.TrimSuffix(p, "/SKILL.md"), "/")
	name := path.Base(dir)
	if !ghValidName(name) || !fs.ValidPath(dir) {
		return nil, &NotFoundError{Name: p}
	}
	fi, err := fs.Stat(fsys, dir)
	if err != nil || !fi.IsDir() {
		return nil, &NotFoundError{Name: p}
	}
	if md, err := fs.Stat(fsys, path.Join(dir, "SKILL.md")); err != nil || !md.Mode().IsRegular() {
		return nil, &NotFoundError{Name: p}
	}
	s := &Skill{Name: name, Dir: dir}
	parts := strings.Split(dir, "/")
	if i := slices.Index(parts, "skills"); i >= 0 {
		switch {
		case i >= 2 && parts[i-2] == "plugins":
			s.Namespace, s.Convention = parts[i-1], "plugins"
		case len(parts[i+1:]) >= 2:
			s.Namespace = parts[i+1]
		}
	}
	return s, nil
}

// GhSelector is what to put after the repository in a gh line to select s
// out of found: its name when that selects it, else the name gh lists it
// by, else its path.
func GhSelector(found []Skill, s Skill) string {
	for _, sel := range []string{s.Name, s.DisplayName()} {
		if IsGhPath(sel) {
			continue
		}
		if m, err := MatchGh(found, sel); err == nil && m.Dir == s.Dir {
			return sel
		}
	}
	if IsGhPath(s.Dir) {
		return s.Dir
	}
	return s.Dir + "/SKILL.md"
}
