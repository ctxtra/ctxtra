// Package importline reads an install line copied from a skill site, such as
// `npx skills add OWNER/REPO --skill NAME` or `gh skill install OWNER/REPO
// NAME`, as data: the repository, the version and the skills it selects. It
// finds those skills in a repository by the installer's own rules. It runs
// nothing in the line.
package importline

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// Line is a pasted install line, read.
type Line struct {
	Installer Installer
	// Repo is the address git fetches.
	Repo string
	// GitHub is OWNER/REPO when ctxtra wrote Repo from a github.com
	// shorthand or web address: Repo is then its https address, and
	// GitHubSSH the one to try when that fails for credentials.
	GitHub string
	// Ref is the version the line names, "" for the default branch; RefFrom
	// says where it comes from.
	Ref     string
	RefFrom RefFrom
	// Tree are the parts of a web address after /tree/ (GitLab's
	// /-/tree/): a branch or tag, which can have / in it, then a path.
	// Ref and Path are empty then: the remote's branches and tags tell them
	// apart.
	Tree []string
	// Path is the folder after the repository that the line searches from.
	Path string
	// Skills are the names and patterns the line selects; All is --all or
	// '*', which selects every skill the installer finds. A gh line names
	// at most one skill: a name, NAMESPACE/NAME or a path.
	Skills []string
	All    bool
	// Dropped are the flags the line has that say where or how the
	// installer would install. ctxtra asks where instead.
	Dropped []string
}

// Installer is the program a line runs: its word after import.
type Installer string

const (
	Npx Installer = "npx"
	Gh  Installer = "gh"
)

// Tool is the installer as the plan names it.
func (i Installer) Tool() string {
	switch i {
	case Gh:
		return "gh"
	case Plugin:
		return "the plugin"
	}
	return "the skills CLI"
}

// RefFrom is the part of a line that names its version.
type RefFrom string

const (
	// Fragment: #REF after the address.
	Fragment RefFrom = "#"
	// At: OWNER/REPO@X, where X looks like a version or is a full commit ID.
	At RefFrom = "@"
	// Pin: gh's --pin X or SKILL@X, which gh resolves as a branch, a tag,
	// then a commit.
	Pin RefFrom = "pin"
)

// GitHubSSH is the ssh address of l's github.com repository, "" when the
// line doesn't name one by its shorthand or web address.
func (l *Line) GitHubSSH() string {
	if l.GitHub == "" {
		return ""
	}
	return "git@github.com:" + l.GitHub + ".git"
}

// Refusal is a line, or a part of one, that ctxtra doesn't read. It changes
// nothing; the command exits 2.
type Refusal struct{ Msg string }

func (r *Refusal) Error() string { return r.Msg }

func refuse(format string, a ...any) *Refusal { return &Refusal{fmt.Sprintf(format, a...)} }

// Runners are the package runners other than npx that skill sites could
// show: ctxtra reads none of their lines.
var Runners = []string{"bunx", "pnpx", "pnpm", "yarn", "bun"}

// otherCommands are the skills CLI's commands that aren't installs, and the
// ctxtra command that does the same.
var otherCommands = map[string]string{
	"remove": "ctxtra binding remove", "rm": "ctxtra binding remove", "r": "ctxtra binding remove",
	"update": "ctxtra source update", "upgrade": "ctxtra source update",
	"check": "ctxtra source update --dry-run",
	"list":  "ctxtra binding list", "ls": "ctxtra binding list",
}

// ParseNpx reads the words of a line after npx. own are ctxtra's options of
// import: one of them in the line was meant for ctxtra, before npx.
func ParseNpx(words, own []string) (*Line, error) {
	for len(words) > 0 && (words[0] == "-y" || words[0] == "--yes") {
		words = words[1:]
	}
	if len(words) == 0 {
		return nil, refuse("ctxtra reads only `npx skills add` lines")
	}
	// skills@VERSION runs another version of the skills CLI: the line means
	// the same.
	if pkg, _, _ := strings.Cut(words[0], "@"); pkg != "skills" {
		return nil, refuse("ctxtra reads only `npx skills add` lines, not `npx %s`", words[0])
	}
	if len(words) < 2 {
		return nil, refuse("ctxtra reads only `npx skills add` lines")
	}
	if sub := words[1]; sub != "add" {
		if c, ok := otherCommands[sub]; ok {
			return nil, refuse("ctxtra reads only skill install lines; for `skills %s`, use %s", sub, c)
		}
		return nil, refuse("ctxtra reads only `npx skills add` lines, not `skills %s`", sub)
	}
	vals, args, err := scanFlags(words[2:], npxFlags, own, Npx)
	if err != nil {
		return nil, err
	}
	switch {
	case len(args) == 0:
		return nil, refuse("the line names no repository")
	case len(args) > 1:
		return nil, refuse("unexpected word %q after the repository", args[1])
	}
	l, err := npxSource(args[0])
	if err != nil {
		return nil, err
	}
	l.Installer = Npx
	for _, f := range vals.order {
		switch f {
		case "skill":
			for _, s := range vals.values[f] {
				if s == "*" {
					l.All = true
				} else {
					l.Skills = append(l.Skills, s)
				}
			}
		case "all":
			l.All = true
		default:
			l.Dropped = append(l.Dropped, vals.spelled[f])
		}
	}
	if l.All {
		// The skills CLI selects every skill then, whatever names follow.
		l.Skills = nil
	}
	return l, nil
}

// flagKind is how an option of the line takes values.
type flagKind int

const (
	boolFlag flagKind = iota
	// listFlag takes the words that follow it up to the next option, as the
	// skills CLI reads them.
	listFlag
	stringFlag
)

// use is what ctxtra does with an option of the line.
type use int

const (
	// used: it selects skills.
	used use = iota
	// dropped: it says where or how the installer would install.
	dropped
	// refused: skill sites don't show it, or it changes what the installer
	// finds.
	refused
)

type flagDef struct {
	long, short string
	kind        flagKind
	use         use
	// why is a refusal's message, when it has more to say than the flag.
	why string
}

// npxFlags are the options of `skills add`, as the skills CLI 1.9.1 reads
// them. Any other option is refused.
var npxFlags = []flagDef{
	{"skill", "s", listFlag, used, ""},
	{"all", "", boolFlag, used, ""},
	{"global", "g", boolFlag, dropped, ""},
	{"agent", "a", listFlag, dropped, ""},
	{"yes", "y", boolFlag, dropped, ""},
	{"copy", "", boolFlag, dropped, ""},
	{"quiet", "q", boolFlag, dropped, ""},
	{"list", "l", boolFlag, refused, ""},
	{"rename", "", stringFlag, refused, ""},
	{"full-depth", "", boolFlag, refused, ""},
}

// flagValues are the options a line gives, by their long names.
type flagValues struct {
	// order is the options in the order the line first gives them.
	order []string
	// spelled is each option as the line writes it, without its value.
	spelled map[string]string
	values  map[string][]string
}

// scanFlags splits words into options and arguments. Options of own are
// ctxtra's, typed after the line that inst runs.
func scanFlags(words []string, defs []flagDef, own []string, inst Installer) (flagValues, []string, error) {
	v := flagValues{spelled: map[string]string{}, values: map[string][]string{}}
	var args []string
	find := func(name string, short bool) *flagDef {
		i := slices.IndexFunc(defs, func(d flagDef) bool { return !short && d.long == name || short && d.short == name })
		if i < 0 {
			return nil
		}
		return &defs[i]
	}
	set := func(d *flagDef, spelled string) error {
		if d.use == refused && d.why != "" {
			return refuse("ctxtra doesn't read %s in a pasted line: %s", spelled, d.why)
		}
		if d.use == refused {
			return refuse("ctxtra doesn't read %s in a pasted line", spelled)
		}
		if _, ok := v.spelled[d.long]; !ok {
			v.order = append(v.order, d.long)
		}
		v.spelled[d.long] = spelled
		return nil
	}
	for i := 0; i < len(words); i++ {
		w := words[i]
		if w == "--" {
			args = append(args, words[i+1:]...)
			break
		}
		if !strings.HasPrefix(w, "-") || w == "-" {
			args = append(args, w)
			continue
		}
		var d *flagDef
		var spelled, val string
		hasVal := false
		if long, ok := strings.CutPrefix(w, "--"); ok {
			var name string
			name, val, hasVal = strings.Cut(long, "=")
			spelled = "--" + name
			if d = find(name, false); d == nil && slices.Contains(own, name) {
				return v, nil, refuse("%s is ctxtra's option: put it before %s: ctxtra import %s %s …", spelled, inst, spelled, inst)
			}
		} else {
			spelled = w[:2]
			d = find(w[1:2], true)
			if d != nil && d.kind == boolFlag && len(w) > 2 {
				// -gy: several options without values in one word.
				for _, c := range w[1:] {
					g := find(string(c), true)
					if g == nil || g.kind != boolFlag {
						return v, nil, refuse("ctxtra doesn't read %s in a pasted line", w)
					}
					if err := set(g, "-"+string(c)); err != nil {
						return v, nil, err
					}
				}
				continue
			}
			if len(w) > 2 {
				val, hasVal = strings.TrimPrefix(w[2:], "="), true
			}
		}
		if d == nil {
			return v, nil, refuse("ctxtra doesn't read %s in a pasted line", spelled)
		}
		if err := set(d, spelled); err != nil {
			return v, nil, err
		}
		if d.kind == boolFlag {
			if hasVal {
				return v, nil, refuse("%s takes no value", spelled)
			}
			continue
		}
		if !hasVal {
			if i+1 >= len(words) || strings.HasPrefix(words[i+1], "-") {
				return v, nil, refuse("%s needs a value", spelled)
			}
			i++
			val = words[i]
		}
		v.values[d.long] = append(v.values[d.long], val)
		if d.kind == listFlag && !hasVal {
			for i+1 < len(words) && !strings.HasPrefix(words[i+1], "-") {
				i++
				v.values[d.long] = append(v.values[d.long], words[i])
			}
		}
	}
	return v, args, nil
}

var (
	// reVersion is what the skills CLI reads as a version after @.
	reVersion = regexp.MustCompile(`^v?\d+(?:\.\d+)+(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$`)
	// FullCommit is a full commit ID, as a line names one.
	FullCommit  = regexp.MustCompile(`^[0-9a-f]{40}$`)
	reDrive     = regexp.MustCompile(`^[a-zA-Z]:[/\\]`)
	reMirror    = regexp.MustCompile(`(?i)^https?://[^/]+/(?:.*?/)?(?:https?:/?/?)?(?:www\.)?(github|gitlab)\.com/`)
	reGitSuffix = regexp.MustCompile(`(?i)\.git(?:$|[/?])`)
	reSSHTree   = regexp.MustCompile(`^git@github\.com:([^/]+)/([^/]+?)(?:\.git)?/tree/(.+)$`)
	reSSHGitHub = regexp.MustCompile(`^git@github\.com:([^/]+/[^/]+?)(?:\.git)?$`)
	reAtSkill   = regexp.MustCompile(`^([^/]+)/([^/@]+)@(.+)$`)
	reShorthand = regexp.MustCompile(`^([^/]+)/([^/]+)(?:/(.+?))?/?$`)
)

// npxSource reads the skills CLI's SOURCE argument, limited to git
// repositories.
func npxSource(s string) (*Line, error) {
	if strings.HasPrefix(s, "/") || strings.HasPrefix(s, "./") || strings.HasPrefix(s, "../") || s == "." || s == ".." ||
		strings.HasPrefix(s, "~") || reDrive.MatchString(s) {
		return nil, refuse("%s is a folder on this machine: add it with `ctxtra source add --dir %s`", s, s)
	}
	l := &Line{}
	var fragSkill string
	if base, frag, ok := strings.Cut(s, "#"); ok && frag != "" {
		ref, skill, _ := strings.Cut(frag, "@")
		l.Ref, _ = url.PathUnescape(ref)
		fragSkill, _ = url.PathUnescape(skill)
		if l.Ref != "" {
			l.RefFrom = Fragment
		}
		s = base
	}
	withFragment := func() {
		if fragSkill != "" {
			l.Skills = append(l.Skills, fragSkill)
		}
	}
	if r, ok := strings.CutPrefix(s, "github:"); ok {
		s = r
	} else if r, ok := strings.CutPrefix(s, "gitlab:"); ok {
		s = "https://gitlab.com/" + r
	}
	lower := strings.ToLower(s)
	if isDownload(lower) {
		return nil, refuse("%s is a file to download, not a git repository: ctxtra adds only git repositories", s)
	}
	if u, ok := webAddress(s); ok && (u.host == "github.com" || u.host == "www.github.com") {
		if len(u.parts) < 2 {
			return nil, refuse("%s names no repository", s)
		}
		l.setGitHub(u.parts[0], u.parts[1])
		if len(u.parts) > 3 && u.parts[2] == "tree" {
			l.Ref, l.RefFrom, l.Tree = "", "", u.parts[3:]
		} else {
			withFragment()
		}
		return l, nil
	}
	if u, ok := webAddress(s); ok && (u.host == "gitlab.com" || slices.Contains(u.parts, "-") && u.after("-") == "tree") {
		repo := u.parts
		if i := slices.Index(u.parts, "-"); i >= 0 {
			repo = u.parts[:i]
		}
		if len(repo) < 2 {
			return nil, refuse("%s names no repository", s)
		}
		l.Repo = u.origin + "/" + strings.TrimSuffix(strings.Join(repo, "/"), ".git") + ".git"
		if i := slices.Index(u.parts, "-"); i >= 0 && len(u.parts) > i+2 && u.parts[i+1] == "tree" {
			l.Ref, l.RefFrom, l.Tree = "", "", u.parts[i+2:]
		} else {
			withFragment()
		}
		return l, nil
	}
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		switch {
		case reMirror.MatchString(s):
			return nil, refuse("%s is a mirror or proxy address: use the repository's own address", s)
		case strings.Contains(s, "/_git/"):
			return nil, refuse("ctxtra doesn't read Azure Repos web addresses: add the repository with `ctxtra source add --repo`")
		case !reGitSuffix.MatchString(s):
			return nil, refuse("%s is a website, not a git repository: ctxtra adds only git repositories", s)
		}
	}
	if m := reSSHTree.FindStringSubmatch(s); m != nil {
		l.GitHub = m[1] + "/" + m[2]
		l.Repo = "git@github.com:" + l.GitHub + ".git"
		l.Ref, l.RefFrom, l.Tree = "", "", strings.Split(m[3], "/")
		return l, nil
	}
	if !strings.Contains(s, ":") {
		if m := reAtSkill.FindStringSubmatch(s); m != nil {
			l.setGitHub(m[1], m[2])
			if l.Ref == "" && fragSkill == "" && (reVersion.MatchString(m[3]) || FullCommit.MatchString(m[3])) {
				l.Ref, l.RefFrom = m[3], At
				return l, nil
			}
			withFragment()
			if fragSkill == "" {
				l.Skills = append(l.Skills, m[3])
			}
			return l, nil
		}
		if m := reShorthand.FindStringSubmatch(s); m != nil {
			l.setGitHub(m[1], m[2])
			l.Path = m[3]
			withFragment()
			return l, nil
		}
	}
	if strings.HasPrefix(s, "git@") || strings.HasPrefix(lower, "ssh://") || strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") {
		l.Repo = s
		if m := reSSHGitHub.FindStringSubmatch(s); m != nil {
			l.GitHub = m[1]
		}
		withFragment()
		return l, nil
	}
	return nil, refuse("%s isn't a repository address ctxtra reads", s)
}

// setGitHub sets l's repository to github.com's owner/repo, by its https
// address.
func (l *Line) setGitHub(owner, repo string) {
	l.GitHub = owner + "/" + strings.TrimSuffix(repo, ".git")
	l.Repo = "https://github.com/" + l.GitHub + ".git"
}

// web is an http(s) address split into parts.
type web struct {
	origin, host string
	// parts are the path's parts, unescaped.
	parts []string
}

// after is the part that follows the first part p, "" when none does.
func (w web) after(p string) string {
	if i := slices.Index(w.parts, p); i >= 0 && i+1 < len(w.parts) {
		return w.parts[i+1]
	}
	return ""
}

var (
	reWeb     = regexp.MustCompile(`^(?i:(https?)://)?([^/?#]*)([^?#]*)`)
	reWebUser = regexp.MustCompile(`^[^@]*@`)
)

// webAddress splits an http(s) address. The scheme is optional, as for the
// skills CLI's github.com and gitlab.com checks; the host needs a dot.
func webAddress(s string) (web, bool) {
	m := reWeb.FindStringSubmatch(s)
	if m == nil || m[2] == "" || !strings.Contains(m[2], ".") {
		return web{}, false
	}
	scheme := strings.ToLower(m[1])
	if scheme == "" {
		scheme = "https"
	}
	host := strings.TrimSuffix(strings.ToLower(reWebUser.ReplaceAllString(m[2], "")), ":")
	var parts []string
	for p := range strings.SplitSeq(m[3], "/") {
		if p != "" {
			p, _ = url.PathUnescape(p)
			parts = append(parts, p)
		}
	}
	return web{scheme + "://" + m[2], host, parts}, true
}

var (
	reGitHubDownload = regexp.MustCompile(`^/[^/]+/[^/]+/(?:archive/|raw/|releases/(?:download/|latest/download/))`)
	reGitLabDownload = regexp.MustCompile(`/-/(?:archive|raw)/`)
)

// isDownload reports whether lower is the address of a file to download,
// such as an archive or one raw file.
func isDownload(lower string) bool {
	u, err := url.Parse(lower)
	if err != nil || u.Host == "" {
		return false
	}
	switch u.Hostname() {
	case "raw.githubusercontent.com", "codeload.github.com", "objects.githubusercontent.com":
		return true
	case "github.com":
		return reGitHubDownload.MatchString(u.Path)
	case "gitlab.com":
		return reGitLabDownload.MatchString(u.Path)
	}
	return false
}
