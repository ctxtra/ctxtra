package resolve

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ctxtra/ctxtra/internal/chunk"
	"github.com/ctxtra/ctxtra/internal/paths"
)

// Render is the text given to the agent: each file with a short header, then
// the list of skills. A nil Result renders as "".
func (r *Result) Render() string { return chunk.Join(r.Blocks()) }

// RenderFiles is Render without the list of skills, for agents that get the
// skills as native skills.
func (r *Result) RenderFiles() string {
	if r == nil {
		return ""
	}
	return chunk.Join(r.fileBlocks())
}

// Namer is how messages name r's files, kept or dropped: by base name, or by
// the full path, as the user knows it, of files that share their base name.
func (r *Result) Namer() func(Hit) string {
	count := map[string]int{}
	for _, h := range slices.Concat(r.Files, r.Dropped) {
		count[filepath.Base(h.Path)]++
	}
	return func(h Hit) string {
		switch name := filepath.Base(h.Path); {
		case count[name] < 2:
			return name
		case h.Ref != "":
			return h.Ref
		}
		return paths.TildeReal(h.Path)
	}
}

// Blocks are the parts of Render: a block per file, then one for the list
// of skills.
func (r *Result) Blocks() []chunk.Block {
	if r == nil {
		return nil
	}
	blocks := r.fileBlocks()
	if len(r.Skills) > 0 {
		blocks = append(blocks, chunk.Block{Title: "Skills added by ctxtra", Text: r.skillBlock()})
	}
	return blocks
}

func (r *Result) fileBlocks() []chunk.Block {
	blocks := make([]chunk.Block, 0, len(r.Files)+2)
	for _, h := range r.Files {
		blocks = append(blocks, chunk.Block{Title: "Contents of " + h.Path, Text: r.block(h)})
	}
	if len(r.Known) > 0 {
		var b strings.Builder
		repo := !slices.ContainsFunc(r.Known, func(h Hit) bool { return !h.Conds.Repo })
		fmt.Fprintf(&b, "Files that ctxtra also adds for %s, which this session already has:", r.place(repo))
		for _, h := range r.Known {
			fmt.Fprintf(&b, "\n- %s (binding: %s)", h.Path, h.Origin)
		}
		blocks = append(blocks, chunk.Block{Title: "Files that ctxtra also adds", Text: b.String()})
	}
	if slices.ContainsFunc(r.Skills, func(h Hit) bool { return h.Name == "ctxtra-follow" }) {
		blocks = append(blocks, chunk.Block{Title: "Following work into another folder", Text: r.followBlock()})
	}
	return blocks
}

func (r *Result) followBlock() string {
	cmd := "ctxtra context show FOLDER"
	if r.Agent != "" {
		cmd += " --agent " + r.Agent
	}
	for _, name := range r.Profiles.Names {
		cmd += " --profile " + name
	}
	if len(r.Profiles.Names) == 0 {
		cmd = "CTXTRA_PROFILES= " + cmd
	}
	cmd += " --exclude-session '" + strings.ReplaceAll(r.Dir, "'", "'\"'\"'") + "' --part 1"
	return "When using ctxtra-follow for work in another folder, run this command. Replace FOLDER with that folder's absolute path; keep the agent and profiles as given for this session:\n\n```bash\n" + cmd + "\n```"
}

func (r *Result) block(h Hit) string {
	return fmt.Sprintf("Contents of %s (instructions added by ctxtra %s; binding: %s):\n\n%s",
		h.Path, r.scope(h), h.Origin, strings.TrimRight(h.Content, " \t\r\n"))
}

// scope says which sessions get h: all, or those of the agent, location and
// profiles of this session that its binding's conditions name.
func (r *Result) scope(h Hit) string {
	c := h.Conds
	switch {
	case h.Global:
		return "for every session"
	case !c.Agents && len(c.Profiles) == 0 && len(c.NotProfiles) == 0:
		return "for " + r.place(c.Repo)
	}
	s := "for sessions"
	if c.Agents && r.Agent != "" {
		s = "for " + r.Agent + " sessions"
	}
	if c.Location {
		s += " in " + strings.TrimPrefix(r.place(c.Repo), "sessions in ")
		if c.Repo && r.Repo != nil {
			s += ","
		}
	}
	if len(c.Profiles) > 0 {
		s += " with the profile " + strings.Join(c.Profiles, " or ")
	}
	if len(c.NotProfiles) > 0 {
		s += " without the profile " + strings.Join(c.NotProfiles, " or ")
	}
	return strings.TrimSuffix(s, ",")
}

// place is where a session gets a file of a binding with a location: the
// repository when the location holds in all of it, else the session folder.
func (r *Result) place(repo bool) string {
	if repo && r.Repo != nil {
		return fmt.Sprintf("this repository, %s, and all its worktrees", paths.Tilde(r.Repo.Root))
	}
	return "sessions in " + paths.Tilde(r.Dir)
}

// skillBlock lists the skills in the format Pi uses for its own skills, which
// agents already follow: name, description, and where to read the rest.
func (r *Result) skillBlock() string {
	var b strings.Builder
	b.WriteString("Skills added by ctxtra for this session. Each skill is a folder with a SKILL.md file of instructions for one kind of task. " +
		"These skills are not installed in your agent: your skill tool and slash commands can't load them. " +
		"To use one, read its SKILL.md at the location below with your file-reading tool. " +
		"When a task matches a skill's description, or an instruction names one of these skills, read its SKILL.md before you start and follow it. " +
		"When a SKILL.md references a relative path, resolve it against the skill's folder (the folder of SKILL.md).\n\n<available_skills>\n")
	for _, h := range r.Skills {
		b.WriteString(skillEntry(h))
	}
	b.WriteString("</available_skills>")
	return b.String()
}

// skillEntry is skill h in the list of skills.
func skillEntry(h Hit) string {
	return fmt.Sprintf("  <skill>\n    <name>%s</name>\n    <description>%s</description>\n    <location>%s</location>\n  </skill>\n",
		xmlEscape(h.Name), xmlEscape(h.Description), xmlEscape(h.Path))
}

// SkillChars is the length of skill h's entry in the list of skills, in
// characters: what the skill adds to the text.
func SkillChars(h Hit) int { return Chars(skillEntry(h)) }

var xmlEscape = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;").Replace
