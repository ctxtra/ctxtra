package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/ctxtra/ctxtra"
	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/resolve"
	"github.com/ctxtra/ctxtra/internal/tui"
)

// settingsData is the app's Settings part of the snapshot: the settings
// that config set changes, with their values and defaults, and ctxtra's
// skills.
func (b tuiBackend) settingsData(env *resolve.Env) tui.SettingsData {
	c := env.Config
	count := func(key string, v *int, def int) tui.Setting {
		s := tui.Setting{Key: key, Kind: tui.SettingCount, Default: tui.NewLine(strconv.Itoa(def))}
		if v != nil {
			s.Value = tui.NewLine(strconv.Itoa(*v))
		}
		return s
	}
	releases := tui.Setting{Key: "check-releases", Kind: tui.SettingBool, Default: tui.NewLine("true")}
	if c.CheckReleases != nil {
		releases.Value = tui.NewLine(strconv.FormatBool(*c.CheckReleases))
	}
	d := tui.SettingsData{
		File: tui.NewLine(paths.Tilde(paths.ConfigPath())),
		Settings: []tui.Setting{
			releases,
			count("max-ctx-chars", c.MaxCtxChars, 0),
			count("session-message.max-instructions", c.SessionMessage.MaxInstructions, resolve.DefaultSessionMessage.MaxInstructions),
			count("session-message.max-skills", c.SessionMessage.MaxSkills, resolve.DefaultSessionMessage.MaxSkills),
		},
	}
	for _, name := range ctxtra.SkillNames() {
		d.Skills = append(d.Skills, tui.OwnSkill{
			Name:      name,
			Enabled:   slices.Contains(c.SystemSkills, name),
			Installed: skillInstalled(name),
		})
	}
	return d
}

// appSources are the CLI's writes for the app: what they would print is
// left out, and each change's result is its error.
func appSources() *sources {
	return newSources(IO{In: strings.NewReader(""), Out: io.Discard, Err: io.Discard})
}

func (b tuiBackend) SetSetting(_ context.Context, key, value string) error {
	v, err := settingValue(value)
	if err != nil {
		return err
	}
	return writeSetting(appSources(), key, v)
}

func (b tuiBackend) ResetSetting(_ context.Context, key string) error {
	return writeSetting(appSources(), key, nil)
}

func (b tuiBackend) InstallSkill(_ context.Context, name string) error {
	if ctxtra.Skill(name) == nil {
		return fmt.Errorf("no skill %q; skills: %s", name, skillNames())
	}
	if _, _, err := installSkill(appSources(), name); err != nil {
		// The app never tells the user to run a command.
		return errors.New(withoutCommand(err.Error()))
	}
	return nil
}

func (b tuiBackend) RemoveSkill(_ context.Context, name string) error {
	return disableSkill(appSources(), name)
}

func (b tuiBackend) ShowSkill(_ context.Context, name string) (tui.Text, error) {
	if ctxtra.Skill(name) == nil {
		return tui.Text{}, fmt.Errorf("no skill %q; skills: %s", name, skillNames())
	}
	var out strings.Builder
	if err := printSkill(&out, name); err != nil {
		return tui.Text{}, err
	}
	return tui.NewText(out.String()), nil
}
