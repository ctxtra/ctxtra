package cli

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/ctxtra/ctxtra"
	"github.com/ctxtra/ctxtra/internal/agent/registry"
	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/setup"
)

// quiet are the commands after which setupNotices doesn't run: setup and
// onboard, which just ran setup, doctor, which shows the same lines under each agent,
// source validate, which reads only the folder it checks, check-updates, which sessions run in
// the background, and the ones that only print help, the version, import's forms or a completion script.
var quiet = []string{"setup", "onboard", "doctor", "validate", "check-updates", "help", "version", "import", "plugin", "bash", "zsh", "fish", "powershell"}

// root is the command tree.
func (a *app) root() *cobra.Command {
	root := &cobra.Command{
		Use:   "ctxtra",
		Short: "Add your instruction files and skills to agent sessions",
		Long: `ctxtra adds your instruction files and skills to coding-agent sessions, by
folder and repository, through the agents' session-start hooks.

Agents: ` + strings.Join(registry.Names(), ", ") + `.
Config: $XDG_CONFIG_HOME/ctxtra/config.yaml or ~/.config/ctxtra/config.yaml (format: ctxtra help config).

Run ` + "`ctxtra`" + ` with no command in a terminal to open the app (experimental).`,
		Version:           a.version,
		SilenceErrors:     true,
		SilenceUsage:      true,
		PersistentPreRunE: a.global,
		// Not through a.run: neither the app nor the help prints setup
		// notices after it.
		RunE: a.rootRun,
	}
	root.SetIn(a.In)
	root.SetOut(a.Out)
	root.SetErr(a.Err)
	root.SetVersionTemplate("{{.Version}}\n")
	// Defined here, so that cobra doesn't add -v for it.
	root.Flags().Bool("version", false, "print the version")
	pf := root.PersistentFlags()
	pf.BoolVar(&a.noInput, "no-input", false, "never ask; a step that needs an answer fails instead")
	root.AddGroup(
		&cobra.Group{ID: "setup", Title: "Set up:"},
		&cobra.Group{ID: "config", Title: "Change the config:"},
		&cobra.Group{ID: "inspect", Title: "See what sessions get:"},
		&cobra.Group{ID: "help", Title: "Help:"},
	)
	root.AddCommand(
		a.onboardCmd(), a.setupCmd(), a.updateCmd(), a.importCmd(),
		a.sourceCmd(), a.bindingCmd(), a.skillCmd(), a.mcpCmd(), a.profileCmd(),
		a.groupCmd(false), a.groupCmd(true), a.configCmd(),
		a.contextCmd(), a.doctorCmd(), a.checkUpdatesCmd(),
		a.versionCmd(), hookCmd(),
	)
	root.SetHelpCommand(a.helpCmd(root))
	root.SetHelpCommandGroupID("help")
	root.SetCompletionCommandGroupID("help")
	help := root.HelpFunc()
	root.SetHelpFunc(func(c *cobra.Command, args []string) {
		help(c, args)
		if c == root {
			fmt.Fprintf(c.OutOrStdout(), "\nHelp topics (ctxtra help TOPIC):\n%s", helpTopics())
		}
	})
	return root
}

// Positional arguments. Their errors are usage errors.

func noArgs(_ *cobra.Command, args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("unexpected argument %q", args[0])
	}
	return nil
}

// exactly accepts the arguments named in what, one each.
func exactly(what ...string) cobra.PositionalArgs {
	return func(_ *cobra.Command, args []string) error {
		switch {
		case len(args) < len(what):
			return fmt.Errorf("expected %s", strings.Join(what[len(args):], " "))
		case len(args) > len(what):
			return fmt.Errorf("unexpected argument %q", args[len(what)])
		}
		return nil
	}
}

// atMost accepts up to n arguments.
func atMost(n int) cobra.PositionalArgs {
	return func(_ *cobra.Command, args []string) error {
		if len(args) > n {
			return fmt.Errorf("unexpected argument %q", args[n])
		}
		return nil
	}
}

// group runs a command that only groups others: its help, or a usage
// error for an unknown subcommand.
func group(c *cobra.Command, args []string) error {
	if len(args) == 0 {
		return c.Help()
	}
	msg := fmt.Sprintf("unknown command %q for %q", args[0], c.CommandPath())
	c.SuggestionsMinimumDistance = 2
	if s := c.SuggestionsFor(args[0]); len(s) > 0 {
		msg += "\n\nDid you mean this?\n\t" + strings.Join(s, "\n\t")
	}
	return errors.New(msg)
}

// dirArg is the folder argument of the commands that show what a session
// gets: the current folder by default.
func dirArg(args []string) string {
	if len(args) == 1 {
		return args[0]
	}
	return "."
}

func (a *app) onboardCmd() *cobra.Command {
	var agents []string
	c := &cobra.Command{
		Use:   "onboard",
		Short: "Get started with guided hook setup, skills and instruction import",
		Long: `Set up hooks for your agents, learn about ctxtra's skills and choose which
ones to install. Then optionally start an installed agent to help move your
existing instruction files into ctxtra. Each step explains what it changes.

Needs an interactive terminal. For scripts and agents, use setup, skill install
and import separately. Without --agent, sets up every agent found on this machine.`,
		Example: `  ctxtra onboard
  ctxtra onboard --agent claude-code --agent codex`,
		Args:    noArgs,
		GroupID: "setup",
		RunE: a.run(func(*cobra.Command, []string) error {
			return code(onboard(a.IO, agents, a.prompts()))
		}),
	}
	c.Flags().StringArrayVar(&agents, "agent", nil, "set up only `AGENT` (repeatable)")
	return c
}

func (a *app) setupCmd() *cobra.Command {
	var o setup.Options
	c := &cobra.Command{
		Use:   "setup",
		Short: "Add ctxtra's hooks to your agents' user-level configs",
		Long: `Add hooks that run this binary to the user-level config of each agent, so
that new sessions get your instruction files and skills. Without --agent:
every agent found on this machine. Run it again after you move the binary.

Agents: ` + strings.Join(registry.Names(), ", ") + `.`,
		Example: `  ctxtra setup
  ctxtra setup --agent claude-code --agent codex --dry-run
  ctxtra setup --remove --agent cursor`,
		Args:    noArgs,
		GroupID: "setup",
		RunE: a.run(func(*cobra.Command, []string) error {
			return code(setupCmd(a.IO, o))
		}),
	}
	c.Flags().StringArrayVar(&o.Agents, "agent", nil, "change only `AGENT` (repeatable)")
	c.Flags().BoolVar(&o.Remove, "remove", false, "remove ctxtra's hook entries, and nothing else")
	c.Flags().BoolVar(&o.DryRun, "dry-run", false, "show what would change; change nothing")
	return c
}

func (a *app) importCmd() *cobra.Command {
	var start string
	var o importOpts
	c := &cobra.Command{
		Use:   "import [--dry-run [--json]] [--name NAME] [--bind PLACE] FORM … | import --plan ID --bind PLACE [--json]",
		Short: "Bring what other tools have into ctxtra, such as your agents' own instruction files",
		Long: `Bring what other tools have into ctxtra. The first word, the form, says
where it comes from:

` + importForms + `
ctxtra import without a form prints the forms and changes nothing.

With npx or gh, paste an install line from a skill site after import. ctxtra
reads the line as data and runs nothing in it: it fetches the repository with
git, shows the skills and their files, asks where they apply, and adds the
repository as a source and the skills in a new binding. Its options go before
npx or gh:

  --dry-run      show the plan and every file, and save the plan for a day;
                 change nothing else
  --json         with --dry-run, the plan as JSON, without the skills' text
  --name NAME    the new source's name, when the one ctxtra makes is taken
  --bind PLACE   where the skills apply, instead of the question: repo, dir,
                 everywhere, profile or none; ctxtra still asks yes or no

Without a terminal, such as in an agent, an import writes nothing but the
saved plan: show its plan to the user, then apply it with
ctxtra import --plan ID --bind PLACE, in the same folder. It writes exactly
that plan, or fails and writes nothing when the plan no longer holds.`,
		Example: `  ctxtra import native
  ctxtra import native --start claude-code
  ctxtra import npx skills add acme/skills --skill review
  ctxtra import gh skill install acme/skills review
  ctxtra import --dry-run npx skills add https://github.com/acme/skills/tree/main/skills/review
  ctxtra import --dry-run --json npx skills add acme/skills --skill review
  ctxtra import --plan 3f9a0c12b7de --bind repo`,
		Args:    cobra.ArbitraryArgs,
		GroupID: "setup",
		RunE: a.run(func(_ *cobra.Command, args []string) error {
			if o.bind != "" && !slices.Contains(bindChoices, o.bind) {
				fmt.Fprintf(a.Err, "ctxtra import: --bind %s: the choices are %s\n", o.bind, strings.Join(bindChoices, ", "))
				return code(2)
			}
			if o.plan != "" {
				if len(args) > 0 || o.dryRun || o.name != "" || start != "" {
					fmt.Fprintln(a.Err, "ctxtra import: --plan applies a saved plan, with --bind and --json only: ctxtra import --plan ID --bind PLACE")
					return code(2)
				}
				return code(runImportPlan(a.IO, o))
			}
			if len(args) > 0 && (args[0] == "npx" || args[0] == "gh") && start == "" {
				return code(runImportLine(a.IO, a.prompts(), o, args))
			}
			if o.name != "" || o.bind != "" || o.json {
				fmt.Fprintln(a.Err, "ctxtra import: --name, --bind and --json are for a pasted line: ctxtra import --name NAME npx skills add …")
				return code(2)
			}
			return code(runImportForms(a.IO, start, args))
		}),
	}
	// import's own options end at the form's word: what follows belongs to
	// the form.
	c.Flags().SetInterspersed(false)
	c.Flags().BoolVar(&o.dryRun, "dry-run", false, "show the plan; change nothing")
	c.Flags().StringVar(&o.name, "name", "", "the new source's name, for a pasted line")
	c.Flags().StringVar(&o.bind, "bind", "", "where the skills apply: repo, dir, everywhere, profile or none")
	c.Flags().BoolVar(&o.json, "json", false, "with --dry-run or --plan, print JSON")
	c.Flags().StringVar(&o.plan, "plan", "", "apply the plan with this ID, which --dry-run saved")
	// --start is native's: here it only says so.
	c.Flags().StringVar(&start, "start", "", "")
	_ = c.Flags().MarkHidden("start")
	c.AddCommand(a.importNativeCmd(), a.importPluginCmd())
	return c
}

func (a *app) importPluginCmd() *cobra.Command {
	var o importOpts
	var start string
	var skills []string
	var all bool
	c := &cobra.Command{
		Use:   "plugin NAME@CATALOG[#REF] [--skill NAME]... [--all] [--dry-run [--json]] [--name NAME] [--bind PLACE]",
		Short: "Import a plugin's skills, found through its marketplace catalog",
		Long: `Import the skills of an agent plugin. CATALOG is the git repository that
holds the marketplace catalog: OWNER/REPO for github.com, or a git address.
#REF reads the catalog at a branch or tag of that repository.

ctxtra reads the catalog once, now, with git: .claude-plugin/marketplace.json,
then .agents/plugins/marketplace.json, then .github/plugin/marketplace.json;
the first that lists the plugin wins. The plugin's repository becomes an
ordinary source, which starts at the commit the catalog pins and follows the
repository's branch; its updates are reviewed as for any source. ctxtra adds
only the plugin's skills, and names the parts it doesn't add.

As for a pasted line, ctxtra shows the plan with every file, asks where the
skills apply, and writes the source and a new binding. Options go anywhere:

  --skill NAME   import this skill of the plugin (repeatable)
  --all          import all of the plugin's skills, not every skill of its
                 repository
  --dry-run      show the plan and save it for a day; change nothing else
  --json         with --dry-run, the plan as JSON, without the skills' text
  --name NAME    the new source's name, when the one ctxtra makes is taken
  --bind PLACE   where the skills apply, instead of the question: repo, dir,
                 everywhere, profile or none; ctxtra still asks yes or no

A guide's /plugin marketplace add acme/agent-plugins and /plugin install
deploy@acme-tools are ctxtra import plugin deploy@acme/agent-plugins.`,
		Example: `  ctxtra import plugin deploy@acme/agent-plugins --skill deploy
  ctxtra import plugin skill-creator@anthropics/claude-plugins-official
  ctxtra import plugin deploy@acme/agent-plugins --all --dry-run --json
  ctxtra import plugin git-commit@github/awesome-copilot#marketplace`,
		Args: cobra.ArbitraryArgs,
		RunE: a.run(func(_ *cobra.Command, args []string) error {
			switch {
			case start != "":
				fmt.Fprintf(a.Err, "ctxtra import plugin: --start belongs to the native form: ctxtra import native --start %s\n", start)
				return code(2)
			case o.plan != "":
				fmt.Fprintln(a.Err, "ctxtra import plugin: --plan applies a saved plan without a form: ctxtra import --plan ID --bind PLACE")
				return code(2)
			case o.bind != "" && !slices.Contains(bindChoices, o.bind):
				fmt.Fprintf(a.Err, "ctxtra import plugin: --bind %s: the choices are %s\n", o.bind, strings.Join(bindChoices, ", "))
				return code(2)
			case len(args) == 0:
				fmt.Fprintln(a.Err, "ctxtra import plugin: name the plugin and its catalog: ctxtra import plugin NAME@CATALOG")
				return code(2)
			case len(args) > 1:
				fmt.Fprintf(a.Err, "ctxtra import plugin: one plugin a line; %q is extra\n", args[1])
				return code(2)
			}
			return code(runImportPlugin(a.IO, a.prompts(), o, args[0], skills, all))
		}),
	}
	c.Flags().StringArrayVarP(&skills, "skill", "s", nil, "import the plugin's skill `NAME` (repeatable)")
	c.Flags().BoolVar(&all, "all", false, "import all of the plugin's skills")
	c.Flags().BoolVar(&o.dryRun, "dry-run", false, "show the plan; change nothing")
	c.Flags().BoolVar(&o.json, "json", false, "with --dry-run, print JSON")
	c.Flags().StringVar(&o.name, "name", "", "the new source's `NAME`")
	c.Flags().StringVar(&o.bind, "bind", "", "where the skills apply: repo, dir, everywhere, profile or none")
	// --start and --plan belong elsewhere: here they only say so.
	c.Flags().StringVar(&start, "start", "", "")
	c.Flags().StringVar(&o.plan, "plan", "", "")
	_ = c.Flags().MarkHidden("start")
	_ = c.Flags().MarkHidden("plan")
	return c
}

func (a *app) importNativeCmd() *cobra.Command {
	var start string
	var dryRun bool
	c := &cobra.Command{
		Use:   "native",
		Short: "Back up your agents' own instruction files, and move them into ctxtra",
		Long: `Back up the instruction files that your agents have of their own (such as
~/.claude/CLAUDE.md) and list them. With --start, then start that agent with
the ctxtra skill to move them into ctxtra, so that all your agents get them.
The agent shows you the result and empties the files only if you agree.

--start needs a terminal and the ctxtra skill (ctxtra skill install ctxtra).`,
		Example: `  ctxtra import native
  ctxtra import native --start claude-code`,
		Args: noArgs,
		RunE: a.run(func(*cobra.Command, []string) error {
			return code(runImport(a.IO, start, dryRun, a.prompts()))
		}),
	}
	c.Flags().StringVar(&start, "start", "", "start `AGENT` to move the files into ctxtra")
	c.Flags().BoolVar(&dryRun, "dry-run", false, "list the files; back up and start nothing")
	return c
}

func (a *app) sourceCmd() *cobra.Command {
	c := &cobra.Command{
		Use:                   "source",
		RunE:                  group,
		DisableFlagsInUseLine: true,
		Short:                 "Add, update and remove sources: repositories and folders of files",
		Long: `A source is where instruction files, skills and MCP servers come from:

  repo  a git repository, read at the commit you accepted; ctxtra.lock, next
        to the config, holds the accepted commits
  dir   a folder of your own files, read live: changes apply right away

Bindings name the files of a source as SOURCE:PATH, and its servers as
SOURCE:SERVER.`,
		Example: `  ctxtra source add --repo https://github.com/acme/agent-context
  ctxtra source update`,
		GroupID: "config",
	}
	c.AddCommand(a.sourceAddCmd(), a.sourceListCmd(), a.sourceShowCmd(), a.sourceSkillsCmd(), a.sourceUpdateCmd(), a.sourceDownloadCmd(),
		a.sourceTrustCmd(), a.sourceRemoveCmd(), a.sourceValidateCmd())
	return c
}

func (a *app) sourceAddCmd() *cobra.Command {
	o := addOptions{checkUpdates: true}
	c := &cobra.Command{
		Use:   "add (--repo URL | --dir DIR)",
		Short: "Add a git repository or a folder as a source",
		Long: `Add a source.

--repo adds a git repository, read at accepted commits: ctxtra fetches what
the source follows and records its commit in ctxtra.lock. Sessions use exactly
that commit until you accept a newer one with ctxtra source update. A source
follows one of:

  --branch BRANCH  new commits on the branch (the default: the remote's
                   default branch, or your clone's checked-out branch)
  --tag TAG        the tag; when someone moves it, you review the change
  --rev REV        one commit; REV may be any revision, such as a short ID,
                   a tag, HEAD~1 or main~1, and the config gets its full ID

--subdir PATH makes a folder of the repository the source's top: its
manifest and every SOURCE:PATH are under it. The size limits still count the
whole repository, and nothing is written when it is over them.

URL may be the path of your clone: then ctxtra follows its checked-out
branch, and uses only committed files.

Sessions check a repo source for new commits, or a moved tag, in the
background at most once an hour, using your git credentials. Credential
helpers or hardware keys can ask for approval or a touch. Use
--check-updates=false to turn checks off. A source at a rev has nothing to
check.

Without --name, a source is named after the repository, and with --subdir
after the repository and the folder's last part.

--dir adds a folder of your own files, read live: changes apply to new
sessions right away, without review. When the folder is in a repository with
a remote, others can push to it: ctxtra reads it only after ctxtra source
trust NAME.

Adding the same repository, branch, tag or rev and subdir again changes
nothing, also with another --name.`,
		Example: `  ctxtra source add --repo https://github.com/acme/agent-context
  ctxtra source add --repo https://github.com/acme/agent-context --subdir teams/billing
  ctxtra source add --repo https://github.com/acme/observability-ctx --tag v1.4.0
  ctxtra source add --repo ~/dev/agent-context --name team-dev
  ctxtra source add --dir ~/dev/dotfiles`,
		Args: noArgs,
		RunE: a.run(func(cmd *cobra.Command, _ []string) error {
			refs := 0
			for _, f := range []string{"branch", "tag", "rev"} {
				if cmd.Flags().Changed(f) {
					refs++
				}
			}
			switch {
			case (o.repo == "") == (o.dir == ""):
				return errors.New("give --repo URL or --dir DIR")
			case o.dir != "" && (refs > 0 || cmd.Flags().Changed("subdir") || cmd.Flags().Changed("check-updates")):
				return errors.New("--branch, --tag, --rev, --subdir and --check-updates are for --repo; a dir source is read live")
			case refs > 1:
				return errors.New("give one of --branch, --tag and --rev")
			case o.rev != "" && cmd.Flags().Changed("check-updates"):
				return errors.New("a source at a rev has nothing to check; leave out --check-updates")
			}
			s := newSources(a.IO)
			return s.result("source add", s.add(o))
		}),
	}
	f := c.Flags()
	f.StringVar(&o.repo, "repo", "", "add the git repository at `URL`, or your clone at a path")
	f.StringVar(&o.dir, "dir", "", "add the folder `DIR`, read live")
	f.StringVar(&o.branch, "branch", "", "follow `BRANCH` (default: the remote's default branch, or the clone's checked-out branch)")
	f.StringVar(&o.tag, "tag", "", "follow the tag `TAG`")
	f.StringVar(&o.rev, "rev", "", "stay at the commit `REV`, any revision; the config gets its full ID")
	f.StringVar(&o.subdir, "subdir", "", "make the folder `PATH` of the repository the source's top")
	f.StringVar(&o.name, "name", "", "name the source `NAME` (default: from the URL or folder)")
	f.BoolVar(&o.dryRun, "dry-run", false, "check and show the change; change nothing and fetch nothing")
	f.BoolVar(&o.checkUpdates, "check-updates", true, "have sessions check the source for new commits at most once an hour; use --check-updates=false to disable")
	return c
}

func (a *app) sourceListCmd() *cobra.Command {
	var asJSON bool
	c := &cobra.Command{
		Use:     "list",
		Short:   "List the sources",
		Example: "  ctxtra source list\n  ctxtra source list --json",
		Args:    noArgs,
		RunE: a.run(func(*cobra.Command, []string) error {
			return code(newSources(a.IO).list(asJSON))
		}),
	}
	c.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	return c
}

func (a *app) sourceShowCmd() *cobra.Command {
	var asJSON bool
	c := &cobra.Command{
		Use:     "show NAME",
		Short:   "Show a source: its accepted commit, state and last check",
		Example: `  ctxtra source show team`,
		Args:    exactly("NAME"),
		RunE: a.run(func(_ *cobra.Command, args []string) error {
			return code(newSources(a.IO).show(args[0], asJSON))
		}),
	}
	c.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	return c
}

func (a *app) sourceUpdateCmd() *cobra.Command {
	var full, dryRun, asJSON bool
	c := &cobra.Command{
		Use:   "update [NAME]...",
		Short: "Fetch repo sources, review what changed, and accept it",
		Long: `Fetch the repo sources (all of them without NAME), show what changed in
the files your bindings use, and ask whether to accept the new commit. New
sessions get the new files only after you accept them; ctxtra.lock records
the accepted commit. What counts as new depends on what the source follows:
new commits of a branch that change files under its subdir, a moved tag, and
for a rev nothing until you edit it. A changed branch, tag or rev is reviewed
as a change from the accepted commit; another address or subdir is a new
source, reviewed from nothing, as is a source without an accepted commit.

The review warns about text that is easy to miss in the lines that change:
hidden characters, HTML comments, long encoded blocks, curl | sh and similar
commands, secret paths like ~/.ssh, new URLs, and new executable files. The
warnings don't block anything, and no warning doesn't mean the source is safe.

Accepting needs a terminal. --dry-run fetches and shows the same review but
accepts and dismisses nothing; it works anywhere, for example in an agent. It
writes only to ctxtra's cache.`,
		Example: `  ctxtra source update
  ctxtra source update team --full
  ctxtra source update --dry-run --json`,
		RunE: a.run(func(_ *cobra.Command, args []string) error {
			if asJSON && !dryRun {
				return errors.New("--json needs --dry-run")
			}
			s := newSources(a.IO)
			s.full, s.prompt = full, a.prompts()
			return code(s.update(args, dryRun, asJSON))
		}),
	}
	c.Flags().BoolVar(&full, "full", false, "show every changed file in full, also the ones you don't use")
	c.Flags().BoolVar(&dryRun, "dry-run", false, "fetch and review only; accept and dismiss nothing")
	c.Flags().BoolVar(&asJSON, "json", false, "print JSON (with --dry-run)")
	return c
}

func (a *app) sourceDownloadCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "download [NAME]...",
		Short: "Download exactly the commits that ctxtra.lock accepted",
		Long: `Download the commits that ctxtra.lock accepted into ctxtra's store, for
example on a new machine. It asks nothing, accepts nothing new and never
changes ctxtra.lock. Sources that are not on this machine are skipped.`,
		Example: `  ctxtra source download`,
		RunE: a.run(func(_ *cobra.Command, args []string) error {
			return code(newSources(a.IO).download(args))
		}),
	}
}

func (a *app) sourceTrustCmd() *cobra.Command {
	var dryRun bool
	c := &cobra.Command{
		Use:   "trust NAME",
		Short: "Read a dir source live although its repository has remotes",
		Long: `Trust the dir source NAME: record the remotes of its folder's repository,
and read its files live, without review, while they stay the same. When they
change, ctxtra stops reading the folder until you trust it again. A folder
whose repository has no remote needs no trust.`,
		Example: `  ctxtra source trust dotfiles`,
		Args:    exactly("NAME"),
		RunE: a.run(func(_ *cobra.Command, args []string) error {
			s := newSources(a.IO)
			return s.result("source trust", s.trust(args[0], dryRun))
		}),
	}
	c.Flags().BoolVar(&dryRun, "dry-run", false, "show the change; change nothing")
	return c
}

func (a *app) sourceValidateCmd() *cobra.Command {
	var asJSON bool
	c := &cobra.Command{
		Use:   "validate DIR",
		Short: "Check a source's ctxtra-source.yaml, for example in CI",
		Long: `Check DIR/ctxtra-source.yaml, the manifest of a checkout of a source, the way
sessions read it: its YAML, its collections, MCP servers and repo sets.

It reads only DIR: not your config or sources, and it runs and fetches
nothing. It checks that the manifest is usable, not what the files say.

Exit code: 0 without errors, also with warnings; 1 with errors.`,
		Example: `  ctxtra source validate .
  ctxtra source validate ~/dev/team-ctx --json`,
		Args: exactly("DIR"),
		RunE: a.run(func(_ *cobra.Command, args []string) error {
			wd, _ := os.Getwd()
			return code(validateSource(a.IO, paths.Resolve(wd, args[0]), asJSON))
		}),
	}
	c.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	return c
}

func (a *app) sourceRemoveCmd() *cobra.Command {
	var dryRun bool
	c := &cobra.Command{
		Use:   "remove NAME",
		Short: "Remove a source, its accepted commit and every part of the config that names it",
		Long: `Remove a source, its accepted commit and every part of the config that names
it: entries from the source in bindings and collections, the config's skills
and MCP servers in it, the entries that name those, and bindings and
collections left with nothing. It prints each one; --dry-run prints them and
changes nothing.`,
		Example: `  ctxtra source remove team --dry-run
  ctxtra source remove team`,
		Args: exactly("NAME"),
		RunE: a.run(func(_ *cobra.Command, args []string) error {
			s := newSources(a.IO)
			return s.result("source remove", s.removeSource(args[0], dryRun))
		}),
	}
	c.Flags().BoolVar(&dryRun, "dry-run", false, "show the change; change nothing")
	return c
}

func (a *app) skillCmd() *cobra.Command {
	c := &cobra.Command{
		Use:                   "skill",
		RunE:                  group,
		DisableFlagsInUseLine: true,
		Short:                 "Show and install ctxtra's own skills",
		Long: `ctxtra comes with skills for your agents:

  ctxtra         lets your agents set up and change ctxtra for you
  ctxtra-follow  when an agent's work moves to another folder, it gets your
                 bindings for that folder too`,
		Example: `  ctxtra skill install ctxtra`,
		GroupID: "config",
	}
	var asJSON bool
	list := &cobra.Command{
		Use:     "list",
		Short:   "List ctxtra's skills and whether each is installed",
		Example: "  ctxtra skill list",
		Args:    noArgs,
		RunE: a.run(func(*cobra.Command, []string) error {
			return code(skillList(a.IO, asJSON))
		}),
	}
	list.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	show := &cobra.Command{
		Use:     "show NAME",
		Short:   "Print a skill, to give it to any agent",
		Example: `  ctxtra skill show ctxtra`,
		Args:    exactly("NAME"),
		RunE: a.run(func(_ *cobra.Command, args []string) error {
			return code(skillShow(a.IO, args[0]))
		}),
	}
	var dryRun bool
	install := &cobra.Command{
		Use:   "install NAME",
		Short: "Install a skill and add it to every session",
		Long: `Write the skill to ~/.local/share/ctxtra/skills/NAME and add its name to
system-skills in the config so it appears in every session.`,
		Example: `  ctxtra skill install ctxtra
  ctxtra skill install ctxtra-follow`,
		Args: exactly("NAME"),
		RunE: a.run(func(_ *cobra.Command, args []string) error {
			return code(skillInstall(a.IO, args[0], dryRun))
		}),
	}
	install.Flags().BoolVar(&dryRun, "dry-run", false, "show the change; change nothing")
	c.AddCommand(list, show, install)
	return c
}

func (a *app) contextCmd() *cobra.Command {
	c := &cobra.Command{
		Use:                   "context",
		RunE:                  group,
		DisableFlagsInUseLine: true,
		Short:                 "See what a session in a folder gets, and why",
		Long: `See what a new session in DIR (default: the current folder) gets from your
bindings. These commands only read: they fetch nothing and change nothing.`,
		Example: `  ctxtra context explain ~/dev/work/api
  ctxtra context show`,
		GroupID: "inspect",
	}
	var filesJSON bool
	var agentName string
	var profileNames []string
	files := &cobra.Command{
		Use:     "files [DIR]",
		Short:   "List the instruction files and skills a session gets",
		Example: `  ctxtra context files ~/dev/work/api`,
		Args:    atMost(1),
		RunE: a.run(func(_ *cobra.Command, args []string) error {
			r, err := a.newReport(agentName, profileNames)
			if err != nil {
				return err
			}
			return code(r.files(dirArg(args), filesJSON))
		}),
	}
	files.Flags().BoolVar(&filesJSON, "json", false, "print JSON")
	var o showOptions
	show := &cobra.Command{
		Use:   "show [DIR]",
		Short: "Print the exact text a session gets",
		Long: `Print the exact text that ctxtra adds to a new session in DIR.

--exclude-session prints only what DIR adds to a session that runs in another
folder already: ctxtra resolves that folder again now, it doesn't read the
running session. --part prints one part of a long text, for agents that cut
long command output.`,
		Example: `  ctxtra context show
  ctxtra context show ~/dev/api --exclude-session ~/dev/web --part 1`,
		Args: atMost(1),
		RunE: a.run(func(_ *cobra.Command, args []string) error {
			r, err := a.newReport(agentName, profileNames)
			if err != nil {
				return err
			}
			return code(r.show(dirArg(args), o))
		}),
	}
	show.Flags().StringArrayVar(&o.exclude, "exclude-session", nil, "leave out what a session in `DIR` gets (repeatable)")
	show.Flags().IntVar(&o.part, "part", 0, fmt.Sprintf("print part `N` of the text, in parts of at most %d bytes", showPart))
	var explainJSON bool
	explain := &cobra.Command{
		Use:     "explain [DIR]",
		Short:   "Show why each binding matches or not, and the size of each file",
		Example: `  ctxtra context explain ~/dev/work/api`,
		Args:    atMost(1),
		RunE: a.run(func(_ *cobra.Command, args []string) error {
			r, err := a.newReport(agentName, profileNames)
			if err != nil {
				return err
			}
			return code(r.explain(dirArg(args), explainJSON))
		}),
	}
	explain.Flags().BoolVar(&explainJSON, "json", false, "print JSON")
	for _, cmd := range []*cobra.Command{files, show, explain} {
		cmd.Flags().StringVar(&agentName, "agent", "", "as a session of `AGENT`; without it, bindings with agents don't apply")
		cmd.Flags().StringArrayVar(&profileNames, "profile", nil, "as a session with only `NAME` active, instead of the current profiles (repeatable)")
	}
	c.AddCommand(files, show, explain)
	return c
}

func (a *app) doctorCmd() *cobra.Command {
	var asJSON bool
	c := &cobra.Command{
		Use:   "doctor [DIR]",
		Short: "Check the config, the agents' setup and recent hook runs",
		Long: `Check config problems in every binding, what a session in DIR (default: the
current folder) gets, the setup of every agent (including Codex's hook trust),
and the last hook runs there. It exits with 1 when it finds a problem.

In a terminal and without --json, it also starts the update checks that are
due in the background, as a session does, at most once an hour. The config's
check-releases: false and a source's check-updates: false turn them off, and
CTXTRA_NO_UPDATE_CHECK=1 stops them.`,
		Example: `  ctxtra doctor`,
		Args:    atMost(1),
		GroupID: "inspect",
		RunE: a.run(func(_ *cobra.Command, args []string) error {
			r, _ := a.newReport("", nil)
			// Only for a person: an agent's sandbox can stop the check, and
			// the failure would wait an hour for the next try.
			return code(r.doctor(dirArg(args), asJSON, !asJSON && Interactive(a.IO)))
		}),
	}
	c.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	return c
}

func (a *app) versionCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "version",
		Short:   "Print the version",
		Example: "  ctxtra version\n  ctxtra --version",
		Args:    noArgs,
		GroupID: "help",
		RunE: a.run(func(*cobra.Command, []string) error {
			fmt.Fprintln(a.Out, a.version)
			return nil
		}),
	}
}

// helpCmd shows help for a command, or a docs topic of this version.
func (a *app) helpCmd(root *cobra.Command) *cobra.Command {
	return &cobra.Command{
		Use:   "help [COMMAND... | TOPIC]",
		Short: "Help for a command, or a docs topic",
		Long: `Help for a command, the same as COMMAND --help, or a topic of the docs of
this version:

` + helpTopics(),
		Example: `  ctxtra help source add
  ctxtra help config`,
		RunE: a.run(func(_ *cobra.Command, args []string) error {
			if len(args) == 1 {
				if t, ok := findTopic(args[0]); ok {
					text, err := t.read()
					if err != nil {
						fmt.Fprintf(a.Err, "ctxtra help: %v\n", err)
						return exitCode(1)
					}
					fmt.Fprint(a.Out, text)
					return nil
				}
			}
			c, rest, err := root.Find(args)
			if err != nil || len(rest) > 0 {
				return fmt.Errorf("no command or topic %q; topics:\n%s", strings.Join(args, " "), helpTopics())
			}
			return c.Help()
		}),
	}
}

// hookCmd documents the hook entry point. Run calls the hook before the
// command tree, so this command never runs.
func hookCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "hook AGENT [EVENT [--slot K --of N]]",
		Short: "The entry point of the agents' hooks",
		Long: `The command that the hooks written by ctxtra setup run: it reads the agent's
hook input (JSON) on stdin and answers with the text for the session, in the
agent's format. EVENT defaults to SessionStart. Agents with a size limit per
hook run several hooks, each with its slot K of N. It never fails a session:
problems go into the answer and the log. You don't run it yourself.

ctxtra hook --clean-sessions deletes the records of sessions that no hook
used for 30 days. Sessions start it in the background once a day.`,
		Hidden:                true,
		DisableFlagParsing:    true,
		DisableFlagsInUseLine: true,
		Run:                   func(*cobra.Command, []string) {},
	}
}

// helpTopics lists the help topics, for help texts.
func helpTopics() string {
	var b strings.Builder
	for _, t := range topics {
		fmt.Fprintf(&b, "  %-10s %s\n", t.name, t.about)
	}
	return b.String()
}

// skillNames lists ctxtra's skills, for messages.
func skillNames() string { return strings.Join(ctxtra.SkillNames(), ", ") }
