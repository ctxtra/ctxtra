package cli

import (
	"context"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/ctxtra/ctxtra/internal/agent/registry"
	"github.com/ctxtra/ctxtra/internal/config"
	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/profile"
	"github.com/ctxtra/ctxtra/internal/resolve"
	"github.com/ctxtra/ctxtra/internal/tui"
)

// contextData is the app's Context part of the snapshot: a session of
// agent with the active profiles, and what the pickers offer.
func (b tuiBackend) contextData(env *resolve.Env, agent string, active profile.Active) tui.ContextData {
	var d tui.ContextData
	for _, n := range registry.Names() {
		d.Agents = append(d.Agents, tui.NewLine(n))
	}
	names := slices.Sorted(maps.Keys(profile.Used(env.Config)))
	for _, n := range active.Names {
		if !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	for _, n := range names {
		d.Profiles = append(d.Profiles, tui.NewLine(n))
	}
	d.View = contextView(env, b.dir, agent, active)
	return d
}

// Context is what a session in the folder gets as agentName with exactly
// names active, as context explain --agent --profile shows it.
func (b tuiBackend) Context(_ context.Context, agentName string, names []string) (*tui.ContextView, error) {
	if agentName != "" {
		if _, ok := registry.Get(agentName); !ok {
			return nil, fmt.Errorf("unknown agent %q", agentName)
		}
	}
	active, err := profile.Given(names)
	if err != nil {
		return nil, err
	}
	v := contextView(loadEnv(), b.dir, agentName, active)
	return &v, nil
}

// contextView resolves dir once without max-ctx-chars, for everything the
// bindings add and its size, then fits a copy to max-ctx-chars and to the
// agent's capacity, as a session's text is fit, for what they leave out.
func contextView(env *resolve.Env, dir, agentName string, active profile.Active) tui.ContextView {
	all := env.Resolve(resolve.Input{Dir: dir, Agent: agentName, Profiles: active, NoLimit: true})
	v := tui.ContextView{Agent: tui.NewLine(agentName), Total: resolve.Chars(all.Render())}
	for _, n := range active.Names {
		v.Profiles = append(v.Profiles, tui.NewLine(n))
	}

	got := *all
	got.Errors, got.Dropped = slices.Clip(all.Errors), slices.Clip(all.Dropped)
	got.FitMaxChars(env.Config.MaxCtxChars)
	v.Limit = got.MaxChars
	name := got.Namer()
	for _, h := range got.Dropped {
		v.LimitDrops = append(v.LimitDrops, tui.NewLine(name(h)))
	}
	if v.Limit > 0 && len(got.Files) == 0 && resolve.Chars(got.Render()) > v.Limit {
		v.LimitStill = tui.NewLine(resolve.SkillOriginsLabel(got.SkillOrigins()))
	}
	if a, ok := registry.Get(agentName); ok {
		d := a.Delivery()
		size := d.Unit.Len(got.Render())
		before := len(got.Dropped)
		d.Fit(&got)
		if dropped := got.Dropped[:len(got.Dropped)-before]; len(dropped) > 0 || !d.Fits(&got) {
			c := &tui.Capacity{Limit: tui.NewLine(d.Over()), Agent: tui.NewLine(d.Title), Size: size, Unit: tui.NewLine(d.Unit.String())}
			name := got.Namer()
			for _, h := range dropped {
				c.Dropped = append(c.Dropped, tui.NewLine(name(h)))
			}
			if !d.Fits(&got) {
				c.Still = tui.NewLine(resolve.SkillOriginsLabel(got.SkillOrigins()))
			}
			v.Capacity = c
		}
	}

	left := map[string]string{}
	for _, h := range got.Dropped {
		left[h.Path] = h.Over
	}
	for _, h := range all.Files {
		name := paths.Tilde(h.Path)
		if h.Source != "" {
			name = h.SourcePath
		}
		v.Entries = append(v.Entries, tui.ContextEntry{Kind: tui.Instruction, Name: tui.NewLine(name), Source: hitSource(h),
			File: h.Path, Binding: tui.NewLine(h.Origin), Chars: resolve.Chars(h.Content), Left: tui.NewLine(left[h.Path])})
	}
	for _, h := range all.Skills {
		e := tui.ContextEntry{Kind: tui.Skill, File: h.Path, Name: tui.NewLine(h.Name), Source: hitSource(h), Binding: tui.NewLine(h.Origin), Chars: resolve.SkillChars(h)}
		if h.Origin == "" {
			e.Source, e.Binding = tui.NewLine("ctxtra"), tui.NewLine("system-skills")
		}
		v.Entries = append(v.Entries, e)
	}
	for _, s := range all.MCPServers {
		e := tui.ContextEntry{Kind: tui.Server, Name: tui.NewLine(s.ID), Source: tui.NewLine(s.Source), Binding: tui.NewLine(s.Origin)}
		if s.Source == "" {
			e.Source = tui.NewLine("config")
		}
		if s.Unapproved != "" {
			e.Note = tui.NewLine("not approved")
		}
		v.Entries = append(v.Entries, e)
	}

	for _, e := range errorTexts(all.Errors) {
		v.Problems = append(v.Problems, tui.NewLine(contextProblem(e)))
	}
	for _, c := range all.MCPConflicts {
		v.Problems = append(v.Problems, tui.NewLine(c.Notice()))
	}
	for _, t := range all.Trace {
		for _, u := range t.Unavailable {
			v.Problems = append(v.Problems, tui.NewLine(contextProblem(fmt.Sprintf("binding %s: source %s can't be used here: %s", t.Origin, u, env.Catalog.Source(u).Why))))
		}
	}

	// Trace has a binding's entry at its index in the config.
	for i, t := range all.Trace {
		if t.Matched || i >= len(env.Config.Bindings) {
			continue
		}
		nh := tui.NotHere{Binding: tui.NewLine(t.Origin)}
		for _, c := range t.Conditions {
			if c.Held {
				continue
			}
			why := c.Key + ": " + c.Why
			if loc := env.Config.Bindings[i].Location; c.Key == "location" && loc != nil {
				why += "; it needs " + locationAsWritten(loc)
			}
			if c.Not != "" {
				why += " (left out by " + c.Not + ")"
			}
			nh.Why = append(nh.Why, tui.NewLine(why))
		}
		if len(nh.Why) == 0 {
			nh.Why = []tui.Line{tui.NewLine(t.Reason)}
		}
		for _, e := range entriesAsWritten(env.Config.Bindings[i].Content) {
			nh.Entries = append(nh.Entries, tui.NewLine(e))
		}
		v.NotHere = append(v.NotHere, nh)
	}
	return v
}

const contextPreviewLimit = 256 << 10

func (b tuiBackend) ContextFile(ctx context.Context, entry tui.ContextEntry) (tui.FilePreview, error) {
	if err := ctx.Err(); err != nil {
		return tui.FilePreview{}, err
	}
	if entry.Kind == tui.Server || entry.File == "" {
		return tui.FilePreview{}, fmt.Errorf("this entry has no file")
	}
	f, err := os.Open(entry.File)
	if err != nil {
		return tui.FilePreview{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return tui.FilePreview{}, err
	}
	data, err := io.ReadAll(io.LimitReader(f, contextPreviewLimit+1))
	if err != nil {
		return tui.FilePreview{}, err
	}
	text := string(data)
	if len(data) > contextPreviewLimit {
		text = strings.ToValidUTF8(string(data[:contextPreviewLimit]), "") + "\n… cut"
	}
	return tui.FilePreview{Text: tui.NewText(text), Bytes: info.Size()}, nil
}

// contextProblem leaves out CLI advice from diagnostics shown in the app.
func contextProblem(s string) string {
	for _, marker := range []string{"; run `ctxtra ", "; run ctxtra ", " and run ctxtra ", "; to read it live, run `ctxtra ", "; it is not read until you run `ctxtra ", ". To read it live,"} {
		if before, _, ok := strings.Cut(s, marker); ok {
			s = before
		}
	}
	return s
}

// hitSource is where h comes from: its source, or local for a file on
// disk.
func hitSource(h resolve.Hit) tui.Line {
	if h.Source != "" {
		return tui.NewLine(h.Source)
	}
	return tui.NewLine("local")
}

// entriesAsWritten are c's content entries as the config writes them, one
// per key that has any: "instructions: ~/a.md, team:b.md".
func entriesAsWritten(c config.Content) []string {
	var out []string
	for _, k := range []struct {
		key     string
		entries []config.Entry
	}{
		{"collections", c.Collections}, {"instructions", c.Instructions}, {"skills", c.Skills},
		{"skill-dirs", c.SkillDirs}, {"mcp-servers", c.MCPServers},
	} {
		if len(k.entries) == 0 {
			continue
		}
		texts := make([]string, len(k.entries))
		for i, e := range k.entries {
			texts[i] = e.Text
		}
		out = append(out, k.key+": "+strings.Join(texts, ", "))
	}
	return out
}

// locationAsWritten is a binding's location as the config writes it:
// "repos: github.com/acme/billing".
func locationAsWritten(loc *config.Location) string {
	var parts []string
	if len(loc.Dirs) > 0 {
		texts := make([]string, len(loc.Dirs))
		for i, e := range loc.Dirs {
			texts[i] = e.Text
		}
		parts = append(parts, "dirs: "+strings.Join(texts, ", "))
	}
	if len(loc.Repos) > 0 {
		texts := make([]string, len(loc.Repos))
		for i, e := range loc.Repos {
			texts[i] = e.Text
		}
		parts = append(parts, "repos: "+strings.Join(texts, ", "))
	}
	if len(loc.RepoSets) > 0 {
		texts := make([]string, len(loc.RepoSets))
		for i, e := range loc.RepoSets {
			texts[i] = e.Text
		}
		parts = append(parts, "repo-sets: "+strings.Join(texts, ", "))
	}
	return strings.Join(parts, "; ")
}
