package cli

import (
	"fmt"

	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v3"

	"github.com/ctxtra/ctxtra/internal/config"
	"github.com/ctxtra/ctxtra/internal/yamlx"
)

func (a *app) configCmd() *cobra.Command {
	c := &cobra.Command{Use: "config", Short: "Change program settings", GroupID: "config", RunE: group,
		Example: "  ctxtra config set check-releases false\n  ctxtra config unset check-releases"}
	set := &cobra.Command{Use: "set KEY VALUE", Short: "Set a program setting", Args: exactly("KEY", "VALUE"),
		Long: `Set check-releases (true or false), max-ctx-chars, session-message.max-skills
or session-message.max-instructions (whole numbers of 0 or more).`,
		Example: "  ctxtra config set session-message.max-skills 0",
		RunE: a.run(func(_ *cobra.Command, args []string) error {
			s := newSources(a.IO)
			value, err := settingValue(args[1])
			if err != nil {
				return code(s.fail("config set", err))
			}
			return code(settingWrite(s, "set", args[0], value))
		})}
	unset := &cobra.Command{Use: "unset KEY", Short: "Remove a setting so its default applies", Args: exactly("KEY"),
		Example: "  ctxtra config unset check-releases",
		RunE: a.run(func(_ *cobra.Command, args []string) error {
			return code(settingWrite(newSources(a.IO), "unset", args[0], nil))
		})}
	c.AddCommand(set, unset)
	return c
}

func settingWrite(s *sources, verb, key string, value *yaml.Node) int {
	if err := writeSetting(s, key, value); err != nil {
		return s.fail("config "+verb, err)
	}
	fmt.Fprintf(s.Out, "%s %s\n", verb, key)
	return 0
}

// settingValue is the VALUE of config set, read as YAML.
func settingValue(v string) (*yaml.Node, error) {
	d, err := yamlx.ParseEntry([]byte(v))
	if err != nil {
		return nil, err
	}
	return d.Root, nil
}

// writeSetting sets key to value in the config, or removes it for a nil
// value, as config set and config unset do.
func writeSetting(s *sources, key string, value *yaml.Node) error {
	return s.editEntry(false, func(ed *config.Editor) error { return ed.Setting(key, value) })
}

// disableSkill removes name from system-skills in the same transaction as
// config unset; the skill's files stay. No command disables a skill: the
// app does.
func disableSkill(s *sources, name string) error {
	return s.editEntry(false, func(ed *config.Editor) error {
		_, err := ed.RemoveSystemSkill(name)
		return err
	})
}
