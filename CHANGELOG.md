# Changelog

## Unreleased

- The app is no longer marked experimental in `ctxtra --help` and the docs.
- The MCP proxy logs JSON-RPC internal errors as `error code -32603` when the server handler supplies no code.
- Every view of the app that scrolls text takes the same keys: the arrows or `j`/`k` for a line, `ctrl+d` and
  `ctrl+u` for half a page, and `g` and `G` for the top and the end. On Context, Bindings and MCP servers the
  arrows select a row and the other keys scroll the text. `pgup`, `pgdn`, `home`, `end`, and `space` and `b`
  for paging no longer work.
- In a review, `D` dismisses the commit instead of `d`, so that a missed `ctrl` in `ctrl+d` doesn't dismiss it.
- On Bindings in the app, `e` opens the selected binding in your editor (`$VISUAL`, `$EDITOR` or `vi`). The app
  shows your change and writes it, comments included, when you confirm and the binding works.
- The session message is shorter. One line names all sources with updates to review, errors and servers that need
  approval or sign-in no longer come with commands, and the last line sends you to the app: run `ctxtra` in a
  terminal. `ctxtra doctor` still names the command for each.
- After you decline an update, sessions no longer repeat that you didn't accept it. `ctxtra doctor`,
  `ctxtra source list` and the app still show it.
- An error about a file or skill missing in a repo source names it as `SOURCE:PATH`, not by its path in ctxtra's store.
- When several agents run a missing or another ctxtra, commands print one notice with one command for all of
  them, not two for each agent.
- `ctxtra onboard` lists the files it changes once, and ends with what to do next. Setup says that Codex runs the
  hooks only after you trust them.
- `ctxtra source add` and `ctxtra check-updates` also point to the app.
- `ctxtra doctor` no longer has a note about an old `~/.ctxtra` folder.

## v0.8.6

- With Muse Code 1.5, a subagent keeps its session's profiles again. After you switched profiles during a
  session, it got the files of the new ones.
- Release archives are built in their own job, with no access to signing or to the release. A separate job
  signs their provenance, and the release is published only after its downloaded files match the build and
  verify. To verify a release, use `--signer-workflow ctxtra/ctxtra/.github/workflows/release-build.yml`:
  [RELEASING.md](RELEASING.md) has the command, and the one for earlier releases.

## v0.8.5

- `ctxtra doctor` in a terminal starts the update checks that are due, as a session does, and says so. A new
  release or new source commits no longer wait for the next agent session. With `--json`, or in an agent's
  tool shell, it starts none.

### Experimental

- Purple cursor bars blink in the menu or main screen while that pane has the keyboard, except with `NO_COLOR`.
- Opening the app starts the update checks that are due, and again each hour while it is open. The app shows
  new results as soon as any check records them.

## v0.8.4

### Experimental

- The app has a Browse screen, after MCP servers. It lists what your sources offer on this machine: collections,
  skills, MCP servers, repo sets and instructions (`.md` files), each with its title and the bindings that use
  it. `/` searches names, paths and titles, `enter` previews an item, and `a` adds it to a binding. The
  repositories' own files, such as readmes and licenses, are hidden until `h`.

## v0.8.3

- `ctxtra doctor` prints a note for each source that the config names but doesn't have, for example after
  a hand edit deleted or renamed it. The note names the bindings and other parts that use it, says that a
  source added later under that name would be loaded, and gives the fix. `ctxtra source remove NAME` now
  also works for such a name: it removes the parts that still name it.
- The ctxtra skill tells agents to show such bindings to the user, and to change or remove them only with
  the user's OK.
- `ctxtra binding rename NAME NEW-NAME` renames a binding. Only the name changes: the binding's entries, its
  comments and the rest of the config stay as written.

### Experimental

- The app's Sources table shows the checkmark of an up-to-date source in gray, like other sources that need
  nothing, so it no longer looks like the green update dot.
- The app has a Bindings screen, after Sources. It lists the config's bindings with the sources each uses
  and how many files, skills and MCP servers it adds. The card shows the binding's raw YAML, its targets,
  the context it adds, and its errors and warnings. `r` renames a binding and `x` removes one.

## v0.8.2

### Experimental

- The app's Sources table shows only an icon for the state, the name and the bindings, so long names and
  binding lists fit. The card under it shows the rest.

## v0.8.1

- `ctxtra source remove` also removes every part of the config that names the source: binding and
  collection entries from it, the config's skills and MCP servers in it, the entries that name those, and
  bindings and collections left with nothing. It prints each one, and `--dry-run` prints them without
  changing anything. Before, those entries stayed in the config as errors.

### Experimental

- The app opens on Sources. The menu lists Sources, Context and MCP servers, then Settings, Doctor and
  About, and counts what needs you on each screen. Settings lists its values in one table, marks defaults,
  describes the selected row, and has the Agents screen as its second part. Doctor lists only the problems,
  each with its fix on `enter`, including hook runs that failed; source updates show only on Sources. About
  shows the version, links to ctxtra.dev and the GitHub repository, and a newer release. For the install
  script, `u` updates ctxtra from the app; for a package manager, About shows the upgrade command. The app
  checks for an existing star through signed-in `gh` at startup and hides the star once it finds one.
  MCP servers no longer shows the last session, and the header no longer says when the state was read.
- About animates the ctxtra wordmark, except with `NO_COLOR`. The key bar keeps its main action, help and
  quit keys visible in narrow terminals; `?` lists every key.
- The app's Sources screen removes the selected source with `x`, after a dialog that lists what goes.
  The table shows the bindings that use each source.
- The app's Sources screen lists the selected source's skills with `s`: each name and description, and why a
  skill takes no name.

## v0.8.0

- Install and upgrade the latest stable release on macOS and Linux with `https://ctxtra.dev/install.sh`.
  The installer sets up PATH for Bash, Zsh, and Fish when needed. Pass a version to install a specific
  release.
- `ctxtra setup` runs a ctxtra from the curl installer through `~/.local/bin/ctxtra`, also before that folder
  is in PATH, without a warning.
- Agents started by `ctxtra import native --start` can find the running ctxtra even when it isn't in PATH.
- The guide says how to uninstall ctxtra.
- `ctxtra update` updates a ctxtra from the curl installer to the latest release, and prints the command for
  Homebrew and `go install`. Release notices for curl installs say to run it.
- Building from source requires Go 1.27.5 or newer. Go and `golang.org/x/net` include security fixes.
- `ctxtra doctor` reports an unreadable `setup.json` as an error.
- `source update` accepts only while the config and the source's entry in `ctxtra.lock` are as the review read
  them; otherwise it says to review again. Answering no dismisses nothing when an update check found a newer
  commit meanwhile, and says so. `state.json` records the commit that an accept replaced.

### Experimental

- The app opens Get started while no agent is set up: the agents found on this machine and ctxtra's skills,
  each checked, and one button that sets up the checked agents and enables the checked skills. Each row then
  shows what it did. Get started stays in the menu until the app quits; with an agent set up, it isn't in the
  menu.
- Bare `ctxtra` in a terminal opens a full-screen app: a menu of every screen, a header with the folder, its
  repository, the active profiles and the version, and keyboard navigation. Without a
  terminal, with `--no-input` or with `TERM=dumb`, `ctxtra` prints the help as before. The root help says how to
  open the app, and ctxtra's skill tells agents to run `ctxtra help`. Its Settings screen changes program
  settings as `ctxtra config set` and `ctxtra config unset` do, and enables or disables ctxtra's own skills.
  Disabling removes the skill's name from `system-skills`; its files stay.
- The app's MCP servers screen shows each server's approval, sign-in and use in this folder, and the last
  session here. It approves, revokes and signs out after a dialog, and signs in by running
  `ctxtra mcp login` in the terminal. The approve dialog shows the change from the approved definition
  when ctxtra still has the previously accepted commit, and warns about new hosts.
- The app's About screen shows the version, how ctxtra was installed, and a newer release with its notes and the
  upgrade command, which `y` copies. It stars ctxtra on GitHub through `gh`, or opens the page in the browser,
  and opens a feedback issue with only the version and the OS. After a week of use and 20 hook runs, Home asks
  for a star, until you star ctxtra through `gh` or answer `x`. The release check now also stores the release's notes and page in `release-notes.json`;
  setup records the time of the first setup in `setup.json`.
- The app's Doctor shows what `ctxtra doctor` finds, the latest hook runs and ctxtra's folders. `enter` shows an
  issue and runs its fix when it needs no decision: setting up an agent or every agent, downloading sources,
  enabling a skill or clearing the stored profiles. A review or trust opens its dialog on Sources. The app
  names each fix by what `enter` does, and shows no CLI commands to run. Agents lists the agents on this machine with their setup; `enter` sets up the
  selected one or repairs its setup, except a Hermes plugin that only you can enable. Quitting while the app
  writes waits for the write, at most 10 seconds.
- The app's Context screen shows what a session in the folder gets, its size against `max-ctx-chars`, what the
  limits leave out and the bindings that don't apply, as any agent and with any profiles, without storing them.
  `enter` previews an instruction file or a skill’s SKILL.md in a wide, scrollable dialog, up to 256 KiB.
  The preview keeps spaces and shows the full file size in bytes.
  Profiles is hidden from the app menu for now. About hides its star action after a recorded star and checks
  for an existing star through signed-in `gh` once when opened.
- The app's Sources screen lists the sources with their state and what uses them, and reviews, accepts or
  dismisses an update in a dialog with the diff and its warnings. It checks a source now, trusts a dir
  source again, and downloads an accepted commit. The review takes the whole terminal: `tab` moves between
  the list of files and the diff, which each scroll on their own.
- Each dialog of the app shows its own keys at its bottom. The app's colors are calmer, as on ctxtra.dev:
  dark teal for borders and keys, violet only for the selection and the main button, amber only for warnings.
- The app's Home lists what needs you from every screen, with ages, and one line of what is fine. `enter`
  opens where an item is handled, `a` opens an update's review, and `d` dismisses the commit Home shows,
  unless a check found a newer one since.

## v0.7.2

- Bundled skills are enabled by name in `system-skills` and apply to every session.

## v0.7.1

- Repo sources follow relative symlinks within the accepted commit folder. Plugin imports can find skills
  linked from another folder in the same source. Update review shows newly reached text when a used link
  changes its target.

## v0.7.0

### Breaking changes

This release starts over. It reads nothing that v0.6 and earlier wrote. To move:

1. Write the config again in the new format, `schema: ctxtra/config/v1`, in `~/.config/ctxtra/config.yaml`
   (`ctxtra help config`). The `ctxtra/v1` format is not read or converted.
2. Add each git source again with `ctxtra source add --repo URL`, so its accepted commit goes into
   `ctxtra.lock` next to the config.
3. Run `ctxtra setup` for each agent and trust the hooks again in Codex. Earlier hooks and MCP proxy entries
   add nothing; setup replaces them, and `ctxtra doctor` lists the ones left.
4. Trust live folders, approve source servers and sign in to MCP servers again: the new state folder starts
   empty. Then delete `~/.ctxtra`.

What changed:

- Files follow the XDG folders on Linux and macOS: config in `~/.config/ctxtra`, data in
  `~/.local/share/ctxtra`, state in `~/.local/state/ctxtra` and clones in `~/.cache/ctxtra`. `~/.ctxtra` is
  not read. `CTXTRA_CONFIG` and `--config` are gone.
- Bindings are only in the config, as a list with unique names. `include`, binding files, `match` and
  `global` are gone: a binding has `location` (`dirs`, `repos`, `repo-sets`), `profiles` and `agents`, and
  one without `location` applies everywhere. Entries that start with `!` must be quoted.
- Sources are `repo` (with `branch`, `tag` or `rev`) or `dir`. Accepted commits are in `ctxtra.lock`, not in
  the config: `commit:` is gone. Source servers move from `mcp-servers.yaml` to the source's
  `ctxtra-source.yaml`. Files of a source are `SOURCE:PATH`, which replaces `ctxtra://SOURCE/PATH`.
- A local repo source (`repo: ~/dev/team-ctx`, formerly `local-git`) follows a named branch, by default the
  clone's checked-out branch, not the clone's committed `HEAD`.
- Agent IDs `claude`, `copilot` and `hermes` are now `claude-code`, `github-copilot` and `hermes-agent`, with
  no aliases.
- Renamed config keys: `check-updates` at the top is `check-releases`, `budget.max-chars` is
  `max-ctx-chars`, `summary-message` is `session-message` (without `show-skills` and `show-instructions`:
  0 leaves a list out), and a server's `env-pass` is `pass-env`.
- Renamed commands: `source add git URL` and `source add trusted-path DIR` are `source add --repo URL` and
  `source add --dir DIR`, `source update --check` is `source update --dry-run`, `source check` is
  `source validate`, `source restore` is `source download`, `binding add --mcp` is `--mcp-server`, and
  `mcp add --env-pass` is `--pass-env`. `source add local-git DIR` is `source add --repo DIR`.
  `source add git DIR --remote REMOTE` is gone: give the remote's address, `source add --repo URL`.
  `binding add --global` is gone.
- `source trust NAME` records the remotes of an existing `dir` source, so that it is read live. It no longer
  turns a pinned source into a live one, and takes no DIR: to read a clone live, add it with
  `source add --dir DIR`.
- Every mistake is an error that `doctor` reports with exit 1, and the part with the mistake is left out.
  A YAML tag, an anchor, a duplicate key, or a number where text is expected (`tag: 1.10`) is an error.

- `skills` in bindings and collections lists skill names now, as `SOURCE:NAME` or a name the config declares,
  with patterns such as `team:*`. Skill folders, what `skills` listed before, move to the new `skill-dirs` key,
  which also takes a folder of skill folders. Move your path entries from `skills` to `skill-dirs`, in the
  config and in manifests: a path in `skills` is an error that names `skill-dirs`. `binding add --skill` and
  the collection commands take names; `--skill-dir` takes folders. `ctxtra skill install` moves ctxtra's own
  folders of the `ctxtra-system` binding to `skill-dirs` by itself.

### Changes

- Import plans show which places already have the selected skills and name the existing binding in text and JSON.
- `ctxtra import` takes a first word that says where things come from. Importing your agents' own instruction
  files is now `ctxtra import native [--start AGENT]`. `ctxtra import` alone lists the forms and changes
  nothing. `ctxtra import --start AGENT` exits 2 and names `ctxtra import native --start AGENT`.
- `ctxtra import npx skills add …` adds skills from an install line pasted from a skill site. ctxtra reads the
  line as data and fetches the repository with git, finds the skills as `npx skills add` does, shows the plan
  with the files and warnings, asks where the skills apply, and writes a source and a binding. It reuses a
  source that follows the same repository and version. `--dry-run`, `--name` and `--bind` go before `npx`.
- `ctxtra import gh skill install …` does the same for a pasted `gh skill install` line. ctxtra finds the
  skill by gh's path rules and binds it by the name in its `SKILL.md`. The source follows the default branch;
  a pin is resolved as gh resolves it.
- A source's commit may have up to 20,000 entries, 20 MiB per file and 200 MiB in total, and its repository up
  to 2 GiB with history: double the earlier limits. Larger skill repositories, such as `github/awesome-copilot`,
  can now be added.
- Without a terminal, such as in an agent, `ctxtra import --dry-run npx …` or `gh …` saves the plan for a day and prints its
  ID; `--json` gives it as JSON, without any text of the skills. `ctxtra import --plan ID --bind PLACE` applies
  exactly that plan, or fails and writes nothing when it no longer holds. The ctxtra skill tells agents to show
  the plan and ask before they apply it. `--json` diagnostics can have a `code`.
- `ctxtra import plugin NAME@CATALOG` adds the skills of an agent plugin. CATALOG is the git repository with the
  marketplace catalog, as in the guide's `marketplace add` line, with `#REF` for a branch or tag. ctxtra reads
  Claude Code's, Codex's and Copilot's catalog files once, and adds the plugin's repository as an ordinary source,
  starting at the commit the catalog pins; updates are reviewed as for any source. `--skill` and `--all` choose
  among the plugin's skills; `--skill` also takes a skill's folder. The plan names the plugin's parts that ctxtra doesn't add, such as MCP servers. The
  guide has a table that translates Claude Code, Codex and Copilot plugin lines.
- Names of sources, bindings, collections, repo sets and profiles may start with a digit. `source add` keeps
  the leading digits of a repository's name: `1password-skills` stays `1password-skills`.
- A `dirs` pattern with an escaped glob character, such as `~/app\[1\]/**`, matches only that folder: it no
  longer also matches `~/app1`. `~` in a `dirs` pattern is literal too when the home folder's name has glob
  characters.

- `ctxtra source skills` lists each skill's name and folder; `--json` adds its description. A skill that takes
  no name is a notice that says why, or a warning when something is wrong with it. It exits 1 only when it
  can't read the source's names, such as a search over its limits.
- `source validate` fails on a skill the manifest declares that can't be used. A skill the search finds whose
  `SKILL.md` a session would refuse, or whose name can't be used, is a warning.

- **Profiles.** `CTXTRA_PROFILES=iam,oncall` sets the active profiles for one launch; otherwise the selection
  that `ctxtra profile set NAME...` stores applies (`profile clear` empties it, `profile list` shows every
  profile the bindings use). A binding with `profiles` applies only while they are active, and `!` entries
  exclude one. A session keeps its profiles for its subagents and compaction; `/clear` takes them anew.
  Copilot, Muse, OpenCode, Hermes and DSH keep them for subagents when the agent gives the parent ID.
  Antigravity gives none and uses the current selection. Codex passes `CTXTRA_PROFILES` to its MCP proxy.
  The session message, the log, `context explain`, `doctor` and `mcp status` show the active profiles and
  where they came from, and a name no binding uses is reported as a likely typo.
- **Agents.** A binding with `agents` applies only to those agents. `context` commands and `mcp status` take
  `--agent` and `--profile` to preview another session. `doctor` checks a session once for each agent that
  setup set up, and names the agents that have each error.
- **Sources.** A `repo` source follows a `branch`, a `tag` (a moved tag is reviewed) or a `rev`, and
  `--subdir` makes one folder of a repository the source's top. `source add` names the source after the
  repository and folder, checks the size limits before writing, and lists the manifest's collections and repo
  sets with a `binding add` line that uses them. `source download` fetches exactly the accepted commits, for
  example on a new machine. A `dir` source in a repository with remotes is read only after
  `ctxtra source trust NAME`, and stops when its remotes change. Repo sources leave symlinks out: a symlink that
  a binding names or matches is an error. Removing a source names its leftover MCP credentials.
- **Source manifests.** A source can have `ctxtra-source.yaml` with MCP servers, collections and repo sets.
  Collections are named sets of instructions, skills, servers and nested collections, which a binding adds by
  name (`collections: ['team:essentials']`), with `!` entries to leave parts out. Repo sets are named lists of
  repositories, which a binding follows in `location.repo-sets`. The config can have its own collections and
  repo sets too. `source validate DIR` checks a manifest and the files it names, as a session reads them.
- **Review.** `source update` reviews a new commit in the terminal: changed files with content warnings,
  collections in use that it removes or grows, repo set entries it adds or removes (with a warning for
  `HOST/**`), new servers and their definitions, and new errors with the bindings they affect. `--dry-run`
  shows the review and writes only to the cache; `--json` lists the new errors in `diagnostics`.
- **MCP servers.** The config's `mcp-servers` can give a source's server another name,
  `jira_iam: {use: 'iam-team:jira'}`, keeping its approval and sign-in. A source's server needs approval on
  this machine, again after its definition changes; config and `dir` source servers don't. An unapproved
  server is an error with its approve command everywhere it is reported, and one that may need sign-in names
  `ctxtra mcp login ID`. In Codex, a server that needs a new `pass-env` variable says to run setup again.
  `mcp add` takes `--header NAME=VALUE`, `--scope SCOPE` and `--use SOURCE:SERVER`.
- **Errors.** Every mistake is an error, and only the smallest part with it is left out. The session message
  names the first three errors, with their line in the config or the command that fixes them, and counts the
  rest; each is one line of at most 240 characters. Going over an agent's capacity or `max-ctx-chars` is an
  error that names the bindings of the dropped files. Two skills or servers with one name are notices: both
  skills reach the session, and the first server in binding order is served. `mcp status` exits 1 when a
  session in the folder wouldn't get everything it should.
- **Commands for the whole config.** `binding add` writes every key: `--dir`, `--repo` with `--subdir`,
  `--repo-set`, `--profile`, `--agent`, `--collection`, `--instruction`, `--skill` and `--mcp-server`, or any
  binding in YAML with `--file`. `--source` makes them refer to one source, by name or address, so a team's
  README works whatever you named it. `--replace` changes a binding in its place, or adds it, and
  `--before`/`--after` place a new one. It shows the binding as written, where it applies, what a session
  there gets, and content warnings for repo source files it binds for the first time. `collection` and
  `repo-set` have `add`, `remove` and `list`; `config set` and `config unset` change program settings. Every
  `list` has `--json`, and commands exit 0, 1 or 2. Commands that write the config keep every byte they don't
  change, comments included, and refuse a change they can't make that way, or one that would make the config
  or lock larger than 4 MiB.
- **File headers.** A file's header in the session says which sessions get it: every session, sessions with a
  profile or agent, this repository and its worktrees, or the session folder.
- **Setup.** Setup always adds the MCP proxy for Claude Code, Codex, Cursor, OpenCode, Pi, Muse and
  Antigravity, so servers bound later need no setup. Hooks an earlier ctxtra wrote are one notice per file,
  with their count. `doctor` reports older OpenCode, Hermes and DSH plugins that don't pass session IDs.
- **ctxtra's own skills.** `skill install` puts ctxtra's skills into one binding, `ctxtra-system`, with a comment
  that says to keep it. A refused or failed install changes neither the config nor the skill's files.
  Sessions with `ctxtra-follow` give the exact command for another folder, with the session's agent and
  profiles.

- Bind a third-party skill by the name skills.sh shows, without knowing where it lives: `ctxtra binding add
  react --skill vercel:vercel-react-best-practices`. `ctxtra source skills NAME` lists a source's skills
  offline, by name and folder.
- An update's review follows bound names to their folders at both commits, and reports a name that a commit
  renames or removes. `doctor` and sessions report unknown names with close names; `context explain` shows
  the folder each name resolves to.
- The config can name its own skills, with a top-level `skills` map from name to folder.

- Each commit in ctxtra's store keeps a skill map: the name and folder of each skill in it. ctxtra finds the
  skills as `npx skills add` does, so a skill's name is the one skills.sh shows. Commits stored by an earlier
  version have no map: run `ctxtra source download` once to write the maps, without fetching.
- A source's `ctxtra-source.yaml` can declare its skills, with a top-level `skills` map from name to folder.
  The source then isn't searched for others.

### JSON output

`--json` output follows one set of rules (docs/spec.md, CLI conventions). The log file is unchanged.

- A command that fails with `--json` prints the JSON object, with `data` null and the error.
- Counts end in `_cnt`: `source validate`'s `collections_cnt`, `skills_cnt`, `mcp_servers_cnt` and
  `repo_sets_cnt`; `bindings_cnt` in `config`; explain's `total` (`files_cnt`, `skills_cnt`, `chars_cnt`,
  `tokens_cnt`); each file's `chars_cnt`.
- `source skills` and `profile list`: `data` is the list. `profile list` gives the active selection as a
  notice.
- `source update --dry-run`: a source that fails is an `error` diagnostic, and one that is skipped a notice;
  neither is in `data`.
- `source validate` drops its `errors` and `warnings` counts.
- `profiles` is `{names, from}` (was `active`).
- `context explain`: a binding's `reason` is `why`, its `errors` are only in `diagnostics`, and its
  `mcp_servers` have `id` (was `path`). `config` is `{file, exists, bindings_cnt}`, as in `doctor`. Each
  bound name has the `path` of its skill's `SKILL.md`, and its `ref` for a skill in a source.
- `doctor`: `folders` has `config_dir`, `data_dir`, `state_dir` and `cache_dir`; each of `hooks` has `file`
  for its agent's config, and a hook that isn't set up right is an `error` diagnostic. Each of
  `last_hook_runs` has `agent`, `start`, `chars_cnt`, `profiles` as `{names, from}`, and the run's `error`
  among its `errors`.

## v0.6.0

- MCP servers are available without `CTXTRA_EXPERIMENTAL_MCP=1`. Commands, setup and sessions accept MCP
  configuration by default. Existing experimental setups keep working; approval and sign-in rules are unchanged.

- Muse supports MCP servers. Run `ctxtra setup --agent muse` to add the entry. Muse hooks and its proxy use
  the config path recorded by setup when `CTXTRA_CONFIG` is absent. Background checks use that config too.
  Muse still cannot inherit shell proxy, certificate or Linux keychain settings, or local servers' `env-pass`
  values.

- MCP sign-in instructions describe the state at session start, so they do not claim tools are still missing
  after a successful sign-in during the session.

## v0.5.3

### Experimental

- After an MCP sign-in, the browser shows a clear page that says whether the sign-in succeeded and to go
  back to the terminal, in light and dark mode.

- The MCP entry that setup adds to agents is now named `ctxtra-proxy`, not `ctxtra`. Tool names and
  permission rules change with it: for example `mcp__ctxtra-proxy__linear_work__list_issues` in Claude Code,
  `[mcp_servers.ctxtra-proxy]` in Codex, and `mcp(ctxtra-proxy/*)` in Antigravity. An entry named `ctxtra` that
  doesn't run `ctxtra mcp proxy` is now left alone.

  **Upgrade:** run `CTXTRA_EXPERIMENTAL_MCP=1 ctxtra setup`. It renames the old entry and keeps the keys you
  added to it. Until then, the old entry keeps working, and the setup notices ask you to run setup. Update
  allow rules that name `ctxtra`.

- The `MCP servers:` list in session summaries is no longer grouped by source. A server from a source is
  shown as `SOURCE/NAME`, so the group added nothing. Servers of your config were grouped as `local`, which
  read like local command servers.

## v0.5.2

- Pinned sources check for new commits by default. Set `check-updates: false` on a source, or pass
  `--check-updates=false` when adding it, to turn checks off. Source and ctxtra release checks run in
  the background at most once an hour. Checks never accept commits or change session content.

- The guide documents how to refuse certificate keys below NIST's minimum lengths with
  `GODEBUG=fips140=on`. See [Key lengths](docs/spec.md#key-lengths).

### Experimental

- Experimental MCP servers can come from a source's root `mcp-servers.yaml`. Bind them as
  `SOURCE/NAME`. Pinned definitions need separate approval with `ctxtra mcp approve` before ctxtra
  connects or starts a command. Operational changes need approval again; `mcp revoke` withdraws it
  for future connections. Config and trusted-path definitions need no extra approval.

- Adding an experimental MCP server reuses an existing sign-in for the same identity and target across
  configs. It asks only for missing secret values. Replacing a shared sign-in requires explicit login;
  cancelling or failing replacement keeps the old credentials. Removing a source keeps credentials
  and prints cleanup commands, since another config may still use them.

- With experimental MCP enabled, session summaries count and list selected MCP servers, grouped by
  source or `local`, including servers awaiting sign-in or approval.

- `ctxtra mcp status` shows the actual time of the first tool list, ctxtra's own startup time, and
  credential-read times, separately from the agent's deadline.

## v0.5.1

v0.5.0 was tagged, but its release failed: v0.5.1 is the first release with these changes.

- Claude Code offers the bound skills as slash commands: type `/` in a session to see them, marked
  `(ctxtra)`. `ctxtra setup --agent claude` writes a small plugin to `~/.claude/skills/ctxtra/` that adds
  them. They are commands, not Claude's own skills: Claude's `Skill` tool can't load them, and their
  frontmatter has no effect. See [the guide](docs/guide.md#skills-as-slash-commands-in-claude-code).

  **Upgrade:** run `ctxtra setup --agent claude` to add the plugin. Until then, ctxtra commands remind you.

- A new Homebrew formula, `atelpis/tap/ctxtra-rc`, gets release candidates before each release, and every
  release. It installs the same `ctxtra` command. Its update notices include release candidates, with
  `brew upgrade atelpis/tap/ctxtra-rc`. `atelpis/tap/ctxtra` stays on releases.

- The release archives include `THIRD_PARTY_NOTICES.md`, with the licenses of the software that ctxtra
  includes.

- Building from source requires Go 1.27.4 or newer, which fixes a `net/http` server crash.
  Crypto dependencies were updated to address security advisories.

### Experimental

- Experimental MCP support gives sessions local command servers and remote HTTP servers by folder,
  through one `ctxtra` MCP entry. Enable it with `CTXTRA_EXPERIMENTAL_MCP=1` for commands, setup and
  agents. Use `ctxtra mcp add`, `list`, `show` and `remove` to manage servers. The format is experimental.

  **Upgrade:** to enable MCP, run `CTXTRA_EXPERIMENTAL_MCP=1 ctxtra setup` to add the agent entry
  (and trust the hooks again in Codex). Muse is not supported.

- Remote MCP servers support OAuth sign-in with `ctxtra mcp login` and `logout`, including sign-in
  over SSH with `--no-browser`. Agents share the sign-in and never open a browser themselves. Secrets
  are encrypted locally, with the key in the OS keychain or, when unavailable, in a local file with a
  warning. Any process running as you can read the credentials.

- `ctxtra mcp status` explains why a session lacks a server's tools: sign-in is needed, the server
  failed, or it missed the first tool list. Session notices also name servers needing sign-in.

## v0.4.1

- ctxtra's source repository is now `github.com/ctxtra/ctxtra`. The Homebrew tap stays at
  `atelpis/tap/ctxtra`.

**Upgrade:** If you installed with Go, run `go install github.com/ctxtra/ctxtra/cmd/ctxtra@latest`
once to switch to the new module path. Older binaries may still suggest the old install command.
Homebrew users can keep using `brew upgrade atelpis/tap/ctxtra`.

## v0.4.0

- The session summary groups instructions and skills by source. A file from a source is shown by its path
  in the source, such as `global/style.md`; a file in no source is in the `local` group, by its full path.
  The skills that `ctxtra skill install` adds are in the `ctxtra` group.

- Each group shows up to 30 entries, then `+N more` and a line that points to `ctxtra context files`.
  Before, the limit was 15 for each whole list. The new `summary-message` section of the config hides a
  list (`show-instructions`, `show-skills`) or changes its limit (`max-instructions`, `max-skills`); a limit
  of `0` shows only the number of entries of each source.

## v0.3.0

- Sessions tell you about a new ctxtra release, with the command that upgrades it. Every 4 hours at most, a
  session asks GitHub for the latest release in the background, and the next session shows the result; it
  never waits for the check. This sends your IP address and ctxtra version to GitHub. `check-updates: false`
  in the config turns it off, and `CTXTRA_NO_UPDATE_CHECK=1` stops it in one environment, such as CI.

- A pinned source with `check-updates: true` (or added with `source add --check-updates`) gets the same
  check: `git ls-remote` of its branch, which reads only the commit ID and fetches no files. Sessions
  then say when the branch has new commits, with the `source update` command that reviews them. The check
  uses your git credentials, so leave it off for a source whose ssh key needs a touch or an approval.
  `ctxtra check-updates` runs the checks now, and `doctor` shows what they found or why they failed.

- The "last checked N days ago" and "not checked for new commits on this machine yet" notices are gone.
  Turn on `check-updates` for a source to hear about its new commits. `doctor` says "last fetched"
  instead of "last checked".

- Session notices come after an empty line, each marked with `ℹ`, so they no longer look like part of the
  skills list. The command to run is on its own line, and notices no longer show commit IDs (`doctor`
  still does).

- `source add` and `source update` show content warnings: hidden characters, HTML comments, long encoded
  blocks, `curl | sh` and similar commands, secret paths like `~/.ssh` and `.env`, new URLs, and new
  executable files. `source update` checks only the added lines of the files it shows in full, and shows
  each warning after its line; `source add` checks the files your config uses from the new source.
  `source update --check --json` lists them in `diagnostics`. They only warn, and they don't show that a
  source is safe.

- `ctxtra source check DIR` checks a source repository's binding files in a checkout, the way sessions read
  them from a pinned source: broken YAML and bindings, config-only keys, paths outside the source, missing
  files, unusable skills, and symlinks and submodules that a pinned source leaves out. It reads only DIR,
  runs and fetches nothing, and exits with 1 on an error, so it fits CI. A glob that matches nothing is a
  warning. It doesn't check what the files say. `--json` is supported.

- A `ctxtra://` reference to another source in a pinned source's binding file now says that a binding
  file can't reference other sources, also when you don't have that source.

## v0.2.3

- `doctor` also reads the rotated hook log, `log.jsonl.1`, so it no longer shows "none yet" for runs logged
  before the log was rotated.

- The session-start summary and the size warnings of `explain` and `doctor` show files with the same name by
  full path: from `~` for local files, as `ctxtra://<source>/<path>` for files from a pinned source. Other
  files keep their short name. The count of problems now comes before the dropped files in the summary, so
  long paths can't hide it in Muse.

- Setup and config edits keep only the latest three backups per original file, pruning after a successful
  change. Cleanup errors leave extra copies without failing the config change. An unchanged latest
  backup is reused. New backup names identify the full original path, so files with matching names in different
  folders do not share retention. Import backups are unchanged. Older config backups cannot be safely
  matched to their original paths and are left for manual cleanup; they may contain tokens.

- `ctxtra-follow` tells agents to read bound skills at their listed locations, also when an instruction
  names one, instead of trying their native skill tool. The `ctxtra` skill now covers dropped files in
  troubleshooting and lists `source show` and `source update --check`.

- `doctor` checks every binding, also those that don't match its folder, and exits with 1 when one has a
  missing file or another problem.

## v0.2.2

- `doctor` and the `context` commands exit with 1 when `budget.max-chars` drops a file, as the docs say.
  `context show` also names the dropped files on stderr.

## v0.2.1

- The list of bound skills tells the agent that its skill tool can't load them, so it reads the `SKILL.md`
  instead. Before, an instruction that named a bound skill could make Claude Code call its Skill tool first
  and get "Unknown skill".

## v0.2.0

- An entry in `instructions` or `skills` that starts with `!` leaves out the paths it matches, for
  example `'!agents/drafts/**'`. ctxtra 0.1.0 reads such an entry as a path that matches nothing and adds
  the files anyway: upgrade before you use it.
- Building from source requires Go 1.27.3 or newer, which fixes a certificate validation vulnerability.
- Release downloads include a signed attestation bundle. [RELEASING.md](RELEASING.md) shows how to verify it.

## v0.1.0

The first release. ctxtra adds your instruction files and skills to coding-agent sessions, chosen by folder
and git remote, without changes to the repositories you work in.

- Works with Claude Code, Codex CLI, GitHub Copilot CLI, Cursor, OpenCode, Pi, Antigravity, Devin, Hermes
  Agent, Muse Code and DeepSeek Harness, on macOS and Linux.
- `ctxtra onboard` sets up the hooks, offers the ctxtra skill, and can import your agents' own
  instruction files.
- Team packages: a git repository pinned to the commit you accepted. `ctxtra source update` shows the diff
  before a new commit reaches your sessions.
- `ctxtra context show` prints what a session gets, and `ctxtra context explain` says why.

Install with `brew install atelpis/tap/ctxtra` or `go install github.com/atelpis/ctxtra/cmd/ctxtra@latest`.
