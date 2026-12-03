package importline

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

var own = []string{"dry-run", "bind", "name"}

// Lines from skill sites and the skills CLI's documentation, as a shell
// splits them.
func TestParseNpx(t *testing.T) {
	for _, c := range []struct {
		line string
		want Line
	}{
		{"skills add https://github.com/vercel-labs/skills --skill find-skills",
			Line{Repo: "https://github.com/vercel-labs/skills.git", GitHub: "vercel-labs/skills", Skills: []string{"find-skills"}}},
		{"skills@latest add emilkowalski/skills",
			Line{Repo: "https://github.com/emilkowalski/skills.git", GitHub: "emilkowalski/skills"}},
		{"-y skills add larksuite/cli -y -g",
			Line{Repo: "https://github.com/larksuite/cli.git", GitHub: "larksuite/cli", Dropped: []string{"-y", "-g"}}},
		{"skills add hashicorp/agent-skills/plugins/terraform/skills/terraform-style-guide",
			Line{Repo: "https://github.com/hashicorp/agent-skills.git", GitHub: "hashicorp/agent-skills", Path: "plugins/terraform/skills/terraform-style-guide"}},
		{"skills add https://github.com/microsoft/azure-skills/tree/main/.github/plugins/azure-skills/skills -a github-copilot -g -y",
			Line{Repo: "https://github.com/microsoft/azure-skills.git", GitHub: "microsoft/azure-skills",
				Tree: []string{"main", ".github", "plugins", "azure-skills", "skills"}, Dropped: []string{"-a", "-g", "-y"}}},
		{"skills add owner/repo@v1.2.3 --skill my-skill",
			Line{Repo: "https://github.com/owner/repo.git", GitHub: "owner/repo", Ref: "v1.2.3", RefFrom: At, Skills: []string{"my-skill"}}},
		{"skills add owner/repo@my-skill",
			Line{Repo: "https://github.com/owner/repo.git", GitHub: "owner/repo", Skills: []string{"my-skill"}}},
		{"skills add owner/repo@0123456789abcdef0123456789abcdef01234567",
			Line{Repo: "https://github.com/owner/repo.git", GitHub: "owner/repo", Ref: "0123456789abcdef0123456789abcdef01234567", RefFrom: At}},
		{"skills add owner/repo#release/2@my-skill",
			Line{Repo: "https://github.com/owner/repo.git", GitHub: "owner/repo", Ref: "release/2", RefFrom: Fragment, Skills: []string{"my-skill"}}},
		{"skills add github:owner/repo",
			Line{Repo: "https://github.com/owner/repo.git", GitHub: "owner/repo"}},
		{"skills add gitlab:group/sub/repo",
			Line{Repo: "https://gitlab.com/group/sub/repo.git"}},
		{"skills add https://gitlab.com/org/repo",
			Line{Repo: "https://gitlab.com/org/repo.git"}},
		{"skills add https://gitlab.com/org/repo/-/tree/v2/skills",
			Line{Repo: "https://gitlab.com/org/repo.git", Tree: []string{"v2", "skills"}}},
		{"skills add https://git.example.com/acme/private-skills/-/tree/main/skills",
			Line{Repo: "https://git.example.com/acme/private-skills.git", Tree: []string{"main", "skills"}}},
		{"skills add git@github.com:vercel-labs/agent-skills.git",
			Line{Repo: "git@github.com:vercel-labs/agent-skills.git", GitHub: "vercel-labs/agent-skills"}},
		{"skills add ssh://git@git.example.com/acme/private-skills.git",
			Line{Repo: "ssh://git@git.example.com/acme/private-skills.git"}},
		{"skills add https://git.example.com/acme/private-skills.git",
			Line{Repo: "https://git.example.com/acme/private-skills.git"}},
		{"skills add vercel-labs/agent-skills --skill frontend-design --skill skill-creator",
			Line{Repo: "https://github.com/vercel-labs/agent-skills.git", GitHub: "vercel-labs/agent-skills", Skills: []string{"frontend-design", "skill-creator"}}},
		{"skills add vercel-labs/agent-skills --skill frontend-design skill-creator -g",
			Line{Repo: "https://github.com/vercel-labs/agent-skills.git", GitHub: "vercel-labs/agent-skills", Skills: []string{"frontend-design", "skill-creator"}, Dropped: []string{"-g"}}},
		{"skills add owner/repo --skill core-*",
			Line{Repo: "https://github.com/owner/repo.git", GitHub: "owner/repo", Skills: []string{"core-*"}}},
		{"skills add vercel-labs/agent-skills --all",
			Line{Repo: "https://github.com/vercel-labs/agent-skills.git", GitHub: "vercel-labs/agent-skills", All: true}},
		{"skills add vercel-labs/agent-skills --skill * -a claude-code",
			Line{Repo: "https://github.com/vercel-labs/agent-skills.git", GitHub: "vercel-labs/agent-skills", All: true, Dropped: []string{"-a"}}},
		{"skills add vercel-labs/agent-skills --agent * --skill=frontend-design",
			Line{Repo: "https://github.com/vercel-labs/agent-skills.git", GitHub: "vercel-labs/agent-skills", Skills: []string{"frontend-design"}, Dropped: []string{"--agent"}}},
	} {
		got, err := ParseNpx(strings.Fields(c.line), own)
		if err != nil {
			t.Errorf("%s: %v", c.line, err)
			continue
		}
		c.want.Installer = Npx
		if !reflect.DeepEqual(*got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.line, *got, c.want)
		}
	}
}

func TestParseNpxRefused(t *testing.T) {
	for line, msg := range map[string]string{
		"create-skill":                                    "only `npx skills add` lines, not `npx create-skill`",
		"skills":                                          "only `npx skills add` lines",
		"skills remove x":                                 "use ctxtra binding remove",
		"skills update":                                   "use ctxtra source update",
		"skills find react":                               "not `skills find`",
		"skills add":                                      "names no repository",
		"skills add a/b c/d":                              `unexpected word "c/d"`,
		"skills add prisma/skills --list":                 "doesn't read --list",
		"skills add o/r --skill s --rename t":             "doesn't read --rename",
		"skills add o/r --full-depth":                     "doesn't read --full-depth",
		"skills add o/r --json":                           "doesn't read --json",
		"skills add o/r -gl":                              "doesn't read -l in",
		"skills add o/r --skill":                          "--skill needs a value",
		"skills add o/r --all=yes":                        "--all takes no value",
		"skills add o/r --dry-run":                        "put it before npx: ctxtra import --dry-run npx",
		"skills add ./my-local-skills":                    "ctxtra source add --dir ./my-local-skills",
		"skills add ~/skills":                             "is a folder on this machine",
		"skills add https://uizze.sh/":                    "is a website, not a git repository",
		"skills add https://docs.stripe.com":              "is a website",
		"skills add https://dev.azure.com/o/p/_git/repo":  "Azure Repos",
		"skills add https://github.com/o/r/archive/x.zip": "a file to download",
		"skills add https://raw.githubusercontent.com/o/r/main/SKILL.md":  "a file to download",
		"skills add https://gitmirror.example/https://github.com/o/r.git": "a mirror or proxy",
		"skills add https://github.com/o":                                 "names no repository",
	} {
		_, err := ParseNpx(strings.Fields(line), own)
		var r *Refusal
		if !errors.As(err, &r) || !strings.Contains(r.Msg, msg) {
			t.Errorf("%s: %v, want %q", line, err, msg)
		}
	}
}

func TestGitHubSSH(t *testing.T) {
	l, _ := ParseNpx(strings.Fields("skills add acme/private-skills"), own)
	if got := l.GitHubSSH(); got != "git@github.com:acme/private-skills.git" {
		t.Errorf("GitHubSSH: %q", got)
	}
	l, _ = ParseNpx(strings.Fields("skills add https://gitlab.com/acme/skills"), own)
	if got := l.GitHubSSH(); got != "" {
		t.Errorf("GitHubSSH of gitlab: %q", got)
	}
}
