package cli

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/ctxtra/ctxtra/internal/config"
	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/profile"
	"github.com/ctxtra/ctxtra/internal/resolve"
	"github.com/ctxtra/ctxtra/internal/tui"
)

// profilesData is the app's Profiles part of the snapshot. The stored
// selection is read from its file, also while CTXTRA_PROFILES sets the
// active profiles.
func (b tuiBackend) profilesData(env *resolve.Env) tui.ProfilesData {
	d := tui.ProfilesData{Config: tui.NewLine(paths.Tilde(env.Path)), File: tui.NewLine(paths.Tilde(profile.StoredPath()))}
	stored, _, err := profile.Stored()
	if err != nil {
		d.StoredErr = tui.NewLine(err.Error())
	}
	for _, n := range stored {
		d.Stored = append(d.Stored, tui.NewLine(n))
	}
	active := profile.Current()
	for _, n := range active.Names {
		d.Active = append(d.Active, tui.NewLine(n))
	}
	switch active.Origin {
	case profile.FromEnv:
		d.From = tui.FromEnv
	case profile.FromStored:
		d.From = tui.FromStored
	}

	used := profile.Used(env.Config)
	names := slices.Sorted(maps.Keys(used))
	for _, n := range stored {
		if !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	for _, n := range names {
		p := tui.Profile{Name: tui.NewLine(n), Adds: tui.NewLine(strings.Join(profileAdds(env.Config, n), " · "))}
		for _, b := range used[n] {
			p.Bindings = append(p.Bindings, tui.NewLine(b))
		}
		d.Profiles = append(d.Profiles, p)
	}
	return d
}

// profileAdds is what the bindings that need profile name add, as the
// config writes it, one item per key.
func profileAdds(c *config.Config, name string) []string {
	var all config.Content
	for _, b := range c.Bindings {
		if !slices.ContainsFunc(b.Profiles, func(e config.Entry) bool { return !e.Not && e.Value == name }) {
			continue
		}
		all.Collections = append(all.Collections, b.Collections...)
		all.Instructions = append(all.Instructions, b.Instructions...)
		all.Skills = append(all.Skills, b.Skills...)
		all.SkillDirs = append(all.SkillDirs, b.SkillDirs...)
		all.MCPServers = append(all.MCPServers, b.MCPServers...)
	}
	return entriesAsWritten(all)
}

// SetProfiles stores names with the code of profile set and profile clear.
func (b tuiBackend) SetProfiles(_ context.Context, names []string) error {
	return setProfiles(loadEnv().Config, names)
}
