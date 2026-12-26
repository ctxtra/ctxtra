# ctxtra guide

Add your own instruction files and skills to Claude Code, Codex CLI, Pi, OpenCode, Muse Code, Hermes Agent,
DeepSeek Harness (dsh), Cursor Agent CLI, GitHub Copilot CLI, Antigravity and Devin (Devin CLI, and Devin Desktop,
formerly Windsurf) sessions, for the folders and repositories you choose, in every worktree. Nothing is written into
repositories, and the repo's own `AGENTS.md` and your user-level agent files keep working as before.

**Status: preview (`v0`, config `ctxtra/config/v1`).** The config format may still change. ctxtra does
not check what the bound files say: bind only files you wrote or reviewed.

## How it works

The agent IDs for commands are `claude-code`, `github-copilot` and `hermes-agent`. The other IDs are
`codex`, `cursor`, `opencode`, `pi`, `antigravity`, `devin`, `muse` and `dsh`.
After upgrading from an earlier release, run `ctxtra setup` again. Earlier hook and proxy entries add
nothing with this release. Setup replaces them; `ctxtra doctor` lists the command for each agent that
needs it. Once every agent is set up again, you can delete `~/.ctxtra`.

`ctxtra setup` adds a session-start hook to each agent's user-level config. When a session starts, the
hook reads your config, finds the bindings that match the session folder, and gives the agent the bound
files and a list of the bound skills. Pi and OpenCode have no command hooks: for them, setup writes a small
extension (`~/.pi/agent/extensions/ctxtra.ts`, `~/.config/opencode/plugins/ctxtra.ts`) that runs ctxtra.
For Copilot, setup writes a hook file of its own, `~/.copilot/hooks/ctxtra.json`.
For Antigravity, setup adds a hook named `ctxtra` to `~/.gemini/config/hooks.json`, which the Antigravity
CLI (`agy`), App and IDE share.
For Devin, setup adds a hook to `~/.config/devin/config.json`, which Devin CLI and Devin Desktop share.
Hermes's shell hooks don't get the session folder, so setup writes a Python plugin (`~/.hermes/plugins/ctxtra/`)
that adds the text to the first message of each session.
DSH's command hooks need an extra package, so setup writes a plugin, `~/.dsh/ctxtra.mjs`, and adds the row that
loads it to `~/.dsh/cordis.patch.yml`, which applies to every profile.

For Claude Code, setup also writes a small plugin, `~/.claude/skills/ctxtra/`, that offers the bound skills as
slash commands: type `/` in a session to see them, each with its description and `(ctxtra)`. See
[Skills as slash commands in Claude Code](#skills-as-slash-commands-in-claude-code).

At session start, Claude Code, Codex, Muse and Pi also show you a summary, for example:

```text
✓ ctxtra added 3 instructions and 3 skills
Instructions:
  dotfiles
  - global/english.md
  - go/style.md
  local
  - ~/work/AGENTS.md
Skills:
  ctxtra
  - ctxtra
  team-ctx
  - deploy
  - review
```

Selected MCP servers also appear in the count, for example
`✓ ctxtra added 3 instructions, 3 skills and 1 MCP server`. An `MCP servers:` list shows up to 30 of
them, without groups: a server from a source is shown as `SOURCE:NAME`, one of your config by its name.
Servers awaiting sign-in or approval are included, with their notices below. With no selected servers,
the summary stays as above.

The lists are grouped by source, in the order the session gets them. A file from a source is shown by its
path in the source; when one source's folder is inside another's, its files are in the inner source. A file that is in no source is in the `local` group, by its full path, from `~` when it
is under your home folder. Skills are shown by name. The skills that `ctxtra skill install` adds are in the
`ctxtra` group.

Each group lists up to 30 entries, then `+N more`. Change those limits with `session-message`:

```yaml
session-message:
  max-instructions: 10
  max-skills: 0
```

Zero hides that list. The first line still counts all instructions and skills.
Errors and notices appear below: the first three errors, with their line in the config or the command that fixes
them, and how many more `ctxtra doctor` shows. Over capacity is an error;
the message names files that did not fit. Cursor, Copilot, Antigravity, OpenCode, Hermes and DSH cannot
show a separate message to the user. `ctxtra doctor` and `ctxtra context explain` show the same errors.

## Install

On macOS and Linux (Intel or ARM64), install the latest stable release:

```bash
curl -q -fsSL --proto '=https' https://ctxtra.dev/install.sh | sh
```

The installer downloads the GitHub release archive, checks its SHA-256 checksum, and links
`~/.local/bin/ctxtra` to the binary in `~/.local/lib/ctxtra`. If the directory is missing from `PATH`,
the installer adds it to the startup files for Bash, Zsh, or Fish and prints the files it changed.
Open a new terminal to use `ctxtra` by name, or run `~/.local/bin/ctxtra` in your current terminal.
For other shells, configure `PATH` in the shell's startup file. To leave startup files alone,
pass `CTXTRA_NO_MODIFY_PATH=1` to the installer.

```bash
curl -q -fsSL --proto '=https' https://ctxtra.dev/install.sh | CTXTRA_NO_MODIFY_PATH=1 sh
```

Run `ctxtra update` to update to the latest release, or run the installer again. To install a specific
release or release candidate, for example to go back to an earlier one, pass its version:

```bash
curl -q -fsSL --proto '=https' https://ctxtra.dev/install.sh | sh -s -- v0.7.2
```

You can fetch the script without `| sh` to read it first.
To verify the signed release provenance, see [Releasing](../RELEASING.md).

You can also install with Homebrew (`brew install atelpis/tap/ctxtra`) or Go 1.27.5+
(`go install github.com/ctxtra/ctxtra/cmd/ctxtra@latest`). To upgrade, run
`brew upgrade atelpis/tap/ctxtra` or repeat the `go install` command: `ctxtra update` prints that command for
you. If you build from a clone, check out the version you want and rebuild it.

Set up the agent hooks after installing:

```bash
ctxtra setup --dry-run  # show what would change
ctxtra setup            # every agent found on this machine, or --agent claude-code --agent codex
```

To be guided instead, run `ctxtra onboard`, or `ctxtra` to open the app on Get started. Both
set up your agents and ctxtra's skills; `onboard` also offers to move your agents' own instructions into
ctxtra.

`setup` adds hooks that run the binary you started it from, by its full path: agents started from the Dock
often don't have `~/go/bin` in their `PATH`. For the curl installer's binary, that path is the `~/.local/bin/ctxtra` link,
even when you start setup before that folder is in your `PATH`. It changes only its own hook entries and backs up each file it
changes to `~/.local/state/ctxtra/backups`. Setup and config edits keep the latest three backups per original file,
pruning only after a successful change. The latest backup is reused when its content is unchanged.
Cleanup is best effort: if an older backup cannot be removed, extra copies stay without failing the
config change. Import backups are not pruned. Older config backups without a
full-path hash in their names are left alone: their original paths cannot be identified safely. You can
remove those manually when you no longer need them; agent config backups may contain tokens.
Codex runs the hooks only after you trust them once (`/hooks` in Codex), and
asks once more after a hook changed, for example after an upgrade that changes the hooks.
Hermes loads the plugin only after you enable it once (`hermes plugins enable ctxtra`).
`ctxtra setup --remove` removes them.

After setting up this release, an upgrade needs `ctxtra setup` only when the release notes say so, 0.x releases included: each release
keeps serving what an earlier one set up ([setup compatibility](spec.md#setup-compatibility)). When the
notes say so, Codex asks once to trust the changed hooks after setup, and Hermes needs the plugin reloaded, or
Hermes restarted, if it is running. If the binary moves, run `ctxtra setup` again, and trust the hooks again
in Codex; `doctor` shows which binary the hooks run and whether it exists. Every other command says so too: a
line on stderr per agent whose setup needs you (a missing or other binary, an older setup with less room, a
setup that is incomplete or gone, an agent found since the last setup), with the command that repairs it (see
[the spec](spec.md#setup-notices)). Until then, Claude Code, Codex, Muse, Devin and Pi say at session
start that the binary is missing; the other agents add nothing, without a word.

At most once an hour, a session checks in the background for a new ctxtra release, and the next session
tells you when there is one, with the command that upgrades it. Opening the app, or running `ctxtra doctor`
in a terminal, starts the same check. The check sends your IP address and ctxtra
version to GitHub. To turn it off, add `check-releases: false` to the config; `CTXTRA_NO_UPDATE_CHECK=1` stops it for
one environment, such as CI, if the hook inherits it. Muse clears that variable: turn release checks off in
its config and checks off on each repo source instead. See [Update checks](spec.md#update-checks).

To get release candidates before each release, install the `ctxtra-rc` formula instead:
`brew uninstall ctxtra && brew install atelpis/tap/ctxtra-rc`. A release candidate, such as
`v0.6.0-rc.1`, may still change before its release. The formula installs the same `ctxtra` command at the
same path, so the hooks keep working. It also follows every release, and its update notice includes release
candidates. Update it with `brew upgrade atelpis/tap/ctxtra-rc`. You can't install both formulas. To go
back, run `brew uninstall ctxtra-rc && brew install atelpis/tap/ctxtra`. The older release may not serve
what a release candidate set up: if you ran `ctxtra setup` with it, run `ctxtra setup` again.

To uninstall, remove the hooks first, then the binary:

```bash
ctxtra setup --remove
rm -r ~/.local/bin/ctxtra ~/.local/lib/ctxtra   # curl installer; or brew uninstall, or delete the go install binary
```

The curl installer marks the lines it adds to startup files with `# PATH set by the ctxtra installer`. Delete
that comment and the lines below it. Your config and data stay in `~/.config/ctxtra`, `~/.local/share/ctxtra`,
`~/.local/state/ctxtra` and `~/.cache/ctxtra`, or under your `XDG_*` folders. Delete them to remove those too.
If you added MCP servers, the key of their credentials stays in your OS keychain as `ctxtra` /
`mcp-credentials` until you delete it there.

## Let your agent help

ctxtra comes with a skill that teaches agents its commands, how to change the config safely, and the
risks of source repositories that other people push to. `ctxtra setup` prints the command that installs it:

```bash
ctxtra skill show ctxtra      # the skill's files, exactly as the agents get them
ctxtra skill install ctxtra   # enables it for every session
```

The command adds the name to `system-skills` in your config. Remove the name from that list to disable it, or
press `space` on the skill in the app's Settings screen.
Once the skill is enabled, you can ask any agent "add my instructions to every session in my work
repositories". The skill tells the agent to ask you before every change, and never to trust a repository or
accept a new commit for you. Before setup, you can paste the output of `ctxtra skill show ctxtra` into an
agent to start.

When your agents already have instruction files of their own, `ctxtra import native` moves them into ctxtra, so
that all your agents get them; setup names it while no binding adds instructions. The first word after `import`
says where things come from. `ctxtra import` alone lists these words and changes nothing. `ctxtra import npx`
and `ctxtra import gh` add a skill from a pasted install line (see
[Import a skill from an install line](#import-a-skill-from-an-install-line)), and `ctxtra import plugin` the
skills of an agent plugin (see [Import a plugin's skills](#import-a-plugins-skills)).

`import native` takes the files of the agents that are set up: the ones each agent reads at user level, checked
against each agent by the e2e tests:

| Agent | Files |
|---|---|
| Claude Code | `~/.claude/CLAUDE.md`, `~/.claude/rules/**/*.md` |
| Codex | `~/.codex/AGENTS.override.md`, `~/.codex/AGENTS.md` |
| Pi | the first of `~/.pi/agent/AGENTS.override.md`, `AGENTS.md`, `AGENTS.MD`, `CLAUDE.md`, `CLAUDE.MD` that exists; `APPEND_SYSTEM.md` |
| OpenCode | `~/.config/opencode/AGENTS.md` |
| Copilot | `~/.copilot/copilot-instructions.md`, `~/.copilot/instructions/**/*.instructions.md` |
| Antigravity | `~/.gemini/AGENTS.md`, `~/.gemini/GEMINI.md`, `~/.gemini/config/GEMINI.md` |
| Muse | `~/.config/muse/AGENTS.md` |
| DSH | `$DSH_HOME/AGENTS.md` |

Files that replace an agent's own system prompt or persona (Pi's `SYSTEM.md`, Hermes's `SOUL.md`) and files the
agent writes itself (Hermes's `memories/`) stay where they are. `ctxtra import native` copies the files to
`~/.local/state/ctxtra/backups/import-<time>-<n>/<agent>/` and lists them. `ctxtra import native --start claude-code`
then starts that agent in `~/.local/state/ctxtra/import`, in your terminal, with a prompt that lists the files and
the backup. Every agent above except DSH, whose app is a web page, can be started, and so can Hermes. The agent follows the skill
(install it first): it merges rules that repeat, asks about rules that fit only one agent, shows you the new
file, and binds it. Then it recommends removing the moved rules from the old files, so that your agents don't
get two copies that drift apart, and does it only if you agree. It asks before each change, as usual. Without
an agent to start, import prints the prompt for you to give an agent. It starts the agent with its normal
permissions and never with flags that skip them. When you ask an agent to import your instructions, the skill
runs `ctxtra import native` and does the rest itself.

The skill is part of the binary: each version has a fixed text, which `ctxtra skill show ctxtra` shows. When you upgrade
ctxtra, the hook of the next session writes the new version to `~/.local/share/ctxtra/skills/ctxtra`, and the same for
ctxtra's other skills that you installed. Antigravity asks before it reads the skill there (see [Limits](#limits)).

## Configure

ctxtra reads one config: `~/.config/ctxtra/config.yaml`, or `$XDG_CONFIG_HOME/ctxtra/config.yaml` when
the variable is absolute. Its accepted commits are in `ctxtra.lock` next to the config's real file. Only
ctxtra writes the lock: keep it with the config, for example in your dotfiles.
There is no `--config` flag or `CTXTRA_CONFIG` override, and bindings cannot be included from other files.

On Linux and macOS, accepted source content and installed skills live in `~/.local/share/ctxtra`, state
and backups in `~/.local/state/ctxtra`, and git clones in `~/.cache/ctxtra`. Absolute `XDG_DATA_HOME`,
`XDG_STATE_HOME` and `XDG_CACHE_HOME` values replace those parent folders. Relative or empty values use the
defaults. `ctxtra doctor` shows all four folders. Clearing the cache leaves session content available.
Deleting the state folder forgets your profile selection, trusted folders, server approvals and sign-ins;
the session message names what needs you, and the app fixes it.
Codex passes these variables to its MCP proxy; Muse records their values during setup.

Start with your own files:

```yaml
schema: ctxtra/config/v1
bindings:
  - name: me
    instructions: [~/agent-context/me.md]
  - name: work
    location:
      repos: ['github.com/acme/**']
    instructions: [~/agent-context/work.md]
    skill-dirs: [~/agent-context/skills/deploy]
```

No location means every session. `location.dirs` selects folders; `location.repos` selects repositories
in any clone or worktree. Either can match when both are present. To select parts of a repository, use
`repos: [{repo: github.com/acme/mono, subdirs: ['services/billing/**']}]`.
Quoted `!` entries exclude places from their own list. `~/work/**` includes `~/work` itself.
Names of bindings, sources, collections, repo sets and profiles are 1 to 64 letters, digits, `.`, `_` and `-`,
starting with a letter or a digit; case counts.

The command for the work binding is:

```bash
ctxtra binding add work --repo 'github.com/acme/**' --instruction ~/agent-context/work.md --skill-dir ~/agent-context/skills/deploy
```

Each key has a flag: `--dir`, `--repo`, `--repo-set`, `--profile`, `--agent`, `--collection`, `--instruction`,
`--skill`, `--skill-dir` and `--mcp-server`, each repeatable. Quote values that start with `!` and patterns, or the shell reads
them: `--profile '!oncall'`. For one part of a monorepo, add `--subdir 'services/billing/**'` to a single
`--repo`. For any other shape, give the binding in YAML, without its name:

```bash
ctxtra binding add obs --file obs.yaml        # or --file - to read stdin
ctxtra binding add obs --replace --file obs.yaml
```

`--replace` changes the binding in its place, or adds it if it isn't there, so a script can run the line
again. A new binding goes last; `--before NAME` or `--after NAME` puts it elsewhere, since bindings apply in
order.

The command keeps existing comments and writes only when the binding works. It shows the binding as written,
where it applies, and the files, skills and servers a session there gets. `--dry-run` shows the same without
writing. The same binding again changes nothing; a different binding with that name is an error.
`ctxtra binding list` lists bindings and `ctxtra binding remove NAME` removes one.
`ctxtra binding rename NAME NEW-NAME` renames one; the rest of the config stays as written.

### Your live folder

Files in repositories with remotes are refused until you trust them for live reading:

```bash
ctxtra source add --dir ~/dev/dotfiles
ctxtra source trust dotfiles
ctxtra binding add personal --instruction dotfiles:agents/me.md --skill-dir 'dotfiles:skills/*'
```

This accepts whatever is in that folder, including other people's changes pulled into it.
With no remotes, a dir source needs no trust step. If its remotes change later, ctxtra stops reading it
until you trust it again. Files outside git and in repositories without remotes need no source.
The session message names the source, the app trusts it again, and `doctor` and `context explain` give the command.
When a folder gets its first remote, the two commands also show how to add a repo source for reviewed commits.
`ctxtra source trust dotfiles --dry-run` explains the decision without recording trust.
A symlink is followed only when every link and its destination pass the same trust check.
Trust records include fetch and push URLs. Files are read and shown by the destination path that passed the check.
A dir source's path can lead through a symlink in another repository with remotes only when that folder is a
trusted dir source too. Otherwise name the folder the link leads to.
Live patterns can follow links to your own files and folders. Repo sources follow relative links to
files and folders within the accepted commit, or within its selected `subdir`.
Absolute, broken, looping, and escaping links are left out. If an entry matches an omitted link,
ctxtra names the source and path in an error. Other matching files still load.
Download, source validation, and update review use the same rules. When a used link reaches different
text, update review shows that text and its warnings.

### Reviewed source content

For a repository other people push to, add it as a repo source and bind its files explicitly:

```bash
ctxtra source add --repo git@github.com:acme/team-ctx.git
ctxtra binding add billing --repo github.com/acme/billing --instruction team-ctx:services-overview.md --skill team-ctx:deploy
ctxtra source update --dry-run team-ctx
ctxtra source update team-ctx
```

A team's README can give the same two lines to everyone, whatever each person names the source:

```bash
ctxtra source add --repo git@github.com:acme/iam-ctx.git
ctxtra binding add iam-work --source git@github.com:acme/iam-ctx.git --repo-set services --collection essentials
```

`--source` takes a source name or its repository's address, in any form (`https://github.com/acme/iam-ctx`
works too), and makes `--collection`, `--repo-set`, `--mcp-server`, `--instruction` and `--skill` refer to that
source. For one folder of a shared repository, write `URL//teams/obs`. `binding add` shows content warnings
for the source's files that it binds for the first time. A source without a README still tells you how to
bind it: `source add` lists its collections and repo sets, and prints a `binding add` line that uses them.

Read the repository before adding it: its first commit is accepted without review.
Later commits reach sessions only after you review and accept them, in [the app](#the-app) or with
`ctxtra source update` in your terminal.
`--dry-run` shows the review without accepting or dismissing it, and writes only to ctxtra's cache. Accepting covers every file in the commit,
also files shown only by name. The warnings help you read; they do not prove the text is safe.
Accepting takes the commit you reviewed, even when a newer one was pushed meanwhile. It fails when the config or
the source's entry in `ctxtra.lock` changed while you read the review: run `source update` again. Answering no dismisses nothing
when a check found a newer commit meanwhile.

`SOURCE:PATH` always means content from that source. An absolute, `~` or relative disk path stays a disk
path; it does not map to the reviewed copy. Use `./draft:notes.md` for a disk filename with a colon.
Relative config paths start at the config's real folder, after symlinks.

You can also review commits of a local clone:

```bash
ctxtra source add --repo ~/dev/team-ctx --name preview
ctxtra binding add preview --instruction preview:services-overview.md
```

This follows the clone's checked-out named branch when added. It reads accepted commits, never dirty files
or the branch's upstream. Use `--branch NAME` to choose another branch, or when HEAD is detached.

A source can follow a tag or stay at one commit instead of a branch:

```bash
ctxtra source add --repo https://github.com/acme/observability-ctx.git --tag v1.4.0
ctxtra source add --repo git@github.com:acme/security-guidelines.git --rev 9f8e7d6
```

With a tag, you hear when someone moves it, and `source update` shows the change for review. With `--rev`,
nothing is new until you edit `rev` in the config; `source add` writes the commit's full ID.

When teams share one repository, one folder per team, add only your team's folder:

```bash
ctxtra source add --repo git@github.com:acme/agent-context.git --subdir teams/billing
ctxtra binding add billing --skill-dir 'agent-context-billing:skills/*'
```

The folder is the source's top: `agent-context-billing:skills/*` means `teams/billing/skills/*`, and its
manifest is `teams/billing/ctxtra-source.yaml`. Commits that change only other teams' folders are nothing
new for you. Changing `subdir` or `repo` later makes it a new source, which `source update` reviews from
nothing. Changing `branch`, `tag` or `rev` is reviewed as a change from the accepted commit.

On another machine, copy both the config and its lock, then run:

```bash
ctxtra source download
```

It downloads exactly the accepted commits and leaves the lock unchanged. Run it too after you delete
`~/.local/share/ctxtra`; deleting `~/.cache/ctxtra` changes nothing for sessions. Missing local source folders
are listed as not on this machine, without an error. A source without a matching lock entry is inactive;
review and accept a version in the app, or with `ctxtra source update NAME`.

Sessions check repo sources for new commits, or a moved tag, at most once an hour in the background. The
app and `ctxtra doctor` in a terminal start the same check.
Checks never accept them. Remote checks use your git credentials; keys needing a touch or approval can ask for it.
Use `--check-updates=false` when adding such a source, or set `check-updates: false` on it later.
`ctxtra check-updates` checks now. `ctxtra source list` and `ctxtra source show NAME` show source state.

### Remove a source

```bash
ctxtra source remove team-ctx --dry-run
ctxtra source remove team-ctx
```

`source remove` removes the source, its lock entry and every part of the config that names it:

- binding and collection entries from the source, such as `team-ctx:go/*.md`, also `!` entries and repo sets
  in `location`;
- the config's skills whose folder is in the source, MCP servers that use one of its servers, and the
  entries that name them;
- a binding or collection left with nothing, and a binding whose location had only the source's repo sets:
  it applied only there. A binding that also has `dirs` keeps them and still applies in those folders.

It prints each part and entry it removes, and `--dry-run` prints them and changes nothing. A `!` entry left
with nothing to leave out goes too. Patterns over names, such as `skills: ['team-*']`, stay as written.
Credentials of the source's MCP servers stay until you run the `ctxtra mcp remove` line it prints.

If you delete or rename a source in the config by hand, the bindings that name it load nothing from it. A
source you add later under that name would be loaded again. Each such entry is an error, and `ctxtra doctor`
prints a note that names the bindings and other parts that use the name. To remove them, run
`ctxtra source remove NAME --dry-run`, then without `--dry-run`. For a renamed source, change the entries to the
new name instead.

### Skills by name

A binding names a source's skills in `skills`, as `SOURCE:NAME`, and folders in `skill-dirs`. You don't need
to know where a skill lives: ctxtra finds a source's skills as `npx skills add` does, so a name is the one
skills.sh shows. Vercel's `vercel-react-best-practices` lives in `skills/react-best-practices`:

```bash
ctxtra source add --repo https://github.com/vercel-labs/agent-skills.git --name vercel
ctxtra source skills vercel          # names and folders, offline
ctxtra binding add react --skill vercel:vercel-react-best-practices
```

```yaml
bindings:
  - name: react
    skills: ['vercel:vercel-react-best-practices', 'team:*', '!team:legacy']
    skill-dirs: ['~/agent-context/skills', 'team:tools/**']
```

- A name has no `/`: `--skill team:skills/deploy` is refused and says to use `--skill-dir`.
- A pattern over names, such as `team:*`, adds the skills in name order. `!` entries in either key leave out
  what both keys add, and what the binding's collections add.
- A `skill-dirs` folder with a `SKILL.md` is one skill. A folder without one adds each skill folder directly
  in it. A pattern such as `team:tools/**` finds skill folders at any depth.
- Of two skills with one name, the first in the search order takes it. Internal skills, installed copies, and
  skills that the search finds only by looking through the whole repository take no name. `source skills`
  lists each skill that takes no name as a notice that says why, or as a warning when something is wrong with
  it. Bind those by folder with `skill-dirs`.
- A name that an update renames or removes is an error in the update's review, in `doctor` and in sessions,
  with close names. ctxtra never edits your config. A skill that moves and keeps its name keeps working.
- A repo source's names come from a skill map stored with its accepted commit. After upgrading ctxtra, run
  `ctxtra source download` once to write the maps of the commits you have.

Your config can name its own skills, and a source's manifest can declare its skills instead of being searched:

```yaml
skills:
  deploy: ~/work/tools/deploy       # a folder with a SKILL.md, on disk or as SOURCE:PATH
bindings:
  - {name: me, skills: [deploy]}
```

### Import a skill from an install line

Skill sites show a line such as `npx skills add vercel-labs/agent-skills --skill frontend-design`. Paste it
after `ctxtra import`:

```bash
ctxtra import npx skills add vercel-labs/agent-skills --skill frontend-design
```

ctxtra reads the line as data and runs nothing in it: it fetches the repository with git. It finds the skills as
`npx skills add` would and shows the plan: the repository, the commit, the source it adds or reuses, each skill
with its files, and warnings. Then it asks where the skills apply: this repository (on every clone), this folder,
everywhere, the active profile when exactly one is, or nowhere yet. It adds the repository as a source and the
skills in a new binding, and lists the source's other skills. Without a skill on the line, it lists the skills to
pick from, or takes the only one.

- The source follows the repository's default branch, as `npx` installs from it. `#REF` and a web address's
  `/tree/REF/` name a branch or a tag; `OWNER/REPO@v1.2.3` names a tag, and `@` with a full commit ID pins it.
- The source's name is `OWNER-REPO`, with the host in front off github.com and the branch, tag or short commit
  after it when the line names one. When it is taken, the import fails; choose another with `--name`.
- An import of a repository and version that a source already follows reuses that source and plans with its
  accepted commit. A skill that commit doesn't have is refused: review the source's new commits with
  `ctxtra source update` first. When a binding for a place already has the selected skills, the plan names it
  and says the skills are already added. This also works when the binding selects them with `SOURCE:*` or by
  folder. Applying that choice for a reused source changes nothing in the config.
- Each import writes a new binding, named after the source, such as `vercel-labs-agent-skills-k3x9q2`. An
  import for everywhere adds to the source's binding for everywhere while it holds only that source's skills.
- `--skill` (several names, patterns, `'*'`) and `--all` choose skills. `--all` or `'*'` without a path binds
  `SOURCE:*`, so the source's new skills come with its reviewed updates. With a path, it binds the folder's
  skills as a pattern, such as `SOURCE:PATH/skills/*`, when that gives exactly the skills found. `-g`, `-a`, `-y`,
  `--copy` and `-q` say where or how `npx` would install, and are dropped. Other flags, such as `--list`, are
  refused.
- Sources: `OWNER/REPO`, `OWNER/REPO/PATH`, `github:` and `gitlab:` prefixes, GitHub and GitLab web addresses,
  and git addresses. A folder on this machine is refused: add it with `ctxtra source add --dir`. When a GitHub
  repository needs credentials over https and ssh works, the source uses the ssh address.
- ctxtra's options go before `npx`: `--dry-run` shows the plan with every file and changes nothing but a saved
  plan; `--bind repo|dir|everywhere|profile|none` answers the where question, and ctxtra still asks yes or no.
- Lines for `bunx`, `pnpm` and `yarn` are refused. The same line with `npx` works.

GitHub's docs and some READMEs show a `gh skill install` line instead. Paste it the same way:

```bash
ctxtra import gh skill install github/awesome-copilot git-commit
```

It works as for `npx`, with gh's rules:

- gh finds skills by their paths, such as `skills/NAME`, `skills/AUTHOR/NAME` or `PREFIX/skills/NAME`, and
  names them by their folders. The skill argument is a folder's name, `AUTHOR/NAME`, or a path in the
  repository. ctxtra finds the folder as gh does, and binds the skill by the name sessions know it by, the
  one in its `SKILL.md`. Without a skill, ctxtra lists what gh finds, as you can put it on the line.
- The source follows the default branch. gh itself installs the newest release when the repository has one:
  the plan says so. A pin, `NAME@VERSION` or `--pin VERSION`, is a branch, a tag or a commit, as gh reads it.
  A tag stays a tag; a branch or a commit becomes that commit, since gh keeps a pinned skill where it is.
- `--all` takes the skills gh finds, by their folders. Like gh, it refuses two skills whose folders share a name.
- `--agent`, `--scope`, `--dir` and `-f` say where or how gh would install, and are dropped. Other flags, such as
  `--allow-hidden-dirs`, are refused. Repositories off github.com are refused.
- An `npx` line and a `gh` line for one repository, both without a version, share one source.

An agent has no terminal to answer in, so without one an import writes nothing but a plan. Ask your agent to add
the line, and it does it in two steps. `ctxtra import --dry-run --json npx skills add …` (or `gh skill install …`) saves the plan for a day and
prints its ID, without any text of the skills. The agent shows you the plan and asks where the skills apply. After
you answer, it runs `ctxtra import --plan ID --bind PLACE` in the same folder. That writes exactly the plan you saw:
the same commit, even when the branch has moved on since, and the same source, binding and place. When the config,
the lock or the folder no longer give what the plan says, it fails, writes nothing, and names the `--dry-run` line
to plan again. Plans are in `~/.cache/ctxtra/plans`, and only you can read them.

### Import a plugin's skills

Agent plugins are listed in marketplaces: a catalog file in a git repository. Plugin guides show lines for one
agent, such as `/plugin marketplace add acme/agent-plugins` and `/plugin install deploy@acme-tools`. ctxtra has
one line for every agent: the plugin's name, `@`, and the repository from the `marketplace add` line.

```bash
ctxtra import plugin deploy@acme/agent-plugins --all
```

ctxtra reads the catalog once, with git, to find the plugin's repository, folder and commit. The plugin's
repository becomes an ordinary source, as for an install line, and its updates come through `ctxtra source update`.
ctxtra never reads the catalog again for it. The plan shows the plugin, the catalog file it used, and each skill
with its files, then asks where the skills apply.

- ctxtra adds only the plugin's skills: the folders in its `skills/`, and the ones its `plugin.json` or the
  catalog lists. The plan names what it doesn't add, such as commands, hooks and MCP servers. A plugin without
  skills is refused.
- `--skill NAME` picks a skill, and can repeat. When two of the plugin's skills share a name, pick one by its
  folder's name, or by its folder in the repository, such as `--skill plugins/deploy/extra/review`; the listing
  shows what picks each one. `--all` takes all of the plugin's skills, not every skill in its repository.
  Without either, ctxtra lists the plugin's skills to pick from, or takes the only one.
- The source starts at the commit the catalog pins, which the catalog's curator checked, and follows the
  repository's default branch, or the branch the catalog names. Sessions say that the branch has new commits,
  and the next `ctxtra source update` reviews the commits after the pin. A plugin in the catalog's own repository starts at the catalog's commit.
- When a source already follows that repository and branch, the import reuses it, at the commit you accepted.
- Add `#REF` to read the catalog at a branch or tag. GitHub's Copilot catalog keeps its built plugins in a branch:
  `ctxtra import plugin NAME@github/awesome-copilot#marketplace`.
- ctxtra reads `.claude-plugin/marketplace.json`, then `.agents/plugins/marketplace.json`, then
  `.github/plugin/marketplace.json`, and takes the first that lists the plugin. It follows the catalog's renames.
  Only catalogs in a git repository work: not a URL of a `marketplace.json`, and not entries that come from npm.
- ctxtra's options can go anywhere: `ctxtra import plugin deploy@acme/agent-plugins --skill deploy --dry-run`.
  Agents plan and apply as for an install line.

Translate a guide's lines like this:

| The guide says | Run |
|---|---|
| `/plugin marketplace add SRC`, then `/plugin install P@M` (Claude Code) | `ctxtra import plugin P@SRC` |
| `claude plugin marketplace add SRC`, then `claude plugin install P@M` | `ctxtra import plugin P@SRC` |
| `claude plugin install P --marketplace SRC` | `ctxtra import plugin P@SRC` |
| `/plugin install P@claude-plugins-official` | `ctxtra import plugin P@anthropics/claude-plugins-official` |
| `codex plugin marketplace add SRC --ref R`, then the plugin `P` | `ctxtra import plugin 'P@SRC#R'` |
| `copilot plugin marketplace add SRC`, then `copilot plugin install P@M` | `ctxtra import plugin P@SRC` |
| `copilot plugin install P@awesome-copilot` | `ctxtra import plugin 'P@github/awesome-copilot#marketplace'` |
| `copilot plugin install OWNER/REPO:PATH` (no catalog) | `ctxtra import npx skills add https://github.com/OWNER/REPO/tree/BRANCH/PATH` |

### Collections

A source can name sets of its files, skills and servers in its `ctxtra-source.yaml`. Bind a set by its name,
and the source can move its files without breaking your config:

```yaml
bindings:
  - name: iam
    collections: ['iam-team:essentials']
    instructions: ['!iam-team:docs/testing.md']   # leave one file of the set out
```

Your config can have its own `collections` too, for one set in several places:

```bash
ctxtra collection add go-kit --instruction ~/agent-context/go.md --skill-dir ~/agent-context/skills/go
ctxtra collection list --json
ctxtra collection remove go-kit
```

```yaml
collections:
  go-kit:
    instructions: [go-notes.md, 'go-style:go/*.md']
bindings:
  - {name: go, location: {dirs: ['~/dev/**']}, collections: [go-kit]}
  - {name: go-work, location: {repos: ['github.com/acme/**']}, collections: [go-kit]}
```

A collection's own entries come after the collections it nests. `context explain` shows what a binding's
collections added and what its `!` entries left out. `source update` tells you when a commit removes a
collection you use, or adds servers, skills or files to it.

### Repo sets

A team can list the repositories it works in, as a repo set in its `ctxtra-source.yaml`. Link a binding
to the set, and it follows the list: when the team adds a repository, your sessions there get the binding
after you accept the commit.

```yaml
bindings:
  - name: iam-repos
    location:
      repo-sets: ['iam-team:services']
      repos: [github.com/me/iam-playground, '!github.com/acme/iam-legacy']   # add one of mine, leave one of theirs out
    collections: ['iam-team:base']
```

Your config can have its own `repo-sets`, bound by its bare name. A `!` entry leaves out every repository
of a set:

```bash
ctxtra repo-set add clients --repo 'github.com/acme/client-*' --repo '!github.com/acme/client-demo'
ctxtra repo-set add billing --repo github.com/acme/mono --subdir 'services/billing/**'
ctxtra repo-set list --json
```

For either collections or repo sets, `add NAME --file entry.yaml` reads one entry in YAML, without its
name; `--file -` reads stdin. Entry flags cannot be combined with `--file`. `--replace` changes an
entry in its place, or adds it when missing. The same entry again changes nothing. Add and remove
accept `--dry-run`. Relative file and skill flags start at the current folder; paths in YAML start
at the config's real folder. Quote exclusions and patterns.

```yaml
repo-sets:
  clients: [github.com/acme/client-*]
bindings:
  - {name: tracker, location: {repo-sets: ['!clients']}, mcp-servers: [linear]}
```

If ctxtra can't read an excluded set, for example on a new machine before `ctxtra source download`, it
leaves out the binding, so it never reaches the repositories you excluded. `context explain` shows which
set and which of its entries matched. `source update` shows what a commit changes in a set you use, tells
you when it removes one, and warns about an entry such as `github.com/**`, which matches every repository on
the host.

### Program settings

```bash
ctxtra config set check-releases false
ctxtra config set max-ctx-chars 40000
ctxtra config set session-message.max-skills 0
ctxtra config unset session-message.max-skills
```

Only `check-releases`, `max-ctx-chars`, `session-message.max-skills` and
`session-message.max-instructions` can be set. Counts are whole numbers of 0 or more.
`unset` restores the default. `ctxtra help config` still shows the config format.
Counts use decimal values, including when written with leading zeros.
Every list command accepts `--json`. Exit codes are 0 for success, 1 for a mistake or refused change,
and 2 for bad flags or arguments.

### Profiles and agents

A binding can have `agents: [claude-code, codex]`, with or without location. Every condition present must
hold. `agents: ['!cursor']` means every agent except Cursor. Preview with
`ctxtra context explain DIR --agent codex`; without an agent argument, agent-specific bindings do not apply.

`profiles` is another condition, with case-sensitive names. A binding with `profiles: [iam]` applies only
while `iam` is active:

```yaml
bindings:
  - name: iam-work
    profiles: [iam]
    instructions: [~/agent-context/iam.md]
```

The same from the command line: `ctxtra binding add iam-work --profile iam --instruction ~/agent-context/iam.md`.

Choose the profiles for one launch with `CTXTRA_PROFILES`:

```bash
CTXTRA_PROFILES=iam claude            # iam
CTXTRA_PROFILES=iam,oncall codex      # several profiles
CTXTRA_PROFILES= claude               # none, whatever is stored
ctxtra context explain --profile iam  # preview, without switching
```

Without the variable, a session uses the selection stored on this machine, in
`~/.local/state/ctxtra/profiles.json`. Choose it with these commands; they don't change the config:

```bash
ctxtra profile set iam oncall        # replace the selection
ctxtra profile list                  # names, active selection and bindings
ctxtra profile clear                 # no stored profile
```

`set` accepts only names the bindings use, including names after `!`. Invalid or unknown names leave the
selection unchanged. `set` and `clear` refuse to overwrite a selection file they can't read. The session message
names the active profiles and where they came from. A name that no binding uses is reported as a likely typo.

A session keeps its profiles until it ends or you run `/clear`, even when you switch in another terminal.
Claude Code, Codex, Copilot, Muse, OpenCode, Hermes and DSH can keep the parent's profiles for subagents.
Run `ctxtra setup` again for OpenCode, Hermes and DSH to update their plugins. `doctor` reports an older
plugin that can't forward session IDs, with the setup command to fix it. Muse needs its native parent
ID; without it, a subagent uses the current selection. Antigravity gives no parent ID, so its subagents
use the current selection. Cursor, Pi and Devin also use it at every hook event.
OpenCode's `/clear` makes a new session ID and takes the current profiles.
The profiles can also differ from what you expect here:

- An agent started from another terminal (for example by Orca, Rex or Herdr) uses the stored selection
  unless started with `CTXTRA_PROFILES`.
- The MCP proxy uses the profiles of when it started: on resume they can be newer than the instructions',
  and after `/clear` it keeps the old servers until the session restarts.
- Muse, and IDE agents started from the Dock, don't pass your shell's variables to hooks: they see only the
  stored selection.
- Some agents keep the hook's text in their history and don't run the hook again on resume or compaction.
  Copilot can lose that text at compaction. Hermes's default in-place compaction keeps the session;
  its rotation mode has not been verified.

Codex passes `CTXTRA_PROFILES` to its MCP proxy, also when empty. After upgrading, run
`ctxtra setup --agent codex` again to update an older allow-list; `doctor` reports a missing variable.
Muse's proxy uses the stored selection, like its hooks.

Full rules: [spec.md](spec.md). Step-by-step cases: [scenarios.md](scenarios.md).

## Check

```bash
ctxtra context files [DIR]     # files and skills a session in DIR gets; errors on stderr
ctxtra context show [DIR]      # the exact text the agent gets
ctxtra context explain [DIR]   # every binding: matched or not, and why
ctxtra doctor [DIR]            # config errors, setup state, Codex trust, recent hook runs
```

They exit with 1 when a session wouldn't get everything it should, and take `--json` (except
`context show`). `doctor` checks every binding, also those that don't match DIR. It checks a session once for
each agent you set up, and each error names its agents, such as `(codex)`. `ctxtra help` lists every command; `ctxtra help COMMAND` shows one.

If you maintain a source, `ctxtra source validate DIR` checks `DIR/ctxtra-source.yaml` without reading
your config, trust records or credentials and without network access. It validates YAML, keys, names,
MCP definitions and the files that collections name, as sessions would read them from a commit. A skill the
manifest declares that can't be used is an error; a skill the search finds that a session would refuse, or
whose name can't be used, is a warning. It exits 1 on errors and supports `--json`, so CI can run it.
Sources need no manifest when users bind files directly by path.


Every hook run is logged to `~/.local/state/ctxtra/log.jsonl`. Past 1 MiB, the log moves to `log.jsonl.1`, replacing the
older one; `doctor` reads both. The hook never blocks a session: on any error it adds nothing and logs the
error.

## The app

Run `ctxtra` with no command in a terminal to open a full-screen app. It shows ctxtra's state in one place: a menu
on the left, and the folder you started it in, its repository, the active profiles and the version at the top.
When the last release check found a newer release, an arrow and the release follow the version.
The app opens Sources. The menu lists Sources, Bindings, Context, MCP servers and Browse, then Settings, Doctor
and About. Purple cursor bars blink in the menu or main screen while that pane has the keyboard.
With `NO_COLOR`, they stay still.

**Get started** opens instead while no agent is set up, and is first in the menu until you quit the app. It
lists the agents found on this machine and ctxtra's skills, each checked. Press `space` to uncheck one, and
`enter` to set up the checked agents and enable the checked skills. Each row then shows whether it worked,
with the error when it didn't. Change agents and skills later in Settings. Get started doesn't
move the agents' own instruction files into ctxtra; `ctxtra onboard` also does that.

The menu counts what needs you on each screen: updates and sources to review on Sources, servers to approve
or sign in to on MCP servers, agents found since the last setup on Settings, and problems on Doctor. About
has an arrow when a newer release is out.

**Settings** lists the program settings that `ctxtra config set` changes, then ctxtra's own skills. A value
marked "(default)" is the default. The line at the bottom describes the selected row. `enter`
changes the selected setting: it turns `check-releases` on or off, and opens a field for a count. The app
writes the value as `ctxtra config set` does. A value the command refuses shows its error and changes
nothing. `u` removes a setting from the config, so its default applies.

The skills are `ctxtra` and `ctxtra-follow`. Each row says whether `system-skills` enables the skill and
whether its files are missing. `space` on a disabled skill enables it, as `ctxtra skill install NAME` does.
`space` on an enabled skill removes its name from `system-skills` in the config and leaves the rest of the
file as written; the skill's files stay. When an enabled skill's files are missing, `space` installs them.
`v` shows the skill as `ctxtra skill show NAME` prints it. Enabled skills apply to every session.

Agents, the second part of Settings, lists the agents found on this machine, with their setup, their MCP
entry and a note. Press `enter` on an agent to set it up, or to repair its setup, as
`ctxtra setup --agent NAME` does. The note of a setup that needs repair says what is wrong. There is no
dialog: the row shows the result. Codex then asks you to trust the hooks once, in Codex. An agent marked
`plugin off` needs a step only you can take: the note gives the Hermes command that enables ctxtra's plugin.

**Doctor** lists the problems, errors first: the errors and warnings that `ctxtra doctor` finds for the
folder you started the app in, and hook runs that failed. Notices, such as two skills with the same name,
aren't problems: Doctor lists one only when the app can fix it. A failed hook run shows when it was the latest run of that agent in that
folder; runs that worked aren't listed. A failed run whose errors doctor already reports isn't listed again.
Problems that another screen counts, such as a source to trust or a server to approve, are on that screen.
Updates of sources aren't problems either: they are on Sources, with their review. Below the list is the
selected problem in full, with the agents it affects. When nothing is wrong, Doctor says so.
When the problem or a fix's output doesn't fit, the screen cuts it and the fix's outcome stays in view;
`e` shows all of it.

Press `enter` on a problem to fix it. The app runs fixes that need no decision itself, one at a time, and
shows what they said: `set up NAME` and `set up agents` set up agents as `ctxtra setup` does, `download`
downloads accepted commits, `enable skill` enables a skill, and `clear profiles` clears the stored profiles.
`trust` is a decision: it opens the trust dialog on Sources. An approval or a sign-in opens the server on MCP
servers. The app shows messages without the CLI commands that fix them.

**About** shows the version, ctxtra's website and its GitHub repository. Press `w` to open the website and
`g` to open the repository in your browser. When the last release check found a newer release, About shows
it with the start of its notes; `r` shows all of them. For the install script, press `u` to update: the app
runs the same update as `ctxtra update`, shows its progress, and says when it's done. When its error doesn't fit,
`e` shows all of it. The new version runs
the next time ctxtra starts. For a package manager such as Homebrew, About shows the command that upgrades
ctxtra. Press `y` to copy it: the app sends it to the clipboard through the terminal, and the command stays
on screen for terminals that don't support that. When ctxtra can't tell how it was installed, upgrade it the
way you installed it.

Press `s` on About to star ctxtra on GitHub. When `gh` is installed and signed in to github.com, ctxtra asks
GitHub through `gh` whether you starred ctxtra and stars it when you haven't. It never reads or shows your token.
Otherwise it opens github.com/ctxtra/ctxtra in your browser, and sends nothing. When ctxtra has recorded your
star, About doesn't show the star. Once each time the app starts, it also checks for an existing star through
signed-in `gh` in the background and records one it finds; quitting waits for that record, not for the check.
Press `f` to send feedback: it opens a new GitHub issue in your browser with only the ctxtra version and the
OS filled in, such as "ctxtra v0.7.1, darwin". No paths, config or names.

After a week of use and 20 hook runs, About asks whether ctxtra is useful to you: `s` stars it, `n` asks
again in 30 days, and `x` never asks again. It doesn't ask on the app's first run, or after you starred ctxtra
through `gh`.

**Context** shows what a new session in the folder gets, as `ctxtra context explain` does: each instruction
file, skill and MCP server, with its source, its binding and, for files and skills, its size in characters. A bar shows the whole text,
file headers included, against `max-ctx-chars`, before anything is left out. Without `max-ctx-chars` it shows the
total and says there is no limit. When the text is over `max-ctx-chars`, or over the agent's own limit, the screen
says which files the session leaves out; the agent's limit is in its own unit, such as bytes for Copilot. It also
shows the session's errors, and sources a binding names that can't be used yet. "Not
here" lists the bindings that don't apply in the folder, with their entries and the condition that fails.
Context opens as the agent of the latest session in the folder (else the first agent set up) with the active
profiles. Press `a` to see it as another agent and `p` to pick other profiles, or none. This is a preview:
it stores nothing. Press `enter` on an instruction or skill to read its file (a skill opens SKILL.md).
The dialog keeps spaces and shows the name, source, binding and full file size in bytes.
`esc` closes it. Previews stop at 256 KiB and show “… cut” when cut.

`ctxtra` prints the help instead, as `ctxtra help` does, when stdin or stdout isn't a terminal (as in an agent's
tool shell), with `--no-input`, or when `TERM` is `dumb`. Agents should run `ctxtra help` for help.

Keys:

| Key | Does |
|---|---|
| `↑` `↓` or `k` `j` | Move in the menu or a list; scroll text by a line |
| `tab` | Move between the menu and the screen |
| `ctrl+d` `ctrl+u` | Scroll text by half a page down or up |
| `g` `G` | Go to the top or the end of the text |
| `enter` | Open |
| `esc` | Go back; close a dialog without deciding |
| `?` | Show every key |
| `ctrl+r` | Read ctxtra's state again |
| `q` | Quit, once what the app is writing is done |
| `ctrl+c` | Quit, also while typing in a field |

These keys work in every dialog that scrolls text. On Context, Bindings and MCP servers the arrows select a
row, and `ctrl+d` `ctrl+u` `g` `G` scroll the text. In Browse's list, `ctrl+d` and `ctrl+u` move the
selection by half a page. On About, `g` opens GitHub.

MCP servers lists every server with where it comes from, its approval, its sign-in and whether a session
in this folder gets it. Below the table are the selected server's states in the words of `ctxtra mcp list`.
`ctxtra mcp status` shows what the last session got. A sign-in is "not known yet" until a session has tried
the server. The menu counts the servers to approve and the ones that need you to sign in again.

| Key | Does |
|---|---|
| `a` | Approve a source's server: the dialog shows its definition and the hosts it adds |
| `l` | Sign in: runs `ctxtra mcp login` in the terminal, then comes back; `ctrl+c` there ends only the sign-in |
| `o` | Sign out, after a dialog that says what it deletes and keeps |
| `v` | Revoke an approval, after a dialog that says what it keeps |

The approve dialog shows what changed since the definition you approved, when ctxtra still has the commit
you accepted before. Otherwise it shows the whole definition and warns about every host. Approving connects
to nothing, and it fails if the definition changed while the dialog was open. Accepting a commit, approving a
server and signing in stay separate decisions.

If you quit while the app sets up an agent, runs a fix or updates ctxtra, it waits for that to finish, so
that the change isn't left half made. After 10 seconds it quits anyway, in case the change is stuck.

### Sources in the app

Sources lists your sources: an icon for the state, the name and the bindings that use it. `●` is an update
to review, `!` needs you, `✕` is a failed fetch or an error, `○` is a source read live or not on this
machine, and `✓` is up to date. When the bindings don't fit, the table shows the first ones and `+N`. The
card under the list shows the selected source: its commit, what its manifest gives, every binding that uses
it, and its state, update or failed check. The menu counts what needs you: an update to
review, a source to review before it is used, a failed fetch, a dir source to trust or trust again, and an
accepted commit that isn't downloaded.

| Key | Does |
|---|---|
| `enter` or `r` | Review the selected repo source: fetch it and open its review |
| `c` | Check now: look for a new commit of the selected source, also with `check-updates: false` |
| `t` | Trust the selected dir source, or trust it again after its remotes changed |
| `D` | Download the accepted commit, as `ctxtra source download NAME` does |
| `s` | List the selected source's skills, as `ctxtra source skills NAME` does |
| `x` | Remove the selected source, as `ctxtra source remove NAME` does |

`c` works for a repo source whose accepted commit matches the config. A source at a `rev` has nothing to
check: it changes only when you edit `rev`. `x` first lists what goes: the source, each entry that goes from
a binding or another part of the config, and each part that goes whole. Nothing changes until you press `x`
again. If the config changed meanwhile, it removes nothing and shows the new list. The app doesn't add
sources: run `ctxtra source add`.

`s` lists each skill's name and description, at the accepted commit or live from a dir source's folder.
Under the list, a notice or warning says why a skill takes no name. `s` works for a source that ctxtra
reads on this machine.

The review shows what `ctxtra source update` shows: the commits, what the commit changes besides files,
the changed files you use with their warnings, and each file's diff with warnings under their lines. Tabs
in a diff are shown as spaces. It takes the whole terminal. On the left is a list: Overview, then the
files. The pane on the right shows the selected item: the commits and what the commit changes for
Overview, or the file's diff. Below 110 columns the pane is under the list. `tab` moves the focus between
the list and the pane; the focused one has a `▸` before its title. `f` lists the changed files that no
binding uses; `ctxtra source update --full NAME` shows them with content warnings.

| Key | Does |
|---|---|
| `tab` | Move the focus between the list and the pane |
| `↑` `↓` or `k` `j` | In the list, select an item; in the pane, scroll it |
| `ctrl+d` `ctrl+u`, `g` `G` | Scroll the pane by half a page; go to its top or end |
| `n` `p` | Show the next or previous file |
| `f` | List the changed files you don't use |
| `a` | Accept the commit |
| `D` | Dismiss the commit: you keep the accepted one |
| `r` | Review again, when the review can't be decided as it is: see below |
| `esc` | Close without deciding; while it fetches, stop the fetch |

Git doesn't ask for passwords or passphrases in the app. When a fetch fails, run
`ctxtra source update --dry-run NAME` in a terminal to see it with its prompts. `a` accepts only a
complete review, and only while the config and the source's lock entry are as the review read them;
otherwise nothing is accepted and `r` reviews again. `D` is there only where `source update` records a
dismissal: for an update of a source with an accepted commit. It dismisses nothing when the lock changed
since the review, or when a check found a newer commit; the app says so. When a file's diff can't be read,
the review can't be accepted or dismissed until `r` reviews it again.

`t` opens a dialog with the folder and the remotes of its repository. Trusting records exactly those.
When they don't all fit, `t` shows the rest first, also after `G` skipped some. When they changed while the dialog was open, nothing is
trusted and the dialog shows the new ones.

### Bindings in the app

Bindings lists the bindings of your config in their order, which is the order of their text in a session.
Each row has an icon, the name, how many files, skills and MCP servers the binding adds, and the sources it
uses. `✕` is a binding that an error leaves out, `!` one with an error or a warning, and `✓` one without
either.

The card under the list shows the selected binding:

- Its errors and warnings, such as an MCP server that another server of the binding hides.
- Raw YAML: the binding as written in the config, with its comments.
- Targets: its folders, repositories, profiles and agents. A repo set shows its entries. `except` marks a
  `!` entry. A binding without conditions applies in every session.
- Context: its files, skills and MCP servers, after collections, patterns and `!` entries, each with its
  source. This is what a session gets where the binding applies, wherever you started the app.

| Key | Does |
|---|---|
| `ctrl+d` `ctrl+u`, `g` `G` | Scroll the card by half a page; go to its top or end |
| `e` | Edit the selected binding in your editor |
| `r` | Rename the selected binding, as `ctxtra binding rename NAME NEW-NAME` does |
| `x` | Remove the selected binding, as `ctxtra binding remove NAME` does |

`e` opens the binding's YAML, without its name, in the editor that `$VISUAL` or `$EDITOR` names, or in `vi`
when neither is set. An editor with its own window must wait until you close the file, such as
`EDITOR="code --wait"`. When you save and close it, the app shows your change. `enter` writes it as you typed
it, with your comments, and `esc` drops it. A binding with a mistake, or one that names a missing file, isn't
written: the app shows the error, and `e` opens your text again. If the binding changed in the config
meanwhile, nothing is written until you check the new change and press `enter` again.

`r` asks for the new name and changes only the name in the config; the rest of the file stays as written.
`x` first shows the binding that goes. Nothing changes until you press `x` again. If the binding changed
meanwhile, it removes nothing and shows it as it is now. The binding's sources and files stay. A binding
whose text the app can't find in the config, such as one in a list written in flow style (`[...]`), can't
be edited, renamed or removed in the app.

### Browse in the app

Browse lists what your sources offer on this machine: their collections, skills, MCP servers, repo sets and
instructions, which are their `.md` files. It reads the accepted commits, or a dir source's folder, and never the network. Each row has
the item's title: a file's first heading, a skill's description or a server's notes. `USED BY` names the
bindings that already add it. The card under the list shows the selected item: the first lines of a file,
a collection as its manifest writes it, the item's type and source, and the bindings that use it.

| Key | Does |
|---|---|
| `/` | Search: type words, then `enter`. Each word must be in the name, the path, the title or the source |
| `esc` | Clear the search |
| `t` | Show one kind: instructions, skills, servers, collections or repo sets |
| `h` | Show or hide the repositories' own files |
| `enter` | Preview a file, a skill's `SKILL.md` or a collection |
| `a` | Add the item to a binding |

The repositories' own files are hidden at first, such as readmes, licenses, changelogs, `AGENTS.md`,
`CLAUDE.md` and the files in `.github`. They describe the repository, not your work.

`a` lists your bindings. Pick one and press `enter`: the app adds the item at the end of the binding's
`instructions`, `skills`, `collections` or `mcp-servers`, and the rest of the config stays as written. A
binding that already adds the item can't be picked. When a `!` entry of the binding would still leave the
item out, nothing changes and the dialog says so. An MCP server must be approved first: `enter` opens its
approval on MCP servers. Repo sets can't be added, as they change where a binding applies. To remove an
item or create a binding, use `ctxtra binding`.

Browse lists at most 1,000 files of each source. For a larger source, the top line says so.

The app reads only local files when it opens and when you move between screens. It uses the network
only when you review, check or download a source, update ctxtra, or star it, and for the star check
through `gh`. It doesn't save its own state: it always opens on the
first screen. It needs a terminal of at least 90×26. It follows the terminal's
light or dark background, and uses no colors when `NO_COLOR` is set. Each dialog shows its own keys at
its bottom.

## Follow the agent to another folder

A session gets what its session folder matches when it starts. When you then ask the agent to also change
something in another repository ("update the client in ../billing too"), your bindings for that repository
don't reach the session. ctxtra has an optional skill for this:

```bash
ctxtra skill install ctxtra-follow
```

The session's text gives the exact command with its agent and profiles, for example
`ctxtra context show DIR --agent claude-code --profile iam --exclude-session SESSION_DIR --part 1`.
With no active profile, it starts with `CTXTRA_PROFILES=` so a later selection doesn't apply.
Before the agent works in a folder outside the session folder, the skill tells it to run that command,
once for each folder: the top of another repository, or a
project folder in a repository with several. That prints only the files and skills the folder adds, not
what the session has already (a file the session has from another folder is listed by name, so the agent
knows it applies here too), and the agent follows them for its work there. Each file's header says which
sessions it is for, such as a repository or folder. A long text comes in outputs of at most 8,000 bytes, each saying how to get
the next, because agents cut long command output.

Unlike session start, this depends on the model: it decides when to use the skill, and it can miss it. The
agent gets only your own bound files, read with the same trust rules as at session start. A binding for a
folder below the one the agent ran the command for doesn't reach it. That includes folders under the
session folder: a binding for `~/dev/mono/billing/**` doesn't reach a session started in `~/dev/mono`.

## Skills as slash commands in Claude Code

`ctxtra setup --agent claude-code` writes a plugin named `ctxtra` to `~/.claude/skills/ctxtra/` (or
`$CLAUDE_CONFIG_DIR/skills/ctxtra/`). Claude Code loads a plugin from that folder as it is: nothing is
installed from a marketplace. When a session starts, the plugin asks ctxtra for the skills bound to the
session folder and adds a command for each. Type `/` to see them; their descriptions end with `(ctxtra)`.

`/deploy staging` gives Claude the skill's `SKILL.md` and starts a turn with your arguments. `$ARGUMENTS` in
the skill is replaced with them; without it, they are added at the end. Claude reads the skill's other files
as it reads any file.

- They are commands, not Claude's own skills. Claude's `Skill` tool can't load them, and Claude doesn't apply
  frontmatter such as `allowed-tools`, `context: fork` or `disable-model-invocation`. Claude still reads a
  skill's `SKILL.md` on its own when a task needs it, as in the other agents.
- Two bound skills with one name both reach the session. The first keeps `/release`, the next gets its source's
  name in front: `/obs-team-release`.
- A command that is already there wins: a built-in, your own skill or command, another plugin's. The bound
  skill with that name then has no command. Names other than letters, digits, `_` and `-` have none either.
- A session has the commands of the skills bound when it started. A skill bound later gets its command in
  the next session; `/clear` doesn't add it. A command reads its `SKILL.md` each time you run it, so a change
  to a skill applies at once.
- `claude -p` gets no commands: there a command that is the whole prompt ends the run. `/deploy staging`
  reaches Claude as text, which then finds the skill in ctxtra's list.
- An organization can stop such plugins (`strictPluginOnlyCustomization`, `strictKnownMarketplaces`). The
  hooks still give Claude the skill list.
- A folder `~/.claude/skills/ctxtra` that ctxtra didn't write, such as a skill of your own with that name, is
  left alone: setup says so, and Claude Code gets no commands.

`ctxtra setup --remove` removes the plugin. After an upgrade that added it, every ctxtra command reminds you
to run `ctxtra setup --agent claude-code` until you do.

## MCP servers

ctxtra gives your sessions MCP servers by folder, like instructions and skills, through one MCP server named
`ctxtra-proxy`. Setup supports Claude Code, Codex, Cursor, OpenCode, Pi, Muse and Antigravity.
Setup adds the proxy even when you have no servers yet. Servers you bind later reach the next session
without another setup. In Codex, a local server with a new `pass-env` variable needs
`ctxtra setup --agent codex` again: Codex passes the proxy only the variables setup listed. The session
message and `doctor` say so.
[spec.md](spec.md#mcp-servers) describes the format and limits.

For a server you declare yourself:

```bash
ctxtra mcp add linear https://mcp.linear.app/mcp --notes 'Choose the work workspace'
ctxtra binding add work-linear --dir '~/work/**' --mcp-server linear
```

Run add in your own terminal. It authorizes in your browser if needed; then start a new matching agent session.
If credentials already exist for the same identity and target, add reuses them without
authorizing again. It reports that reuse. If your definition declares secret names that have no stored value, add
asks for those values only and adds them to the shared credentials. It keeps the stored values and the sign-in.
Servers receive only the secrets their definitions declare. Add rejects `--client-secret` and
`--callback-port` in that case; add the definition without those flags, then use login to change the shared
credentials.
The definition, sign-in, binding and agent setup are separate. Adding another remote server needs its own sign-in
and binding, but no new native agent entry. The model sees each upstream tool and description, with a prefix such
as `linear__`, not a single opaque ctxtra tool.

For fixed remote headers and OAuth scopes, repeat `--header NAME=VALUE` and `--scope SCOPE`:

```bash
ctxtra mcp add internal https://mcp.example.com/mcp --header 'X-Team=core' --scope read --scope write --no-login
```

These values are written to the config. Use `--secret-header NAME` for a header whose value should be
stored encrypted. Quote values that contain spaces, punctuation or start with `!`.

A source declares servers in top-level `ctxtra-source.yaml`, with `schema: ctxtra/source/v1` and an
`mcp-servers` map. Your config selects a source's `linear` server as `work:linear`. Sources do not define
bindings or select other sources' servers.

A server of a repo source needs your approval in your terminal before ctxtra contacts or starts it, also one
without sign-in. Approve it first, then bind it:

```bash
ctxtra mcp approve work:linear   # inspect and consent; connects to nothing
ctxtra mcp login work:linear    # authorize this identity if needed
ctxtra binding add tracker --repo 'github.com/acme/**' --mcp-server work:linear
```

`binding add` refuses a server that isn't approved and gives the approve command. Login offers that separate
approval first if missing. Source-version acceptance, server approval, provider
consent and each agent's tool permissions are different decisions. A no-auth server needs approval, not a browser.
Config and dir-source definitions need no extra approval. Trust only live source content you would run as your own
configuration.

Use `mcp list`, `context explain` and `mcp status` to check selection, sign-in and approval. Tools still use the
short prefix `linear__`. If two identities with that prefix match one folder, the first binding wins and ctxtra
reports the other. It never falls back to the other account if the winner fails or lacks approval. To get both,
give one a new name in your config's `mcp-servers`:

```yaml
mcp-servers:
  jira_iam: {use: 'iam-team:jira'}   # its tools are jira_iam__TOOL
```

The new name applies wherever the server comes from: your bindings, your collections, and a source's collection
that adds it. `jira_iam` and `iam-team:jira` are then one server, served once. Its sign-in and approval stay with
`iam-team:jira`, so a new name needs no new approval. Two names for one server are an error.

Write that alias with:

```bash
ctxtra mcp add jira_iam --use iam-team:jira
```

This contacts no server and changes no sign-in or approval. Use `--dry-run` to preview it. The same
definition or alias added again changes nothing.
An identical collection or alias add succeeds even when its files or source server are no longer
available. Use `ctxtra doctor` to check the current content.

Review source updates carefully: commands, endpoints, inherited environment and targeting can change. Operational
changes need approval again; notes or an unrelated commit do not. Accepting wider targeting can give an already
approved unchanged server to more folders. `mcp revoke REF` withdraws local approval, not credentials or provider
grants. Close affected sessions to stop old connections; live revocation is not guaranteed.

Each agent asks before it runs an MCP tool, as for its own servers. Allowing `ctxtra-proxy` allows every server that
ctxtra binds to that folder, including servers bound later. A rule for a short tool prefix can match different
source identities or accounts in different folders. Check the full identity with `ctxtra mcp status DIR`.
Setup keeps existing native entries for the same provider, so both tool sets can appear:

- Claude Code: allow `mcp__ctxtra-proxy` in `permissions.allow`, or a pattern such as `mcp__ctxtra-proxy__linear_work__*`.
- Codex: add `default_tools_approval_mode = "approve"` to the `[mcp_servers.ctxtra-proxy]` table; setup keeps it.
- Antigravity: an allow rule `mcp(ctxtra-proxy/*)`.

ctxtra keeps the servers' secret values, such as an API token, encrypted in `~/.local/state/ctxtra/mcp`, with the key in
your OS keychain. Without a keychain, for example on a Linux server, the key is a file there, and ctxtra warns
that any process of yours can read the credentials.

For a server that uses OAuth, you sign in once, in your terminal, and every agent uses that sign-in:

```bash
ctxtra mcp login linear_work                # opens your browser
ctxtra mcp login linear_work --no-browser   # over SSH: open the link elsewhere, paste where it ends
ctxtra mcp logout linear_work               # deletes the sign-in on this machine
```

- Sessions never open a browser. When a sign-in expires or the server wants more permissions, a tool call
  says to run `ctxtra mcp login NAME`. A session that started before you signed in gets the tools within a few
  seconds; in Codex, start a new session.
- Two accounts of one provider, such as two Linear workspaces, are two servers with two names. Write in each
  server's notes which account it is. When you sign in to the second one, the provider may pick the account
  your browser is signed in to: use a private window.
- GitHub and Slack don't let ctxtra register itself. Create an OAuth app there with the redirect address
  `http://127.0.0.1:PORT/callback`, and add the server with `--client-id` (with `--client-secret` for Slack) and
  `--callback-port PORT`.
- Retry an interrupted authorization with `login REF`. If add already saved the definition, don't add it again.
  Use a fresh browser link; an old callback cannot complete the new attempt.
- Login can replace an existing sign-in. Cancelling or failing replacement keeps the old credentials, including
  when `--secrets` asks for new values. Start new sessions after switching accounts; login does not reset an agent's
  conversation or a provider's open session. Restart local servers after rotating environment secrets.
- A shorter configured scope list does not revoke old permissions. Provider access and agent tool rules are separate.
- Agent sessions share the sign-in for an identity, origin and target. Add cannot silently replace its
  credentials with another target; explicit login replacement asks first and affects new sessions using that identity.
  To replace after a refused add, declare the intended definition in your config, then run `login REF`.
  If the new endpoint needs neither sign-in nor secret values, login leaves the old credentials alone and reports
  how to delete the old sign-in with `logout REF`.
- `logout` doesn't tell the provider or withdraw connection approval. Remove the grant in the provider's settings
  to end it there. `mcp remove` cannot edit package definitions. Source removal keeps credentials and prints explicit
  cleanup commands. Removing credentials also cancels pending logins for that
  identity, including logins started by another process. A small, secret-free cancellation marker remains locally.
- On another machine, restore source content, approve repo-source servers there, sign in and run setup. Config and source
  copies do not transfer credentials or machine-local approval. Source names and origins are part of the credential binding;
  renaming a source or changing its origin requires a new sign-in, not copied refresh tokens.

What to keep in mind:

- Binding servers to folders prevents mistakes, such as a session using the wrong account. It doesn't
  protect anything from an agent that has a shell: it can use every server of your config.
- Any process of yours can read the stored credentials, as with the agents' own sign-ins.
- `ctxtra mcp show` prints a local server's error output, which can hold secrets; an agent that runs it
  reads it too.
- ctxtra's MCP proxy sees every tool call and its result, and passes them on. Its log has neither, only
  which servers started and how calls failed.
- Without a keychain, a backup of `~/.local/state/ctxtra/mcp` holds the key of your credentials too.
- A server under a certificate you trust yourself can use keys smaller than NIST's minimums. To refuse
  them, run ctxtra with `GODEBUG=fips140=on`: see [Key lengths](spec.md#key-lengths).
- ctxtra will later sign in as an app described by a file on its own domain, which authorization servers
  show you. Until then it registers itself with each authorization server.

When a session lacks a server's tools, `ctxtra mcp status` in that folder says why: the server needs sign-in,
failed, or was too slow for the agent's first tool list. It also shows how long the first tool list took, and
how much of that was ctxtra's own start. The session summary also names servers that need sign-in.

A session's servers are fixed when it starts; their tools can still change. ctxtra waits for slow servers only as long as each agent
waits for it: 1.5 seconds in Claude Code (later tools follow in its interactive mode), up to 8 in Pi, up to 10
in the others. One slow server holds back the first tool list of all of them until then. A server that starts
slower, such as one run with `npx`, can be missing from that session. In Codex, the
`ctxtra-proxy` server is required: if the ctxtra binary moves, Codex doesn't start until you run `ctxtra setup` again.
Logs are in `~/.local/state/ctxtra/log.jsonl`.

## Limits

- Each agent gets a limited amount of text in full: 360,000 characters in Claude Code and Muse, 1,000,000
  bytes in Codex, 650,000 bytes in Antigravity, 140,000 bytes in Copilot, 1,000,000 characters in the
  others (not measured in Cursor and Devin). Copilot counts tokens, and a byte is at most one token in any
  text, so bytes are a safe limit there; it costs English text, which would fit about four times more.
  Non-Latin text counts more in Codex, Antigravity and Copilot: a CJK character is 3 bytes; an emoji counts 2
  characters in Claude Code and Muse. Muse's hooks count bytes as they are in the hook's JSON answer, so
  Muse fits less non-ASCII text, and less text with many quotes or backslashes. Above the limit,
  whole files are dropped from the end, as with `max-ctx-chars`; the message at session start, the log,
  `context explain` and `doctor` name them. Several agents cut or drop a large hook output, so ctxtra splits the
  text into labeled parts there: 40 hooks per event in Claude Code and Muse, a plugin callback per part in
  Hermes, an injected step per part in Antigravity. See [the spec](spec.md#capacity).
- Except in Pi and OpenCode, bound skills are a list in the session text, not the agent's own skills. The
  agent reads a skill's `SKILL.md` at its listed location with its file tool when a task needs it or an
  instruction names it. This also applies to skills listed by `ctxtra-follow`: the agent's skill tool and
  slash commands can't load them. Frontmatter keys other than `name` and `description` have no effect.
  Claude Code also offers the bound skills as slash commands, which you run yourself (see below).
- Codex gets the text in full only from version 0.145.0, which reads the hook's `additionalContextLimit`;
  older versions show the model about 10,000 characters, and `doctor` warns. From version 0.178.0, Codex puts
  the text before the repo's `AGENTS.md`; older versions put it after.
- Resumed sessions don't get the text again, because the transcript already has it. `/compact` and
  `/clear` add it again in Claude and Codex. Copilot is different: it doesn't keep the text in the session,
  so its hook adds it again on resume. When Copilot compacts a long conversation, the text is gone for the
  rest of the session: Copilot doesn't run the hook again. Muse and OpenCode differ too, see below.
- A subagent gets the files when it starts, so it can see a newer version than its parent.
- Codex asks you to trust a hook again after every change to it, for example after the binary moved.
  `doctor` shows whether a trust record exists, but can't tell whether it is for the current hook.
- Muse Code (tested with 1.4.10) clears the environment for hooks and MCP servers. Setup records the four
  XDG folder values in both entries. After changing one, run `ctxtra setup --agent muse`; `doctor` reports
  stale values. Hooks use the log in the state folder. The MCP entry also copies `CTXTRA_LOG` at setup time.
  Setup refreshes an existing proxy even if the new data folder has no downloaded sources yet.
  Muse cannot inherit shell proxy or certificate settings, a Linux keychain session, or local servers'
  `pass-env` values. Use explicit non-secret `env` values or stored `secret-env` values for local servers.
  Start a new Muse session after signing in to an MCP server. A resumed session runs the hook again and
  replaces the earlier text with the current files.
- Devin: the hook goes into `~/.config/devin/config.json`, which Devin CLI and Devin Desktop's agent both
  read. Devin has no subagent hook. It allows comments in that file; `setup` leaves such a file alone. Devin
  also runs the hooks in `~/.claude/settings.json`: with both set up, Claude's hook adds nothing in Devin
  sessions (`doctor` shows it as skipped). Checked by the CLI tests only, not with the real agent, which
  needs a Devin login. Windsurf's old Cascade agent isn't supported: its hooks can't add context.
- Cursor: the Agent CLI waits for the session-start hook: with 800,000 characters, every codeword that
  the [test kit](../e2e/cursorkit) samples from the text reached the model (tested with 2026.10.12). That
  shows the text arrived at those places, not that every line did. The desktop app (tested with 3.25)
  starts the hooks when the first message is sent and doesn't wait for them: text from hooks that end too
  late is lost for that message. So far every sampled codeword of 30,000 characters arrived, and all of
  100,000 characters was lost. It also runs the hooks in `~/.claude/settings.json`: with
  ctxtra's Cursor hook set up, Claude's hook adds nothing there, at once (`doctor` shows it as skipped).
- OpenCode: only OpenCode 2 (tested with 2.0.29); version 1 plugins have another format. OpenCode adds the
  text to every model request, not to the transcript, so resumed sessions get it too. Its background
  service keeps the plugin loaded: when the bound skills change, they apply from the second model request
  of the next session, or right away after `opencode service restart`.
- Antigravity: tested with the CLI (1.4.7); the App and IDE read the same hook file but aren't tested. A
  subagent is a session of its own there, so it gets the files from the same hook. Antigravity asks before
  it reads a file outside the workspace, such as a bound skill's `SKILL.md`, and headless runs (`agy -p`)
  refuse it. To skip the question, allow your skill folders, not everything, in
  `~/.gemini/antigravity-cli/settings.json`: `"permissions": {"allow": ["read_file(/Users/me/agent-context/skills)"]}`.
- Hermes: the plugin reads the session folder with `agent.runtime_cwd.resolve_agent_cwd()`, the way Hermes
  tells plugin authors to. With `plugins.isolation: host`, plugins run in another process, which may not
  know the session folder: then the plugin uses that process's folder, and folder and repository bindings
  can match the wrong place. The e2e tests pass with Hermes `v1.0.8`, which runs every session in one gateway, and
  with the older `v2026.9.24`.
- DSH: tested with 0.2.1-rc.2 (and 0.2.0-rc.2, the npm `latest`). The plugin uses DSH's plugin API, which may still
  change before 1.0. DSH adds the text after the first prompt and the repo's `AGENTS.md`; `/clear` and
  compaction add it again.
