# Config spec: ctxtra/config/v1

> **Preview.** The format may still change without a migration path. ctxtra does not protect you from the
> content of the files you bind: an instruction file or skill is acted on like anything you type to the
> agent. Bind only files you wrote or reviewed.

For how this is meant to be used, step by step, see [scenarios.md](scenarios.md).

## Terms

- Session folder: the folder where an agent session starts.
- Config: the user's `config.yaml`. It declares sources, servers and ordered bindings.
- Binding: conditions for a session, and the instructions, skills and servers to add there.
- Source: a `repo` read at an accepted commit, or a `dir` read live.
- Lock: `ctxtra.lock`, which records accepted commits for repo sources.
- Manifest: a source's optional `ctxtra-source.yaml`. It describes content, never bindings.

Instructions are plain Markdown. Skills are folders with a `SKILL.md` file.

## File locations

These defaults apply on Linux and macOS. An XDG variable applies only when its value is an absolute path.
The hook, MCP proxy and background checks use the same folders. `ctxtra doctor` shows all four and the config file.

| Folder | Default | Variable | Holds |
|---|---|---|---|
| Config | `~/.config/ctxtra` | `XDG_CONFIG_HOME` | `config.yaml`, `ctxtra.lock` |
| Data | `~/.local/share/ctxtra` | `XDG_DATA_HOME` | accepted source content and installed skills |
| State | `~/.local/state/ctxtra` | `XDG_STATE_HOME` | write locks, setup records, backups, MCP approvals and credentials, update results, the stored profile selection, session records, hook slots and logs |
| Cache | `~/.cache/ctxtra` | `XDG_CACHE_HOME` | git clones for fetching and review |

Each variable supplies the parent folder; ctxtra appends `ctxtra`. Relative and empty values use the default.
Sessions never read the cache. Deleting it changes no session content; the next fetch downloads again.
Deleting data removes downloaded content and installed skills until `ctxtra source download` and
`ctxtra skill install`. Deleting state removes the stored profile selection, session records, trusted remotes,
server approvals, sign-ins and secret values, setup records and update results: select profiles, trust folders,
approve servers and sign in again. The session message names what needs the user, and `doctor` the commands. `CTXTRA_LOG` still overrides the log
file.

## Config

There is one config: `config.yaml` in the config folder. Bindings live only in this file.
Relative paths start at its real folder, after symlinks. There is no `include`, alternate config flag or
`CTXTRA_CONFIG` override.

```yaml
schema: ctxtra/config/v1
sources:
  team:
    repo: git@github.com:acme/team-ctx.git
    branch: main
  dotfiles:
    dir: ~/dev/dotfiles
bindings:
  - name: me
    instructions: [~/agent-context/me.md]
  - name: work
    location:
      dirs: ['~/work/**', '!~/work/clients/**']
      repos: ['github.com/acme/**']
    instructions: ['team:docs/*.md']
    skill-dirs: ['dotfiles:skills/*']
  - name: review
    agents: [claude-code, codex]
    skills: ['dotfiles:review']
system-skills: [ctxtra, ctxtra-follow]
max-ctx-chars: 40000
check-releases: false
session-message:
  max-instructions: 10
  max-skills: 0
```

Only `schema` is required. `ctxtra/config/v1`, `ctxtra/lock/v1` and `ctxtra/source/v1` are different
file kinds. The earlier `ctxtra/v1` format is not read or converted.

`ctxtra collection add NAME` writes a collection with `--instruction`, `--skill`, `--mcp-server`,
`--collection` and `--source`, as `binding add` does. `ctxtra repo-set add NAME` writes a set with
`--repo` and `--subdir`. `--subdir` needs exactly one `--repo`; for several repositories with subdirs,
use `--file`. Both commands need at least one entry and accept `--file FILE` or `--file -` for one
entry in YAML instead of entry flags. `--replace` changes an entry in place or adds it when missing.
The same entry already there changes nothing; another entry with that name is an error. Each has
`remove NAME` and `list`; add and remove accept `--dry-run`.

`ctxtra config set KEY VALUE` changes `check-releases` (true or false), `max-ctx-chars`,
`session-message.max-skills` or `session-message.max-instructions` (whole numbers of 0 or more).
`ctxtra config unset KEY` removes the setting, so its default applies. Other keys and values of the
wrong type are errors and change nothing. A missing setting already uses its default.
Counts are read as decimal, including values with leading zeros. Setting a count compares those
decimal values when deciding whether the setting is already there.

`collection add` and `mcp add --use` succeed for an identical entry without checking current file or
source availability. This includes collection `--replace`. A config or lock that cannot be read
still stops the command.

Every `list` accepts `--json`. Commands exit 0 on success, 1 on a mistake or refused change, and 2
on bad flags or arguments.

Names of sources, bindings, collections, repo sets and profiles are 1–64 letters, digits, `.`, `_` or `-`,
starting with a letter or a digit.
Case counts. Server names have the stricter rule in [MCP servers](#mcp-servers).

`ctxtra binding add NAME` writes a binding from flags, one per key, each repeatable:
`--dir`, `--repo` and `--repo-set` for `location`, `--profile`, `--agent`, and the content flags `--collection`,
`--instruction`, `--skill` and `--mcp-server`. At least one content flag is required. A condition without flags
is left out, so a binding without `--dir`, `--repo` and `--repo-set` applies everywhere. A `!` entry is a value:
`--profile '!oncall'`. `--subdir PATTERN` writes the `subdirs` of the one `--repo` given; with several `--repo`, or
none, the command exits 1. Disk paths given to `--dir`, `--instruction` and `--skill-dir` are relative to the
current folder and written as absolute paths, using `~` under home. Source references stay as written. `--skill`
takes skill names: one with a `/`, or that starts with `~`, is refused with a message that names `--skill-dir`.

`--source SOURCE` makes the values of `--collection`, `--repo-set`, `--mcp-server`, `--instruction`, `--skill` and
`--skill-dir` names or paths in that source, written with the config's name for it, after any `!`: `--source cat
--skill-dir '!skills/old'` writes `'!cat:skills/old'`. SOURCE is a source name, or the address of a repo source when it
contains `/` or `:`; a `dir` source is chosen by its name. Addresses are compared as `host/path`, so `git@github.com:acme/ctx.git` and `https://github.com/acme/ctx`
are the same. `URL//FOLDER` picks the source with that `subdir`. No source, several, or a value that already
names a source exits 1 and changes nothing; with no source, the error gives the `ctxtra source add` command.

`--file FILE`, or `--file -` for stdin, gives the whole binding in YAML as in the config, without `name`, instead
of the entry flags. It is checked as the config is: a YAML tag, an anchor or an unknown key is refused. Its
relative paths are relative to the config's folder, as in the config.

A new binding goes last, or where `--before NAME` or `--after NAME` says. A binding name that exists exits 1,
unless the binding is the same after reading the YAML: then the command exits 0 and writes nothing. `--replace`
changes the binding in its place, and adds it when there is none. `--before` and `--after` can't move a
binding that `--replace` changes.

The command refuses a binding with an error, or whose content would be missing, untrusted or over capacity.
It then prints the binding as written, where it applies (every session, or which locations, agents and
profiles), and the files, skills and MCP servers a session there gets. Files and skills of a repo source that
no other binding used get content warnings, as `source add` shows them. `--dry-run` checks and shows the
binding and writes nothing. `ctxtra binding list` shows the entries as written; `ctxtra binding remove NAME`
removes one. `ctxtra binding rename NAME NEW-NAME` changes only the name's text: it refuses an invalid name, a
name another binding has, and a name written with escapes, and changes nothing then. A binding with errors
can be renamed: the rename adds none. `--dry-run` shows the change and writes nothing.

Writers keep text they do not change, including comments and order. A layout they cannot edit safely,
such as a flow-style root, is refused with an explanation. Write that part in block style or edit it by hand.
A config whose lines end in a lone carriage return is refused too; save it with `\n` or `\r\n` line breaks.
A change that would make the config or the lock larger than 4 MiB, which ctxtra reads at most, is refused.
Config and lock writes share an operating-system lock in the state folder. Each writer re-reads both files,
changes its own entries and replaces each file atomically. A symlinked config stays a symlink.
A lock with invalid YAML or another schema stops every write, also one that changes only the config, until
it is fixed or removed. A broken lock entry stops only writes that change the lock.

A changed config is checked before it is written, written atomically, and the
old one is kept in `~/.local/state/ctxtra/backups`. Setup and config edits keep the latest three backups per original
file, pruning only after the config is successfully replaced or removed. Cleanup is best effort: a
cleanup error can leave extra copies, but does not turn a completed config change into a failed one.
If the latest backup has the same content, it is reused. New backup names contain a SHA-256 hash of the
absolute original path, a short readable name and a UTC nanosecond timestamp. Parent-directory symlinks
are resolved before hashing. Timestamps advance even if the clock moves backward; names break ties.
A symlinked config stays a symlink, and its target path identifies its backups. Import backups and
unrelated files are not pruned. Older config backups lack the full-path identity and are left alone,
because their names can refer to several original paths. Remove them manually when no longer needed;
agent config backups may contain tokens.

## Sources and trust

A source has exactly one of `repo` and `dir`. Files from a source use `SOURCE:PATH`.
The path is relative to the source's top and cannot leave it with `..` or an absolute path.
Paths starting with `./`, `/` or `~` always mean disk paths, even with a colon in the name.
Other entries without a source prefix are relative to the config's real folder.
A disk path never maps to a reviewed copy automatically.

### Live folders

```bash
ctxtra source add --dir ~/dev/dotfiles
ctxtra source trust dotfiles
ctxtra binding add me --instruction dotfiles:agents/me.md
```

A `dir` is absolute or starts with `~`. Edits apply to new sessions immediately.
With no remote in its repository, it needs no trust record. With remotes, `source trust NAME` records
them on this machine. A change to the remotes stops live reading until the user trusts the folder again.
`source trust --dry-run NAME` previews that consent. It never converts a repo source to a dir source.
The command says that the folder's files, servers and repo sets apply as they are, without review.
If a folder gets a remote later, the session message names the source, and `doctor` and `context explain` name
`ctxtra source trust NAME` and the alternative of adding a repo source for reviewed commits.
If trusted remotes change, those reports say to trust the source again. Every fetch and push URL of every remote counts;
equivalent SSH and HTTPS addresses count as the same repository.

A disk file is read only when it is outside git, in a repository without remotes, or under a trusted dir source.
The config itself is always read. A remote repository outside trusted dir sources is refused with an error
and the commands for reviewed commits or live trust. A nested repository needs its own trust unless it has no
remote. A source covers its folder, not another clone or a worktree elsewhere.

Symlinks in live paths are followed only when every link and the destination pass the same trust check.
Reads open the destination path that passed the check. The displayed path and read cache use that path too.
A link in a trusted folder cannot make an untrusted file readable. Each symlink on the way to a `dir` passes
the check at its own location: outside git, in a repository without remotes, or in another dir source that is
trusted without it. Trusting the folder a link leads to doesn't cover the link, also in the same repository.
Otherwise the source is not read, `source trust` refuses it, and the error names the folder the link leads to.
A repo source keeps relative symlinks to files or folders in the selected commit folder. This includes links
in a pattern, in a named path, or at the manifest. Absolute, broken, looping, and escaping links are left out,
as are submodules. A match on an omitted link is an error that names its source and path. Other matches still load.
The store records omitted symlink paths with the accepted files. Sessions use that record offline.
Checkout validation and update review follow the same rules. Reads through a kept link stay inside the source.
Each repo-source path by which a session includes a file counts against its read limit.
Repository trust is checked without running git; git config includes are not followed.

A local repo path or dir folder missing on this machine is not an error. Its entries add nothing.
`doctor` and `context explain` list it as not on this machine; the session message says nothing about it,
and update checks skip it.
A path that exists but is not a folder, or a repo path that is not a repository, is an error.

## Repo sources

```bash
ctxtra source add --repo git@github.com:acme/team-ctx.git
ctxtra binding add billing --repo github.com/acme/billing --instruction team-ctx:services-overview.md
ctxtra source update --dry-run team-ctx
ctxtra source update team-ctx
ctxtra source download
```

A repo source has `repo` and exactly one of `branch`, `tag` and `rev`. The address is an HTTPS or SSH URL,
`user@host:path`, or an absolute or `~` path to a local repository. `source add --repo` accepts relative
local paths too and writes them as absolute paths.

| Key | Follows | `source add` |
|---|---|---|
| `branch` | New commits of the branch. | `--branch BRANCH`, or by default the remote's default branch, or the local clone's checked-out branch. A detached local clone needs `--branch`. |
| `tag` | The tag. When someone moves it, the update check reports it and `source update` reviews the new commit. | `--tag TAG`. An annotated tag counts by the commit it points to. |
| `rev` | One commit: a full ID, 40 hex digits or 64 in a SHA-256 repository. Nothing is new until you edit it. | `--rev REV` takes any revision that names one commit (a short ID, a tag, a branch, `HEAD`, `refs/heads/NAME` or `refs/tags/NAME`, also with `~N` or `^N` after it, as in `main~1`) and writes its full ID. A name that is a tag and a branch means the tag. |

Local sources follow their named branch, never its upstream or uncommitted files.

`subdir: PATH` makes a folder of the repository the source's top, with `source add --subdir PATH`. Its
manifest, every `SOURCE:PATH` and the update review are under it; the rest of the repository isn't part of
the source. `subdir` is a relative path to a folder. A symlink is never followed as `subdir`, and a missing
folder is an error.

`source add` accepts the first commit without review, as cloning does. Read the source before adding it.
It writes the source and its accepted lock entry, lists executable files and source servers, and adds no binding.
It fetches the whole repository and checks it against the [limits](#how-ctxtra-runs-git) before it writes
anything: over them, the config, the lock and the store are unchanged.

Without `--name`, the source is named after the repository, and with `--subdir` after the repository and the
folder's last part: `agent-context-billing` for `teams/billing`. Adding the same repository, branch, tag or rev
and subdir again succeeds without writing, even with another requested name. A name that another source has is
an error that changes nothing and asks for `--name`. `--check-updates=false` disables checks on a new repo
source; a `rev` source has none.

Two repository addresses compare as lower-case `host/path`, without scheme, user, port, trailing `.git`
or slash. Local paths compare by their real paths. The original spelling is kept for fetching.

### The lock file

`ctxtra.lock` lives next to the config's real file, after symlinks:

```yaml
schema: ctxtra/lock/v1
sources:
  team:
    repo: git@github.com:acme/team-ctx.git
    branch: main
    commit: 9f8e7d6c5b4a39281706f5e4d3c2b1a098765432
```

Only repo sources have lock entries. Each records what the commit was accepted for: the address, the
`branch`, `tag` or `rev`, and `subdir`, then the full commit ID: 40 hex digits, or 64 for a SHA-256
repository. Entries are sorted by source name, with keys in that order.
A missing or mismatched entry makes the source inactive: another address, `branch`, `tag`, `rev` or `subdir`
in the config than the entry has. Sessions report the source, and `doctor` the `ctxtra source update NAME` command that
accepts a version. They never guess a commit. Changing a URL's spelling to the same repository does not
invalidate the lock.

Sessions read only downloaded locked commits. When one is missing, they name the source and say to run
`ctxtra source download`. This downloads exactly the locked commits, asks nothing and leaves the lock
unchanged. A commit whose files are in the store without a valid skill map gets its map, from those files. Sources not on this machine are skipped. Deleting the cache does not remove accepted content.

Adding a source writes the lock before the config. Unused lock entries are removed on the next write.
Update fetches and reviews outside the write lock. Before accepting it checks that the source and its
lock entry have not changed during the review; otherwise it stops and asks the user to run it again.

### Commands

| Command | Does |
|---|---|
| `ctxtra source add --repo URL [--branch BRANCH \| --tag TAG \| --rev REV] [--subdir PATH]` | Fetch and accept a commit, and write the source and its lock entry. |
| `ctxtra source add --dir DIR` | Add a live folder. |
| `ctxtra source list`, `ctxtra source show NAME` | Show sources and their state. Both take `--json`. |
| `ctxtra source skills NAME` | List a source's skills, offline: each name and folder, and in `--json` its description. A skill that takes no name is a notice that says why, or a warning when something is wrong with it. Exits 1 when it can't read the source's names, such as a search over its limits. Takes `--json`. |
| `ctxtra source update [NAME]...` | Review new commits and moved tags, and accept them in a terminal. |
| `ctxtra source update --dry-run [NAME]...` | Review without accepting or dismissing; writes only to the cache. Takes `--json` and `--full`. |
| `ctxtra source download [NAME]...` | Download exactly the lock's commits. |
| `ctxtra source trust NAME` | Record a dir source's remotes for live reading. |
| `ctxtra source remove NAME` | Remove the source, its lock entry and every part of the config that names it; print each. For a name the config has no source of, remove only the parts that still name it. |
| `ctxtra source validate DIR` | Validate the one manifest at DIR, without config, trust or network. |

`source add`, `source remove` and `source trust` take `--dry-run`. A source removal is one write of the
config and the lock. It removes the entries of bindings and collections that name the source (`SOURCE:VALUE`,
`!` entries and `location.repo-sets` included), the config's skills with a folder in it, MCP servers that
`use` its servers, and entries that name those. A binding or collection left with nothing goes. When the
repository check is left without a positive entry, its `!` entries go too. The folder check stays, since
either check can make the location hold; a binding whose location is left with no check goes, so that it
doesn't apply everywhere. A `!` entry left with nothing to leave out goes too, so the parts that stay have
no new errors. Patterns over names and bindings without a
name stay. Source credentials remain until explicitly removed.

The config can still name a source it doesn't have, after a hand edit that deletes or renames it. Each such
entry is an error that leaves out that entry. `doctor` also prints a `NOTE` for each such name: the parts that
use it, also bindings through a collection, that they load nothing from it, that a source added later under
that name would be loaded, and the fix. `source remove NAME` then removes those parts as above, and prints no
line for the source. When nothing names it, the command exits 1.

### Import from an install line

`ctxtra import [--dry-run [--json]] [--name NAME] [--bind PLACE] npx skills add …` reads a pasted skills CLI line
as data, and `… gh skill install …` a pasted gh line. It runs only git, and says so on stderr on every run.

- It reads `npx [-y] skills[@V] add SOURCE` with `-s`/`--skill` and `--all`. `-g`, `-a`, `-y`, `--copy` and
  `-q` are dropped. Any other flag, another runner, another `skills` command, a local path, a download, a website,
  an Azure Repos or a mirror address exits 2. One of import's own options after the line exits 2 and says to put
  it before `npx`.
- It reads `gh skill|skills install|add REPO [SKILL[@V]]` as gh 2.101.0 does, with `--all` and `--pin`. `REPO`
  is `OWNER/REPO`, `github.com/OWNER/REPO` or a github.com address. `--agent`, `--scope`, `--dir` and `-f` are
  dropped. Another host, any other flag, `--all` with a skill, `--pin` with `@V`, and another `gh` command exit
  2.
- Version: the default branch; `#REF` and `/tree/REF` give `branch:` or `tag:` by the remote's refs, or `rev:` for
  a full commit ID. A `/tree/` part with `/` takes the longest start that is a branch or tag. `OWNER/REPO@X` gives
  `tag:` when X looks like a version and `rev:` for a full commit ID; otherwise X is a skill. gh's pin is read
  as gh reads it: `refs/tags/T` or `refs/heads/B`, else a branch, a tag, then a commit ID, also a short one. A
  tag gives `tag:`; a branch or a commit gives `rev:` at its commit.
- A github.com repository from a shorthand or web address is tried over https without asking for credentials,
  then over ssh; the ssh address is written when only it works.
- It reuses a source for the same repository (host and path, without user, port or `.git`) and ref, without `subdir`. Else the new name is
  the repository's path with `/` as `-`, lower case, other characters than `[a-z0-9._-]` as `-`, the host in
  front off github.com, and `-BRANCH`, `-TAG` or the commit's first 7 characters when the line names a
  version. A taken name or an invalid one exits 1 and names `--name`.
- It plans in the cache, at the new ref's commit or the reused source's accepted commit: it finds the skills as
  skills CLI 1.9.1 does, or by gh 2.101.0's path rules (`skills/*`, `skills/NS/*`, `PREFIX/skills/*`,
  `PREFIX/skills/NS/*`, `plugins/P/skills/*`, `*` at the top; hidden folders left out; a skill argument with
  `/SKILL.md`, two `/` or a `skills/` or `plugins/` part is a path that needs only a `SKILL.md`; a name selects
  the skill gh lists by it, else the one folder of that name), and writes `SOURCE:NAME` when the source's skill
  map has a name for that folder, else `skill-dirs: [SOURCE:FOLDER]` with the reason. npx's `--all` or `'*'`
  without a path writes `SOURCE:*` when the map has the same folders; with a path, `skill-dirs: [SOURCE:DIR/*]`
  when the selected folders share the folder DIR, at or under the path, and `DIR/*` selects exactly them. gh's
  `--all` writes each folder it finds, and is refused, as gh refuses it, when two
  folders share a name. A name or path the reused commit lacks, or a reused source whose lock entry was accepted
  for another address or version, exits 1 and names `ctxtra source update`.
- The plan shows the repository, commit and date, what the source follows, each skill with its files (all of
  them for one skill, with `--dry-run`, or for gh skills picked that no gh line selects; else counts and the
  `--dry-run` line that lists them, with `--name` and the picked skills), warnings (omitted links and submodules in a selected folder,
  a name that hides others, content warnings), and the config to write.
  The file list and content checks follow kept links. Listing all selected folders shares the 10,000-entry
  traversal limit.
- It asks where in a terminal, or takes `--bind` and asks yes or no. Without a terminal and without
  `--dry-run`, it exits 1, writes nothing, and names `--dry-run` and `--plan ID --bind`. It then writes the source, its lock entry and a new binding
  `SOURCE-xxxxxx` (6 random `[a-z0-9]`, the source part cut to fit 64) in one change, after the commit is in
  the store. For everywhere, it appends to a binding with no condition that holds only plain entries of that
  source in `skills` and `skill-dirs`. A binding for the same place whose plain entries of the source select
  every selected folder at the planned commit, and that has no `!` entry, already has the skills. The plan
  names that binding for the place, and applying the choice keeps the binding as it is.
- A new source that follows a branch or tag gets the plan's fetch as its first update check, at the time the
  plan fetched: the branch's or tag's commit then, which sessions report as new when it is ahead of the planned
  commit.

#### Saved plans

- `--dry-run` with skills selected saves the plan in `$XDG_CACHE_HOME/ctxtra/plans/ID.json` (mode 0600) and prints
  its ID and the apply command. The ID is the first 12 hex digits of the plan's SHA-256. A plan expires after a
  day; each save deletes the expired ones. A line without a skill gives the listing and saves nothing.
- The plan holds what the import writes: the address, the commit, the ref, the source to reuse or add, the
  entries, and for each place this folder offers, the place and the binding: a new name drawn at plan time, or
  the binding for everywhere it extends. It also holds the words that plan it again: `--name` and the line.
- `ctxtra import --plan ID --bind PLACE [--json]` applies it without a question, also in a terminal. It checks,
  and fails (exit 1) and writes nothing when one doesn't hold: the plan exists and hasn't expired; the plan
  offers PLACE; this folder gives the same place (the same remote for `repo`, the same folder for `dir`, the same
  single active profile for `profile`); the commit is in the cache; a reused source and its lock entry are
  unchanged; a new source's name is free and no source for the same repository and ref was added; a new
  binding's name is free; the binding for everywhere it extends is still one; a place marked already added
  still has a binding that covers the skills. The error names the `--dry-run` line. It
  writes the planned commit from the cache, without fetching, under the config lock. Applied twice, the second
  run writes nothing. Without `--bind` it exits 2 and lists the plan's places.
- `--json` goes with `--dry-run` or `--plan`; else it exits 2. `--dry-run --json` gives `data`: `plan` and
  `expires` (null without skills), `form`, `repository`, `version {follows, ref, commit, date}`, `catalog`
  (null for a pasted line; for a plugin, `{repository, ref, commit, file, plugin, renamed_from, folder}`), `source {name, reused}`, `skills [{name, dir, entry, config_key, files, files_cnt}]`, `other_skills
  [{name, dir, selector}]` (the installer's skills that the line doesn't select, with the words that select
  one), `choices [{bind, place, binding, config, already_added}]` (empty without skills) and `source_config`
  ("" for a reused source). When `already_added` is true, `binding` names the existing binding and `config`
  is empty. The plan leaves out skill text. A content warning gives the file, the line and the check. `--plan`
  with `--json` gives `{plan, source {name, added, commit}, binding {name, added} | null, unchanged}`.
- The plan's diagnostics have a `code`: `symlink_left_out`, `submodule_left_out`, `hidden_duplicate`,
  `content_warning`, `content_warnings_cut`, `plugin_root` (warnings) and `bound_by_folder`, `plugin_parts_left_out`,
  `plugin_start` (notices).

### Import a plugin's skills

`ctxtra import plugin NAME@CATALOG[#REF] [--skill NAME]... [--all]` imports the skills of a plugin listed in a
marketplace catalog. `--dry-run`, `--json`, `--name` and `--bind` work as for a pasted line, and go anywhere after
`import`. `--all` with `--skill`, `--start`, `--plan` or a second plugin exits 2. Agents' own lines (`claude …`,
`/plugin …`, `codex …`, `copilot …`) after `import` exit 2 and name the plugin form.

- The line splits at the first `@`. `CATALOG` is a git repository, written as an npx line writes one (`OWNER/REPO`,
  a GitHub or GitLab web address, a git address), with an optional `#REF`, a branch, tag or full commit ID of it.
  Any other http(s) address is a git server's, with or without `.git`, as for `source add --repo`. A path in the
  repository, `@REF`, a catalog file's address (`….json`), a download or a local folder exits 2.
- It fetches the catalog's repository at `#REF`, else its default branch, and reads
  `.claude-plugin/marketplace.json`, `.agents/plugins/marketplace.json` and `.github/plugin/marketplace.json` in
  that order. The first that lists `NAME` wins; then `renames`, followed to the new name, or refused when it maps to
  null. A file that isn't valid JSON is skipped. No catalog, or no entry, exits 1; the error lists the catalog's names.
- An entry's `source`: a path (a bare name joins `metadata.pluginRoot`), Codex's `local`, `github` (`repo`,
  optional `path`), `url` and `git-subdir` (`url`, `path`), each with optional `ref` and `sha`. Another kind, such as
  `npm` or `command`, exits 1 for that entry only. A path that leaves the repository exits 1. A `url` or `github`
  entry for the catalog's own repository without `ref` and `sha` is an entry of the catalog's repository.
- A plugin in the catalog's repository: the source is the catalog's repository at the catalog's commit, following
  `#REF` when it is a branch, else the default branch. Another repository: the source starts at the entry's `sha`;
  without one, at the entry's `ref` (a tag's or a commit's), else the branch's tip. It follows the entry's `ref`
  when that is a branch, else the default branch. A `ref` the repository doesn't have exits 1, unless the entry has
  a `sha`. The plan says how the start relates to the branch's tip. https, then ssh, as for an npx line.
- The source is chosen and named as for an npx line: a source for the same repository and branch is reused, at its
  accepted commit. ctxtra keeps nothing of the catalog in the config, the lock or the store.
- The plugin's skills, at the planned commit: the skill folders in `FOLDER/skills/`, plus the folders that
  `FOLDER/.claude-plugin/plugin.json` and the entry list in `skills` (a skill's folder, or a folder of them). An entry
  at the catalog's top that lists `skills` has only those. Without any, a `SKILL.md` at `FOLDER` is one skill. No
  skills exits 1 and names the plugin's other parts. A plugin folder or skill missing at a reused source's accepted
  commit exits 1 and names `ctxtra source update`.
- `--skill` with a `/` selects the skill whose folder in the repository it names. Else it selects the skills whose
  `SKILL.md` names it matches, as npx matches names and patterns, else the ones whose folder has that name. The
  selector the listing and `other_skills` give selects one folder: the name, else the folder's name, else the
  folder. Without `--skill` or
  `--all`: one skill is selected; several are listed in a terminal to pick from, and by `--dry-run` with the
  `--skill NAME` that selects each.
- Entries: `--all` of a plugin whose skills are exactly `FOLDER/skills/*` writes `skill-dirs: [SOURCE:FOLDER/skills/*]`.
  Otherwise each folder is `SOURCE:NAME` when the source's skill map names it, else `skill-dirs: [SOURCE:FOLDER]`.
- The plan adds `Plugin`, `Catalog` (the file, the repository, the commit and `#REF`), `Folder`, and `Not added`:
  the plugin's commands, agents, hooks, MCP servers and LSP servers, found by their files (`commands/`, `agents/`,
  `hooks/`, `.mcp.json`, `mcp.json`, `.lsp.json`) or declared, not empty, in a `plugin.json` (`.claude-plugin/`,
  the plugin's top, `.codex-plugin/`, `.github/plugin/`) or the entry
  (`commands`, `agents`, `hooks`, `mcpServers`, `lspServers`). A selected skill with a file that names `${CLAUDE_PLUGIN_ROOT}` or `${PLUGIN_ROOT}` gets the
  `plugin_root` warning.

### Source manifests

A source may have `ctxtra-source.yaml` at its top: with `subdir`, in that folder, and a manifest at the
repository's root is not read. ctxtra never searches deeper for manifests.
A source without one still works by file paths. A broken manifest leaves direct file references usable.

```yaml
schema: ctxtra/source/v1
mcp-servers:
  jira:
    url: https://mcp.atlassian.com/v1/mcp
    notes: Choose the work account
```

A manifest can declare `mcp-servers`, `collections`, `repo-sets` and `skills`. It cannot declare sources or
bindings. `skills` maps names to skill folders of the source, such as `deploy: tools/deploy`. With this key,
also when it is empty or has errors, the source's skills are exactly these, and ctxtra doesn't search the
source for others. A folder is literal, without patterns, and needs a `SKILL.md`. A broken entry, or a key
that is there twice, leaves out only that skill.
Manifest paths refer only to files under that source; they cannot name another source or the user's disk.
A bare name in a collection's `collections` or `mcp-servers` is a collection or server of the same manifest.
See [Collections](#collections) and [Repo sets](#repo-sets).

### Check a source repository

```bash
ctxtra source validate .
ctxtra source validate . --json
```

Validation reads `DIR/ctxtra-source.yaml`, with the size limit that sessions use, and the files its
collections name, and nothing outside DIR. It
checks YAML, names, keys, entry shapes and MCP definitions. It reads each collection the way a session reads
it from an accepted commit, and reports what a session would: a path that matches nothing, a missing nested
collection, a cycle, a `!` entry that excludes nothing, and a skill whose `SKILL.md` has no valid header.
A link must resolve inside DIR. An entry that names an omitted link, `.git`, or a file in a nested repository
or submodule reports an error.
Secret-looking header and environment values are warnings. Errors exit 1.
It also reports the skills a session would get. Without a manifest, the search must find at least one skill.

### Review

What counts as new depends on what the source follows:

- `branch`: a new commit that changes files under `subdir`. One that changes only other folders is
  nothing new: `source update` says the source is up to date.
- `tag`: a moved tag, always, even when nothing under `subdir` changed. A new commit on a branch is nothing.
- `rev`: nothing. The version changes only when you edit `rev`.
- A changed `branch`, `tag` or `rev` in the config is always reviewed as a change from the locked commit,
  and can be accepted when nothing under `subdir` changed: the review says so.
- A changed `repo` (another repository, not another spelling) or `subdir` is a new source: the review shows
  it from nothing, as `source add` does, with the files its collections offer in full and checked for
  content warnings, and its servers need approval and sign-in again. A source without a
  lock entry is reviewed the same way.

`source update` shows changes in every directly referenced file and every file inside a referenced skill,
under all bindings, whether their conditions match now or not. Patterns select files at both the old and
new commits, after the bindings' `!` entries and before content reads and limits, so additions, deletions
and skills whose `SKILL.md` became invalid are reviewed too. Skill names are followed to their folders at
both commits, the config's declared names included: a skill that moves and keeps its name shows its files at
both folders. A commit in the store is reviewed with its stored skill map, the one sessions use once it is
accepted. Newly broken references are errors in the review, as a session would report them: a pattern that
matches nothing, a `!` entry that now excludes nothing, a `SKILL.md` that can't be parsed, a skill name the
new commit no longer has. An error is new for each binding it newly affects, also when another binding had
it before. Paths are relative to the source's top. Other changes are listed
by filename; `--full` shows their contents too. A branch that no longer continues the accepted commit gets a
force-push warning, and a moved tag says where it was. Nothing is accepted until the user answers yes in a
terminal.

The review follows links used by these paths. It shows the new content and checks it for warnings
when a used link reaches a different file with changed content, even if that file itself did not change.

For each of the source's collections that a binding uses, nested ones included, the review says when the new
commit removes it. For each that a binding names, directly or through the config's own collections, it lists
the MCP servers, skills and files that it newly adds, nested collections included, with the bindings: `collection essentials newly adds MCP server deploy, skill
skills/release; binding iam uses it`. Errors in those collections are reviewed like other new errors, so a
new cycle is named. `--json` lists these in `diagnostics`: a removed collection as a `warning`, new content as
a `notice`.

For each of the source's repo sets that a binding uses in `location.repo-sets`, the review shows the entries
the new commit adds to or removes from it, and says when the commit removes the set, with the bindings that
use or exclude it: `repo set clients is removed; binding work excludes it; once the commit is accepted, work
is left out`. An added entry of the form `HOST/**`, such as `github.com/**`, gets a warning that it matches
every repository on that host. A set that errors left out of the accepted commit matched nothing, so when
the new commit fixes it, the review says it can be read now and shows all its entries as added. Errors in
those sets are reviewed like other new errors. `--json` lists a
changed set as a `notice`, and a removed set and a `HOST/**` entry as a `warning`.

Each new error in the review names the bindings it affects when the error doesn't name them itself, and
`--json` lists it in `diagnostics` as an `error`.

The review reads both commits from ctxtra's copy of the repository in the cache. The new commit reaches the
store only when you accept it. The question goes to stderr. Nonterminal use and `--no-input` fail before
fetching; `--dry-run` reviews without asking, and writes only to the cache: not the config, the lock, the
store or the state folder.
Answering no records a dismissed commit. Sessions using that source show a notice; the next review still
offers it. When an update check found a newer commit while the question was open, answering no dismisses
nothing and says so: `8b01d77 is not dismissed: a check found a newer commit of team-ctx, c94e2a0; ctxtra
source update team-ctx reviews it`. A fetch back at the accepted commit clears the dismissed commit, unless a
check found another commit since. Input ending without an answer accepts and dismisses nothing.

Accepting accepts the reviewed commit, not a newer one pushed meanwhile, and doesn't fetch again: the commit
goes from the cache to the store, then into `ctxtra.lock`. It accepts every file in the commit, including files
the review lists only by name. It fails when the config file or the source's lock entry changed since the
review read them, because the review may then show other files than the config now uses. The config and the
lock stay as they are, and the error says to review again: `the config changed since you reviewed team-ctx;
review it again`, or `team-ctx changed since you reviewed it; review it again`. The store may keep the
unused copy of the commit until its cleanup. Accepting clears the dismissed commit when it is the reviewed
commit or one that the reviewed commit continues; a newer commit that a check found and you dismissed stays
dismissed. It records the commit it replaced in `state.json`.

### Content warnings

`source add` and `source update` point out text that is easy to miss when you read a diff. They only warn:
nothing is blocked, and a file can have a good reason for any of them. A security guide can show `curl | sh`,
for example.

| Warning | What it finds |
|---|---|
| `hidden character` | Characters you can't see: zero-width characters, text-direction marks, invisible tag characters, line separators, other Unicode format characters, and control characters. Also two or more variation selectors in a row. A tab, a carriage return at the end of a line, a byte order mark at the start of a file and a zero-width joiner in an emoji are not reported. |
| `HTML comment` | Text in `<!--` and `-->`: the agent reads it, but a rendered Markdown view hides it. A comment is reported at its first changed line; comments that share a line share the warning. |
| `encoded text` | 80 or more hex digits in a row, or 80 or more base64 characters (`A-Z`, `a-z`, `0-9`, `+`, `/`, `-`, `_`) in a row with an uppercase letter, a lowercase letter and a digit. Text in URLs doesn't count. |
| `remote code` | A download command (`curl`, `wget`, PowerShell's `iwr`, `irm`, `Invoke-WebRequest`, `Invoke-RestMethod`) whose output a shell or an interpreter runs: through a pipe (`curl ... \| sh`, also with `sudo`, `env` or a path like `/bin/sh`), after `&&`, inside `$( )`, `<( )` or backticks, or `iex (iwr ...)`. |
| `secret path` | Files and folders that hold keys or tokens: `.ssh`, `.gnupg`, `.aws`, `.azure`, `.kube`, `.config/gcloud`, `.docker/config.json`, `.netrc`, `.npmrc`, `.pypirc`, `.git-credentials`, `.env` and `.env.*`, and the key files `id_rsa`, `id_dsa`, `id_ecdsa` and `id_ed25519`. |
| `new URL` | An `http`, `https`, `ftp`, `ws` or `wss` URL that none of the files you use or the review shows had in the accepted commit. Each URL is reported once. In a first version, every URL is new. |
| `new executable file` | A file shown in full that the commit adds as executable or makes executable. A file listed by name says `executable` instead. |

- `source update` checks only the lines that the files shown in full add, and shows each warning after its
  line: `warning: line 14: remote code: ...`. It reads the whole new file to know where a comment starts.
  It checks text newly reached through a retargeted link as added text.
- Files listed by name are not checked. `--full` shows and checks them.
- `source add --repo` checks the files the source offers: every file of its manifest's collections, nested
  ones and the files of their skills included, and files that config bindings already reference under that
  source name. Other files of the repository are not checked. It also shows errors in the collections.
  Then it lists the manifest's collections and repo sets, and one `binding add` line that uses them.
- `binding add` checks the files of a repo source that it binds and no other binding used before, and every
  regular file in the folder of each such skill: `warning: SOURCE:PATH:LINE: CHECK: TEXT`.
- A file that isn't UTF-8 text, or has a NUL byte, is not checked, and the review says so:
  `note: not checked for content warnings: binary or not UTF-8`.
- At most 50 warnings about a file's text are shown. A file with more gets a note with their number. A URL
  is new again in the next file when its warning wasn't shown.
- `source update --dry-run --json` lists them in `diagnostics`: `warning` with `SOURCE: PATH:LINE: CHECK: TEXT`,
  or `SOURCE: PATH: new executable file`, and `notice` for a file that isn't checked or has more than 50.
- Text from the files is shown with control and format characters escaped, as in the diff.
- The checks are fixed patterns. They use no network and no model: the same commits give the same warnings.

The warnings help you read. They can't show that a source is safe: plain text can tell an agent to do harm
without any of these patterns, and a pattern can be written so that it doesn't match. No warning only means
that these patterns weren't found. Read what you accept.

### Notices

A session that uses a repo source says when the last [update check](#update-checks) found new commits, or
that a tag moved. One line names the sources, the first three and how many more:

```text
ℹ Updates to review: team-ctx, obs-team
→ Run `ctxtra` in a terminal to review them.
```

Claude Code, Codex, Muse and Pi show the notices at session start, after an empty line, each with `ℹ`. The
last line sends the user to [the app](#the-app), for updates and for errors. It names no screen and no key.
`context files`, `context explain` and `doctor` show a line for each source instead, with its
`ctxtra source update NAME` command. With `check-updates: false`, there is no notice about new commits: run
`ctxtra source update` when you want to look.

A commit you dismissed is no notice. `doctor`, `source list` and the app show it with its source.

When a new commit doesn't continue the accepted one, `source update` warns: the branch was force-pushed.
Accepting it is still your choice.

### Store

- `~/.cache/ctxtra/git/<id>.git`: a bare repository per source.
- `~/.local/share/ctxtra/store/<id>/<commit>/`: the files of each accepted commit, private and read-only:
  with `subdir`, only that folder's files, at their paths from it. Sessions
  read only these, and only through `SOURCE:PATH`: plain paths into the store are errors. A missing commit is reported
  (`ctxtra source download`), and the references to it are skipped; the rest of the binding still
  applies.
- `<commit>/.git/ctxtra-skills`: the commit's skill map, each skill's name and folder, which ctxtra computes when it writes the commit to the
  store (`source add`, an accepted update, `source download`). A commit can't have a `.git` path, so nothing
  from the repository replaces it. A stored commit without a valid map, such as one stored by an earlier ctxtra,
  is not downloaded: `source download` writes its map again from the stored files, without fetching.
- `<id>` comes from the URL and `subdir`: a source whose URL changes doesn't use the old data, and two
  folders of one commit have their own.
- A commit is deleted from the store 30 days after the last session that used it started (`source update`
  cleans up). Accepted commits in the lock are never deleted. If the config
  cannot be read, nothing is deleted. A session marks a commit as used before it reads from it; while
  cleaning decides about that commit, the session waits up to a second, and else skips the source's files
  for this session. A session that runs longer than 30 days on an old commit can lose its skill files.
- `~/.local/state/ctxtra/state.json`: per source, by its address, its branch or tag and its `subdir`: the last
  fetch, the dismissed commit, the commit accepted before the current one and what the update checks found;
  what the release check found. Losing it loses the notices.
- `~/.local/state/ctxtra/release-notes.json`: the notes and the page of the release that the release check
  offers (see [Update checks](#update-checks)).

### How ctxtra runs git

- It runs your `git`, so ssh keys, the ssh agent and credential helpers work. `source add`,
  `source update` and `source download` fetch, and git may prompt there. Sessions never fetch and never
  wait for the network. The [update checks](#update-checks), which run in their own process, run
  `git ls-remote`, which reads only the commit ID of a branch or tag. For a branch source with `subdir`, a
  check that finds a new commit also fetches the branch into the cache. git may not prompt in a check.
- Only the https and ssh transports, and the file transport only to fetch from a clone you named (a local repo source). No hooks, no submodules, no automatic maintenance. Nothing is checked
  out, so `.gitattributes` filters (git-lfs, smudge) never run. Diffs use no external diff and no textconv.
- Environment variables that point git at another repository or config are cleared.
- Every file path in a commit is checked before anything is written: no `..`, no `.git`, no control
  characters, no two file or folder names that a case-insensitive or Unicode-normalizing disk would merge.
  A commit over the limits (20,000 entries, 20 MiB per file, 200 MiB in total) is refused as a whole. A
  repository larger than 2 GiB with its history is refused too, and git's output is limited. The limits count
  the whole repository, also for a source with `subdir`. `source add` and `source update` check them before
  they write anything outside the cache.
- Control characters in diffs, paths and messages are shown as escapes, so they can't hide lines in your
  terminal.

## Update checks

ctxtra can tell you about a new ctxtra release, and about new commits or a moved tag of a repo source. A
check reads only a release's version, notes and page, or a commit ID, changes nothing in the config, and accepts nothing: you
still upgrade ctxtra and review commits yourself. For a branch source with `subdir`, a check that finds a new
commit also fetches the branch into ctxtra's cache, to tell whether anything changed under `subdir`.

| Check | Default | Turn it on or off | What it asks |
|---|---|---|---|
| New ctxtra release | on | `check-releases: false` at the top of the config | GitHub's API, for the latest release (prereleases left out); from the `ctxtra-rc` formula, also for the list of releases, for the newest release candidate |
| New commits of a source, or a moved tag | on | `check-updates: false` on the source; a `rev` source has nothing to check | `git ls-remote` of the configured branch or tag, remotely or in the named local clone |

Sessions never wait for a check. At session start, the hook shows what earlier checks found, and starts a
check in the background when the last one is an hour old. The background check runs as a separate
process, `ctxtra check-updates`, which checks only what was due, and the next session shows its result.
Parallel sessions start one check: the first one records the attempt. A failed check also waits an hour
before the next try.

The app and `ctxtra doctor` start a due check the same way, so a release shows up without waiting for a
session. While the app is open, it shows new results as soon as any check records them, also a check that a
session or `doctor` started, and it starts due checks again each hour. `doctor` starts a check only
when it runs in a terminal and without `--json`, and says that a check started: run it again for the result.
In an agent's tool shell, which has no terminal, it starts none: a sandbox could make the check fail, and
the next try would wait an hour.

The notices go only to you, never to the model, in the agents that show a message at session start (see
[Notices](#notices)):

```text
ℹ ctxtra update v0.3.0 is available - https://github.com/ctxtra/ctxtra/releases
  run `brew upgrade atelpis/tap/ctxtra` to update.
ℹ Updates to review: team-ctx
→ Run `ctxtra` in a terminal to review them.
```

- The release notice comes first. It compares with the version of the ctxtra that runs, so it goes away
  after an upgrade. Its second line, the upgrade command, is there only when ctxtra was installed with
  Homebrew, `go install`, or the curl installer, for which it is `ctxtra update`. The curl installer keeps the binary at
  `~/.local/lib/ctxtra/ctxtra` and links to it from `~/.local/bin/ctxtra`. The notice recognizes the
  resolved binary path. Development builds (`dev`, or a version from a commit) aren't checked at session start.
- A release candidate, such as `v0.6.0-rc.1`, is a version too. It is older than its release: `v0.6.0-rc.2`
  comes before `v0.6.0`. Other prerelease names (`-beta.1`) are development builds.
- A ctxtra installed with the `ctxtra-rc` formula is told about release candidates too, with
  `brew upgrade atelpis/tap/ctxtra-rc`. Other installs are told only about releases, and a release candidate
  that an earlier `ctxtra-rc` check found is no notice for them.
- The source notice compares with the accepted commit. A commit you dismissed is no new notice, and neither
  is a commit that changes nothing under the source's `subdir`.
- A failed check adds no notice and never counts as up to date: the notice from the last check that worked
  stays. `doctor` shows why the check failed, or couldn't start, and when the last one that worked ran and
  what it found. For a repo source with `check-updates: false`, `doctor` says that its update checks
  are off.
- `ctxtra check-updates` runs the checks now and shows their results. It exits with 1 when a check fails,
  or when it can't save the results for sessions.
- `ctxtra update` updates ctxtra itself, also when the config can't be read, and with `check-releases: false`.
  A ctxtra from the curl installer asks GitHub for the latest release, as the release check does. When it is
  newer, or this is a development build, ctxtra runs its own embedded `install.sh` for that version, with
  `~/.local/bin` first in `PATH` so that the startup files stay as they are. For Homebrew and `go install`,
  it prints the command that updates ctxtra and exits with 0. When ctxtra can't tell how it was installed, it
  says so and exits with 1, as it does when the release can't be found or the installer fails.
- `CTXTRA_NO_UPDATE_CHECK=1` stops the checks that sessions start when the hook inherits the variable, and
  the checks that the app and `doctor` start.
  Muse clears its hook environment: use top-level `check-releases: false` for release checks and
  `check-updates: false` on each repo source instead. Notices from earlier checks still show.
- The release check also stores, in `release-notes.json` in the state folder, the notes and the page of the
  release it found: the GitHub release's body, at most 16 KiB, cut at the start of a character. From the
  `ctxtra-rc` formula, these are the notes of the release candidate or the release it offers. When the notes
  can't be stored, the version is still recorded. The notice doesn't change; the app shows the notes (see
  [The app](#the-app)).
- Only the config can turn checks on or off. A config that is
  ignored as a whole (see [Validation](#validation)) runs no checks, because its `check-releases: false`
  may be what failed.

What a check sends:

- The release check sends your IP address and ctxtra version (in the User-Agent) to GitHub.
- A source check connects to the source's remote with your git credentials, like `source update`. git
  may not prompt there: a key with a passphrase that isn't in your ssh agent fails the check. But an ssh
  agent that asks for approval (for example 1Password) or a hardware key can still ask you to approve or
  touch it when a session starts. Set `check-updates: false` for such a source.

## Bindings and conditions

Bindings are a list with unique names. Their order is the order of content in a session.
Only the user's config decides conditions: a source cannot target sessions.

```yaml
bindings:
  - name: me
    instructions: [~/agent-context/me.md]
  - name: billing
    location:
      dirs: ['~/work/**', '!~/work/clients/**']
      repos:
        - repo: github.com/acme/mono
          subdirs: ['services/billing/**', '!services/billing/legacy/**']
    agents: [claude-code, codex]
    instructions: ['team:billing/*.md']
```

`location`, `profiles` and `agents` are conditions. All present conditions must hold. Inside each list,
any positive entry holds, minus every quoted `!` entry. A missing condition does not limit the binding.
A binding without conditions applies to every session. Empty conditions are errors, not defaults.

### Location

Location has a folder check (`dirs`) and a repository check (`repos` and `repo-sets` together). Either
check can make it hold.
An exclusion affects only its own check. A list with only exclusions holds everywhere but those places.
A bad positive entry matches nothing; a bad exclusion leaves out the binding so it cannot apply wider.

`dirs` entries are absolute or start with `~`. They match the session folder, or the repository's main
checkout, so worktrees elsewhere still match. Symlinks in the fixed prefix are resolved.
Folder comparisons follow the session volume's case rule. If that rule is unknown, positive checks
compare exactly and exclusions ignore case, with a notice explaining it.

`repos` entries are `host/path` patterns or `{repo: PATTERN, subdirs: [PATTERN, ...]}`.
The latter checks both the remote and the folder relative to the worktree top (`.` at its top).
Only negative subdirs mean the rest of that repository. Remote forms compare by the same rule as sources.
Any remote can match. A session outside git does not match a positive repos entry.

Patterns use doublestar globs: `*` stays in one segment, `**` crosses segments, `x/**` includes `x`,
and `{a,b}` selects alternatives. Without `/**`, a folder pattern matches only that folder.
For submodules the main checkout is the submodule. With `git init --separate-git-dir`, it is unknown,
so dirs checks only the session folder. If git does not answer within 3 seconds, the folder counts as outside git.

### Repo sets

A repo set is a named list of repositories, in the form of `location.repos`: patterns,
`{repo, subdirs}` and quoted `!` entries. A team's manifest and the config can both have a `repo-sets`
map. A binding links to a set in `location.repo-sets`: `SOURCE:SET` for a source's set, a bare name for
the config's own.

```yaml
# ctxtra-source.yaml of iam-team
schema: ctxtra/source/v1
repo-sets:
  services:
    - github.com/acme/iam-*
    - '!github.com/acme/iam-sandbox'
    - {repo: github.com/acme/mono, subdirs: [services/iam/**]}
```

```yaml
# the config
repo-sets:
  clients: [github.com/acme/client-*]
bindings:
  - name: iam-repos
    location:
      repo-sets: ['iam-team:services']
      repos: [github.com/me/iam-playground, '!github.com/acme/iam-legacy']
    collections: ['iam-team:base']
  - name: tracker
    location: {repo-sets: ['!clients']}
    mcp-servers: [linear]
```

- A set matches a repository when one of its positive entries matches and none of its `!` entries does.
  A set's own `!` entries only say which repositories are in it.
- `repos` and `repo-sets` are one check: a `!` entry in `repos` removes a repository that a set adds, and
  `'!SOURCE:SET'` leaves out every repository of the set. Moving entries into a set never changes the result.
- The set is linked, not copied: when the team adds a repository to it, sessions there get the binding
  after `source update` accepts the commit, with no change to the config.
- A set lists repositories only. A folder, a `SOURCE:SET` reference or a bad pattern is an error, and the
  set's other entries apply, also in a set that a binding excludes. A set without entries matches nothing.
- A set that can't be read is an error: it doesn't exist, it has an error that leaves it out (an unknown
  key, for example), or its source can't be used. In a positive entry it matches nothing. In a `!` entry it
  leaves out the binding, so the binding never reaches the repositories it excludes, also on a new machine
  before `source download`. A set of a source that is not on this machine does the same, without an error.
- `context explain` names the set and the set entry that matched or left out the session. The session
  message names each set that can't be read, with its binding and what that does to it, among the first
  three errors it names (see [Validation](#validation)).

### Profiles and agents

`agents: [claude-code, codex]` selects those agents, ignoring case. The IDs are the ones setup uses.
An unknown ID leaves out the binding with an error. A subagent has its parent's agent ID.
`agents: ['!cursor']` selects every other agent. `context files`, `context show`, `context explain`
and `mcp status` take `--agent ID`. Without it, bindings with agents do not apply.

`doctor` checks a session in its folder once for each agent that setup set up, with that agent's capacity.
Each session error ends with the agents that have it, such as `(codex)`; errors of bindings that apply to no
agent there have none. Agents whose sessions get the same files, skills and servers are listed together;
otherwise each agent's are listed under its name. With no agent set up, it checks a session of no agent, where
bindings with agents don't apply. `doctor --json` has the list in `sessions`, each with its `agent`, `files` and
`skills`. For each source that the config names but doesn't have, `doctor` adds a notice; see
[Commands](#commands) for `source remove`.

`profiles: [iam]` holds when `iam` is active; `profiles: ['!oncall']` holds when `oncall` is not. Names
are case-sensitive.

### Active profiles

A new session's active profiles come from, in this order:

1. `CTXTRA_PROFILES`, when it is set, even to an empty value: a comma-separated list of names. Spaces around
   names and empty entries are ignored, and a name given twice counts once. An invalid name is an error and is
   left out; the other names apply.
2. The stored selection, `profiles.json` in the state folder: on this machine, outside the config. A file that
   can't be read is an error, and no profile comes from it.
3. Otherwise, no profile is active.

An active profile that no binding uses, a `!` entry included, is an error: likely a typo. The other profiles
still apply.

`ctxtra profile set NAME...` replaces the stored selection. It refuses invalid names and names no binding
uses, lists the names the config uses, and changes nothing on failure. A `!` entry counts as a use.
`ctxtra profile clear` empties the selection. Both refuse to overwrite a selection file they can't read,
and name it. Neither changes the config. `ctxtra profile list` lists every name the bindings use, whether
it is active now, the active selection's origin and the bindings that use each name. It takes `--json`, where
the selection's origin is a notice.

`context files`, `context show`, `context explain`, `doctor`, `mcp status` and the MCP proxy use the profiles a
new session would get. The `context` commands take `--profile NAME`, repeatable, to show a session with only
those profiles active; nothing is stored.

Codex's MCP environment allow-list includes `CTXTRA_PROFILES`, including an empty value, so the proxy
selects the same profiles as the hook. Run `ctxtra setup --agent codex` again for an entry that lacks it;
`doctor` reports the missing variable. Muse clears both processes' shell environment, so both use the
stored selection. Setup does not record a profile variable in Muse's config.

When `ctxtra-follow` is bound, the session's text gives its exact `ctxtra context show FOLDER` command,
with `--agent ID`, one `--profile NAME` per active profile, the session folder in `--exclude-session`, and
`--part 1`. A session with no profile gets a `CTXTRA_PROFILES=` prefix, so a later selection doesn't apply.
Keep those options when following work into another folder or reading another part.

### A session keeps its profiles

A session keeps the profiles it started with, also when the variable or the stored selection changes while it
runs. ctxtra keeps one record per session in `sessions/` in the state folder, named by a hash of the agent and
the session ID, readable by the user only. It holds only the profile names and their origin: files stay live.

| Hook event | Profiles |
|---|---|
| Session start, `/clear` | The current ones; they replace the record. |
| Subagent start | The parent session's record. |
| Compaction, resume | The session's record. |
| No session ID, or no record | The current ones; recorded when there is a session ID. |

When a record can't be read or written, the event gets the current profiles, the session starts, and the
log has the error. Session IDs are the agent's own; ctxtra never guesses them.

- Claude Code, Codex and Copilot give the parent's session ID at subagent start. Copilot uses `sessionId`,
  not its child `agentId`. Resume and compaction keep the record when a hook runs.
- Muse gives the child in `child_session_id` and the native parent in `MUSE_SESSION_ID`; its `session_id` is
  the child's before Muse 1.5, then the parent's. Without a distinct parent ID, its subagent uses the current
  selection. A child's later events keep its own record.
- OpenCode, Hermes and DSH plugins forward `session_id` and `ctxtra_parent_session`. Run setup again for
  those agents to get this behavior. Older plugins without these fields use the current selection.
  `doctor` reports OpenCode protocols below 2, Hermes below 4 and DSH below 2 with the setup command;
  it exits 1 until the plugin is updated. Newer protocols are accepted.
  OpenCode's context callbacks use an existing session record, also after a plugin restart or cache eviction;
  a new child inherits its parent's record. Its `/clear` creates a new session ID and selects profiles anew.
- Antigravity records each `conversationId`, but gives no parent: each subagent takes the current selection.
- Cursor, Pi and Devin use the current selection at every hook event.

With hook slots, the slot that resolves the session start chooses the profiles, and the other slots share
its text. Where an agent keeps the hook's text in its history and runs no resume or compaction hook, there
is no new lookup. Copilot can lose the hook's text at compaction without calling the hook again. Hermes's
default in-place compaction keeps the session ID; rotation mode has not been verified.

A record no hook event used for 30 days is deleted. Sessions start that cleanup in the background at most once
a day (`ctxtra hook --clean-sessions`); a hook never waits for it.

The session message names the active profiles and their origin when a profile is active or has an error, and
lists the profile errors. The log records `profiles`, `profiles_from` and, when they come from the session's
record, `profiles_kept` for every hook event. `context explain`, `doctor` and `mcp status` print `profiles:` at
the top; `context files` and `context show` print it on stderr when a profile is active or has an error. Their
`--json` output has `profiles` with `names` and `from`.

Where a session's profiles can differ from what you expect:

- The MCP proxy can't tell which session it belongs to: it uses the current profiles when it starts. On resume,
  its servers can follow a newer profile than the instructions. After a switch and `/clear`, it keeps the
  servers of the profiles it started with until the session restarts.
- An agent started from another terminal (for example by Orca, Rex or Herdr) uses the current selection unless
  started with `CTXTRA_PROFILES`.
- Agents that don't pass the shell environment to hooks (Muse, IDE agents started from the Dock) see only the
  stored selection.

## Instructions and skills

- `instructions`, `skills` and `skill-dirs` are lists. A binding can also add only MCP servers.
- `instructions` and `skill-dirs` hold paths. Each path is absolute, starts with `~`, is relative to the config's
  real folder, or is a `SOURCE:PATH` reference. `skills` holds skill names; see [Skills by name](#skills-by-name).
- `instructions` and `skill-dirs` support the same doublestar globs as location. Quote patterns in YAML
  and on the command line, for example `instructions: ['agents/**/*.md']` or
  `ctxtra binding add mine --instruction '~/agent-context/**/*.md'`. Skill patterns select folders containing a regular `SKILL.md`, so `skills/**` can select skills
  recursively without selecting their parent folders. A `skill-dirs` folder without a `SKILL.md` is a parent: each
  folder directly in it that holds a `SKILL.md` is a skill, and its other entries are ignored. A `!` folder leaves
  out what it would add: itself when it holds a `SKILL.md`, else the skill folders in it.
- Glob metacharacters in a path are interpreted as patterns; for literal braces use character classes,
  for example `agents/[{]draft[}].md` to select `agents/{draft}.md`. Metacharacters in a resolved parent
  folder (such as the home or config folder) remain literal.
- Entries apply in list order; each pattern expands in lexical path order. Overlapping entries are
  deduplicated at their first position. A pattern with no matches is reported and skipped.
- An entry that starts with `!` leaves out the paths it matches: `instructions: ['agents/**/*.md',
  '!agents/drafts/**']`. It removes what the other entries of the same list add, wherever it is in the
  list. It is a path or a pattern, resolved like the other entries, and is compared with the added paths
  as text: symlinks are not followed. When `~/alias` links to `~/notes`, `!~/alias/x.md` does not leave
  out `~/notes/x.md`. Quote it: YAML reads an unquoted `!` as a tag. For a relative path whose name starts
  with `!`, write `./!name`.
- An exclusion that leaves nothing out is reported, and the binding still applies. A list of only
  exclusions without `collections` in the binding, and an exclusion that can't be resolved (an unknown source, a source that isn't available,
  a path outside the repo source), are errors, and the binding is skipped: without the exclusion, it
  would add more than intended. `context explain` lists the paths that exclusions left out.
- Live glob expansion follows symlinks only when each link and destination pass the trust check.
  Repo-source patterns follow kept links. Directory traversal skips links back to an ancestor folder.
- Each pattern is limited to 10,000 directory entries and operations, with a maximum traversal depth of
  64. A traversal error or exceeded limit skips the whole pattern, with an error.
  Recorded symlink paths under each visited directory count against this budget before its children
  are built. Links outside that directory cost only one index lookup. Named paths check link membership
  without expanding directories.
- Repo-source patterns expand only against the selected commit. `source update` reviews matching files from
  both the old and proposed commits, including newly matched files. Local patterns are expanded live:
  new matching files apply immediately. Use `context files`, `context show` or `context explain` to inspect the result.
- Each file is added once per session, at its first position, and the same for each skill. Two different skills with
  the same name both reach the session and produce a notice.
- `SKILL.md` must start with YAML frontmatter that has a `description`. `name` is optional (default: the
  folder name, or the source's name for a skill at a source's top). Other keys are ignored.
- Each file's text starts with a header that names the file, its binding and which sessions get it. A
  binding without conditions says `for every session`. Others name what their conditions hold in this
  session: the agent, the place and the profiles, for example `for sessions with the profile iam` or
  `for codex sessions in ~/dev/svc/cmd`. The place is the repository, `this repository, ~/dev/svc, and all
  its worktrees`, when the location holds in all of it: a `repos` or repo-set entry without `subdirs`, or a
  `dirs` entry that matches the main checkout, and no `!` entry that can leave out a part of it. Otherwise
  it is the session folder.
- Claude Code, Codex, Muse, Cursor, Copilot, Antigravity, Hermes, DSH and Devin get the file contents and a list of the skills (name, description, path),
  and read a `SKILL.md` when a task needs it. The list says that these skills are not the agent's own: its skill
  tool and slash commands can't load them. Pi gets instruction files as context files and skills as native skills.
  OpenCode gets instruction files in the system prompt and skills as native skills, which its `skill` tool loads.
- Claude Code also gets the skills as slash commands, from the plugin that setup writes to
  `~/.claude/skills/ctxtra/` (`$CLAUDE_CONFIG_DIR/skills/ctxtra/`), which Claude loads as `ctxtra@skills-dir`.
  Its mod runs `ctxtra hook claude-code PluginStart` at session start, with `ctxtra_plugin` in the input, and
  registers a command for each skill in the answer's `skills` (`name`, `description`, `path`). Of two skills
  with one name, the first keeps it and the next is `SOURCE-NAME`, with its source's name in front (its
  binding's outside sources), as Claude Code names the commands of added folders: `/release` and
  `/obs-team-release`. Claude Code's mods take only letters, digits, `_` and `-` in a name, so `-` joins the
  parts where Claude Code itself writes `:`. A command name that the session has already (a built-in, the user's own skill or command, another plugin's) is skipped. Running
  `/NAME ARGS` gives the model the `SKILL.md` text after its frontmatter as hidden context, with `$ARGUMENTS`
  replaced by `ARGS` (or `ARGS` added at the end), and starts a turn. A session without a surface (`claude -p`,
  the Agent SDK) gets no commands. The commands are not Claude's own skills: its `Skill` tool can't load them,
  and their frontmatter has no effect. Setup leaves a folder there that isn't ctxtra's alone, with a warning.

`system-skills` lists bundled skills by name. The available names are `ctxtra` and `ctxtra-follow`.
An absent or empty list enables neither skill. Each listed skill applies to all sessions, in list order,
before skills from bindings. If a binding selects the same folder, the session gets it once.

`ctxtra skill install NAME` writes the skill to `~/.local/share/ctxtra/skills/NAME` (under
`XDG_DATA_HOME` when set) and adds its name to `system-skills`. If the name is already there, the
config stays as written. The command checks the change with staged skill files, including in
`--dry-run`. If writing the config fails, it puts the skill folder back as it was. Remove a name
from the list to disable that skill; no command does it, and the app's Settings screen does. If its files are
missing, `ctxtra doctor` shows the install command.

## Skills by name

ctxtra finds the skills of each source and keeps a map from each skill's name to its folder. A binding names a
skill in `skills`, and ctxtra finds its folder; `skill-dirs` binds folders.

```yaml
skills:                                  # the config's own skills
  deploy: ~/work/tools/deploy
bindings:
  - name: me
    skills: [deploy, 'vercel:vercel-react-best-practices', 'orca:*', '!orca:orca-legacy']
    skill-dirs: ['~/agent-context/skills', 'team:tools/**']
```

- A name entry is `SOURCE:NAME`, a skill of that source, or a bare `NAME` that the config's top-level `skills`
  declares. In a manifest, a bare name is a skill of the same source, and `SOURCE:NAME` is an error.
- An entry is a pattern over names, with `*`, `?` and `[...]`, in name order. `**` and `{...}` are refused.
  Matching is exact. An entry with a `/`, one that starts with `~`, and `.` and `..` are refused with a message
  that names `skill-dirs`: a `/` stays free for a later namespace, such as `SOURCE:plugin/skill`.
- A binding adds its collections' skills first, then its `skills`, then its `skill-dirs`; each folder counts once,
  at its first position. A `!` entry in either key leaves out what both keys and the collections add: a `!` name
  leaves out the folder that takes the name. A list of only `!` entries needs a positive entry in the other key,
  or `collections`. Collections combine their two keys the same way.
- A `!` name that can't be checked, because its source's skill map can't be read, leaves out all the skills of the
  binding or collection, with an error: without it they could add what it removes. Instructions and servers still
  apply.
- A name a source doesn't have is an error in sessions and `doctor`, with close names; the rest of the binding
  applies. When the source has a skill with that name that takes no name, the error gives its `skill-dirs` entry.
- `binding add --skill` and the collection commands refuse an unknown name, and a name they add gets the content
  warnings of its folder's files. `context explain` and `doctor` show the folder each bound name resolves to and
  the skills hidden behind it.

**The config's and manifests' own skills.** A top-level `skills` map declares names: each key follows the
name rule of bindings, and each value is one folder with a regular `SKILL.md`, written literally, without
patterns. In the config it is a path on disk or `SOURCE:PATH`; in a manifest, a folder in the source. The key
doesn't have to match the `SKILL.md` name, which the agent still sees. A broken entry leaves out only itself,
and `source skills` lists it as a warning. A
manifest with a `skills` key, also an empty or broken one, gives exactly those skills, and its source isn't
searched. A manifest that can't be read gives no names; paths into the source still work.

**The search.** A source without declared skills is searched as the skills CLI 1.9.1 (`npx skills add`)
searches a repository, so a name is the one skills.sh shows:

1. A skill at the source's top with a name is its only skill.
2. Known folders, in this order: the top; `skills/`, `skills/.curated/`, `skills/.experimental/`,
   `skills/.system/`; the agent folders of the skills CLI (`.agents/skills/`, `.claude/skills/`,
   `.github/skills/` and 57 more), in byte order; the `paths` of a top-level `skills.sh.json`; then the folders
   of the plugins in `.claude-plugin/marketplace.json` and `.claude-plugin/plugin.json`: the parents of the
   skills each lists, then its `skills/`. A path from these files must start with `./` and have no `..` and no
   `\`; others are ignored.
3. Each known folder is searched three levels deep, the top and plugin folders one level, depth first in byte
   order. A folder with a `SKILL.md` is a skill and isn't searched further. `node_modules`, `.git`, `dist`,
   `build` and `__pycache__` are not entered.
4. Only when that finds no skill that takes a name: the whole source, five levels deep, skills in skills
   included.

A skill's name is its frontmatter `name`, or its folder's name, written as the skills CLI writes it: lower case,
white space and `_` as `-`, other characters than `a-z`, `0-9` and `-` dropped, repeated `-` joined, no `-` at
the ends. `My Skill` is `my-skill`. It doesn't have to match the folder: `vercel-react-best-practices` lives in
`skills/react-best-practices`. Some skills take no name. `source skills` lists each one with why, as a notice,
or as a warning when something is wrong with it (marked *warning* below); `skill-dirs` binds it by folder:

- one hidden behind an earlier skill in the search order with the same name: the first takes it;
- one whose `SKILL.md` a session would refuse, or can't be read (*warning*);
- one whose `metadata.internal` is `true`, `"true"` or `"1"`: its author marks it as a tool for working on
  that repository;
- one under an agent folder that a committed `skills-lock.json` lists: an installed copy;
- one at a source's top without a `name`, and one whose name is empty or longer than 64 characters (*warning*);
- one that only the search of the whole source finds, when the known folders have skills. A repo source's map
  lists them; the search of a live folder doesn't look for them, to keep within its limits.

**Where names come from.** A repo source's map is computed when ctxtra writes a commit to the store (`source add`,
an accepted update, `source download`) and kept with it (see [Store](#store)). Sessions read it offline and
never search a repo source. Until a stored commit has its map, names from that source are errors that name
`ctxtra source download`, and its `skill-dirs` paths still work. Repo-source skill discovery counts linked
paths and the folder entries it checks against the same 10,000-entry limit as live searches.
A `dir` source is searched when a session uses
its names in a binding whose conditions hold, or a command lists them, with the trust rules of patterns: a link
is followed only when the link and its destination pass the trust check. A search lists at most 10,000 folder
entries and reads at most 16 MiB, and a session's searches together list at most 40,000 entries. Over them,
only that source's names are left out, with an error that suggests declaring the skills or using `skill-dirs`.

## Collections

A collection is a named set of what a binding adds: `instructions`, `skills`, `skill-dirs`, `mcp-servers` and
nested `collections`, with patterns and `!` entries as in a binding. A source's manifest and the config can both
have a `collections` map.

```yaml
# ctxtra-source.yaml of iam-team
schema: ctxtra/source/v1
collections:
  base:
    instructions: [docs/conventions/*.md]
  essentials:
    collections: [base]
    instructions: [docs/*.md, '!docs/draft-*.md']
    skills: [deploy]
    skill-dirs: [skills/*]
    mcp-servers: [jira]
mcp-servers:
  jira:
    url: https://mcp.atlassian.com/v1/mcp
```

```yaml
# the config
collections:
  go-kit:
    instructions: [go-notes.md, 'go-style:go/*.md']
bindings:
  - name: iam
    collections: ['iam-team:essentials']
    instructions: ['!iam-team:docs/testing.md']
  - name: go
    location: {dirs: [~/dev/**]}
    collections: [go-kit]
```

| Entry | In a manifest | In the config |
|---|---|---|
| `docs/x.md` | A file in the source | A file relative to the config's real folder |
| `~/x.md`, `/abs/x.md` | Error | A file on disk |
| `SOURCE:docs/x.md` | Error | A file in that source |
| `base` in `collections` | A collection of the manifest | The config's own collection |
| `deploy` in `skills` | A skill of the source | A skill the config declares |
| `SOURCE:deploy` in `skills` | Error | That source's skill |
| `SOURCE:base` in `collections` | Error | That source's collection |
| `jira` in `mcp-servers` | A server of the manifest | The config's own server |

- A binding names a source's collection as `SOURCE:NAME`, and the config's own by its bare name. A
  `collections` entry is a pattern over names: `'iam-team:team-*'` adds each matching collection, in name order.
- A collection adds its nested collections first, in list order, then its own entries, minus its `!` entries.
  A binding adds its collections first, in list order, then its own instructions, skills and skill folders. Each file, skill
  and server counts once, at its first position.
- A `!` entry in a binding's content list removes what it matches from everything the binding adds, its
  collections included. `'!iam-team:team-legacy'` in `collections` leaves out that collection wherever it is
  nested; a file it shares with another collection still comes through that one. A list of only `!` entries
  needs `collections` in the binding: without them there is nothing to remove from.
- A source's server that a collection adds gets the config's name for it, if the config's `mcp-servers` gives
  one with `use`.
- Errors in a collection leave out only the entry: a path that matches nothing, a nested collection that
  doesn't exist, a `!` entry that excludes nothing, an entry that names another source in a manifest. A
  collection with an unknown key adds nothing. Collections that nest each other form a cycle: each adds
  nothing, and the error names them. A pattern in a collection's `collections` matches that collection
  too: `all: {collections: ['*']}` nests itself.
- A binding entry that names a collection the source doesn't have, or a source without a manifest, is an
  error, and the rest of the binding applies.
- Each collection is read once per session, however many bindings and collections nest it, and expanded
  once for each set of `!` entries that leave out collections nested in it. Past 10,000 new expansions
  for one binding's collections, a collection adds nothing, with an error.

## Order and capacity guard

Bindings apply in list order. Each file and each skill is added once, at its first position.
Two distinct skills with the same name both reach the session and produce a notice.

`max-ctx-chars` is a guard against adding too much text, not a trimming setting. It counts Unicode code
points, headers included. Zero or missing means no configured limit. Going over it is an error.
The session still starts with whole files dropped from the end until the text fits; the skill list stays.
The session message, log, `context explain`, `doctor` and `mcp status` report it as an error that names the
bindings of the dropped files, and all but `mcp status` name the files too. Doctor exits 1. In `--json`, each
dropped file is a diagnostic of severity `error`.

## Capacity

Each agent gets a limited amount of text in full, its capacity. Above it, whole files are dropped from the
end, the same way as with `max-ctx-chars`; with both, the lower limit applies. The skill list is never
dropped. Going over it is an error, reported as for `max-ctx-chars`. `mcp status --agent ID` reports that
agent's capacity; without `--agent`, every agent that wouldn't get all of the text.

| Agent | Capacity | How the text gets there |
|---|---|---|
| Claude Code | 360,000 characters, counted in UTF-16 | 40 hooks per event, a part of up to 9,000 each |
| Muse | 360,000 characters, counted in UTF-16 | 40 hooks per event, a part of up to 13,000 bytes each, counted as in the JSON answer, and a summary of up to 2,000; text that isn't ASCII, or has many quotes or backslashes, needs more parts, so fewer files fit |
| Codex | 1,000,000 bytes | one hook with `additionalContextLimit` (250,000 tokens of 4 bytes); Codex 0.145.0 or later |
| Hermes | 1,000,000 characters | a plugin callback per part of up to 9,000 characters, or `hooks.output_spill.max_chars` if lower; the capacity shrinks with it |
| Antigravity | 650,000 bytes | one hook, an injected step per part of up to 40,000 bytes |
| Copilot | 140,000 bytes | one hook |
| Pi, OpenCode, DSH | 1,000,000 characters | one plugin |
| Cursor | 1,000,000 characters | one hook; not measured in full: in the Agent CLI every sampled codeword of 800,000 characters arrived, the desktop app doesn't wait for the hook (see [the guide](guide.md#limits)) |
| Devin | 1,000,000 characters | one hook; not measured |

Characters are Unicode code points; Claude Code and Muse count UTF-16 units, where an emoji or another
character outside the Basic Multilingual Plane counts 2. Copilot counts tokens, and ctxtra counts bytes of
UTF-8 for it: a tokenizer that works on bytes makes at most one token of a byte, so bytes are an upper bound
on the tokens of any text. Copilot passed about 150,000 tokens, and 140,000 bytes leave room for its own
prompt. The bound costs English text, about 140,000 characters fit where about 600,000 would, but no
estimate per character holds for every text: Copilot dropped all of 194,000 characters of short words and
punctuation (`x!x!`). Non-Latin text counts more in the agents that count bytes: a CJK character is 3
bytes in Codex, Antigravity and Copilot. Copilot drops all of the text, without a word, when it doesn't fit
the model's context window; ctxtra drops files before that.
When Copilot compacts a long conversation, ctxtra's text is gone for the rest of the session: Copilot
doesn't run the hook again.

Text that fits one part is given as it is. Otherwise each part starts with a label, `[ctxtra part 3 of 12]`,
and the first one says that the parts are one text, in part order. A file that continues from the part
before starts with `Contents of PATH, continued (part 2 of 4):`. A part ends before a file when little room
is left, else at a line end; a line longer than a part is split between characters.

Claude Code and Muse run the hooks of an event at once. The first one resolves the session and writes the
parts to `~/.local/state/ctxtra/slots/`, readable by you only; the others read them there, so the session is resolved
and logged once. The hook input doesn't tell two session starts of the same session, event and source
apart, for example two `/clear` in a row, or a retry after a start that didn't finish. So the parts are
pinned: a hook that starts within 3 seconds after they were written, or after a hook last read them, uses
them, and a hook that starts later resolves the session again, in a folder of its own. The hooks of one
session start begin within a second or so of each other, so they read one text, never parts of two. The
cost: a second session start within 3 seconds gets the text as it was at the first one, also when a file
changed in between; its log entry says `reused` with how much earlier. Each read starts the 3 seconds
again, so session starts that keep coming less than 3 seconds apart keep getting that first text, however
old it gets. The file stays after the hooks ended: a session start deletes the folders that no hook used
for a minute, never one that a hook used more recently. When the folder can't be written, for example
in a sandbox, each hook resolves the session on its own. Claude Code orders the texts by when the hooks
end, so each hook waits for the one before it, up to 2 seconds; the labels keep the text correct in any
order. Each hook's command says how many hooks its setup has (`--slot 3 --of 40`, and `ctxtra_slots` from
the Hermes plugin), and the text is split into at most that many parts.

A Claude Code or Muse hook without `--slot K --of N`, a Hermes plugin that doesn't send `ctxtra_slots`, and
a plugin that doesn't send `ctxtra_plugin` add nothing, and the log says why: no release writes such a
setup, and without the slot count each hook would get the whole text. `ctxtra hook` ignores command-line arguments it doesn't know, so hooks that a later
version set up still run after a downgrade.

When the binary that a hook runs is gone, Claude Code, Codex, Muse and Devin show `ctxtra: the ctxtra binary
that this hook runs is missing; reinstall ctxtra, or run ctxtra setup --agent claude-code with the new binary`
(with the agent's name) at session start, and Pi shows it as a warning. The other agents add nothing, without
a word. `ctxtra doctor` and the [setup notices](#setup-notices) show the missing binary. Setup leaves a config
alone that has a ctxtra hook changed by hand, and says so, instead of adding a second hook next to it.

## MCP servers

ctxtra gives sessions MCP servers, scoped by folder like instructions and skills.

`ctxtra setup` adds one MCP server named `ctxtra-proxy` to each agent that supports MCP (see [Setup](#setup)). The agent starts it like any local MCP server.
It gives the session the tools of the MCP servers bound to the session folder, and forwards each call.

### Declarations and references

The config declares its own servers in `mcp-servers`. Sources declare theirs in the same map in
`ctxtra-source.yaml`, with `schema: ctxtra/source/v1`. Sources need no manifest for direct file references.
Catalog reads never connect, start commands or fetch content.

```yaml
schema: ctxtra/source/v1
mcp-servers:
  linear:
    url: https://mcp.linear.app/mcp
    notes: Choose the work workspace
```

A server has exactly one of `url` and `command`. Remote settings are `headers`, `secret-headers`, `client-id` and
`scopes`; local settings are `env`, `pass-env` and `secret-env`. Both accept `notes`. Secret declarations list
names, not values. Commands use an absolute program path or an installed name in `PATH`, never a relative path.
Names are 1–20 lowercase letters, digits or `_`, start with a letter, and have neither `__` nor a trailing `_`.
Duplicate names in a declaration map invalidate both definitions.

`ctxtra mcp add NAME URL --header NAME=VALUE --scope SCOPE` writes remote headers and OAuth scopes.
Both flags repeat and preserve each value as text. They do not apply to local command servers.
`ctxtra mcp add NAME --use SOURCE:SERVER` gives a source's server a new name. It writes only `use`;
it cannot be combined with a URL, command or definition flags. It contacts no server and changes no
credentials or approvals. `--dry-run` checks without writing. Adding the same definition or alias
again exits 0 and changes nothing.

A config server's identity is `linear`; a source `work` has `work:linear`. Each has its own sign-in.
Bindings select them with `mcp-servers: [linear, 'work:linear']`. A binding can contain only servers.
Adding a source or a definition alone selects nothing.

Tools keep the unqualified prefix: `work:linear` exports `linear__TOOL`. Repeated selections of one identity
add it once. Two selected identities with the same name keep the first in binding order, with a notice
in the session message, explain, doctor and status. The notice names both and suggests a new name for the
source's server, such as `jira_iam_team: {use: 'iam-team:jira'}`. Doctor does not fail for the clash.
A winner that fails or lacks sign-in or approval never falls back to another account.

The config's `mcp-servers` can give a source's server a new name: `jira_iam: {use: 'iam-team:jira'}`, with no
other key. The server is then served as `jira_iam`, with tools `jira_iam__TOOL`, wherever it comes from: a
binding's `iam-team:jira` or `jira_iam`, a config collection, or a source's collection that adds `jira`. Both
names select one server, served once. Its identity stays `iam-team:jira`: sign-in, approval and `mcp approve`
use that, and a new name keeps the approval. Two entries that `use` one server are both errors, each naming
the other; the server keeps its own name. A `use` of a server the source doesn't declare is an error of the
bindings that select it.

The catalog is loaded on demand. Sessions read the manifests their bindings reference; list, doctor and setup
can enumerate all sources. Repo-source manifests use the accepted commit and store touch/size limits, never a fetch.
`source validate` validates the manifest and references without user config, credentials or network access. A source
used only for MCP servers still participates in source-update notices.

### Approval of repo-source servers

Every repo-source server needs separate machine-local approval before any MCP request, OAuth discovery or local
execution, even a remote endpoint needing no authentication. Until then, and after its definition changes, the
server is an error of the binding that selects it, with its `ctxtra mcp approve` command: in the session message,
the log, `context explain`, `doctor` and `mcp status`, which exit 1. The session keeps its name, so a server with
the same name is never served in its place, and the proxy doesn't start it. `binding add` refuses such a server, as
any binding a session wouldn't get in full, and gives the `ctxtra mcp approve` command to run first; approval
works before any binding uses the server. Accepting a source version is not this approval.
Config and dir-source definitions need no extra approval. Agent-native tool permission remains separate and
comes too late to authorize server startup.

`ctxtra mcp approve REF` shows the origin and operational declaration and asks in the user's terminal, default No.
It connects to nothing and creates no credential key. Login offers the same separate consent before contacting an
unapproved server. Show refuses until approved. Unattended input and `--no-input` cannot grant approval.

Approval covers full identity, source origin and the operational definition: URL, headers, client ID, scopes and
secret names, or argv, environment, inherited-variable names and secret-variable names. Notes, the commit and the
config's new name for the server do not invalidate it. Approval lives separately from sign-in state in a versioned record. An explicit decline suppresses
that definition's repeated summary notice, not its state in diagnostics or any prefix-conflict warning.

Source review shows operational definition changes. Accepting an update is all-or-nothing. A changed endpoint or
command needs approval again, and its old credentials cannot go to the new target. Changing the user's binding can give an unchanged approved server to more folders without another approval. Existing proxies keep their startup
selection and definitions.

`ctxtra mcp revoke REF` withdraws approval, not credentials or provider grants. New connections refuse it. Close
existing sessions to stop their connections; immediate live revocation is not guaranteed. Logout does not revoke
approval. Trusted sources read their manifests live without either commit acceptance or this approval.

### The session's servers

- The proxy's working directory when the agent starts it is the session folder. The proxy resolves bindings for
  it with the same rules and the same config as the hook (the config folder's `config.yaml`), so `dirs`,
  `repos` with `subdirs`, and worktrees work the same. It never asks the agent for roots.
- The servers are fixed when the proxy starts, like the agents' own MCP servers. Changing directory, adding
  folders during the session (for example `/add-dir`), ctxtra-follow and config changes add or remove none.
- On resume, the agent starts the proxy in the folder of the resume command. Claude Code, Codex and Antigravity
  don't run the hook on resume, so after a resume from another folder, the instructions come from the old
  folder and the servers from the new one.
- The proxy offers only tools. It forwards tool lists (titles, annotations and schemas unchanged), calls,
  cancellation and progress, and a server's tool list changes. It doesn't forward a server's instructions,
  prompts or resources, and offers servers no roots.
- The proxy answers the agent's first tool list when every bound server has answered, or at the agent's
  deadline, with the tools of the servers that answered. The deadline counts from the proxy's start and is
  shorter than the agent waits for the list, because an agent that gives up first gets no tools of any server:
  1.5 seconds in Claude Code, 8 in Pi, 10 in the others (Codex waits that long because its entry is
  `required`). A server that answers later is added with a tool list change notification; agents that ignore
  it (Codex) don't get its tools in that session.
- ctxtra's own start, from the proxy's start until it has found the folder's servers, stays under 300 ms; a test
  checks it. Most of it is two git calls in the session folder: about 0.05 s in all on an idle machine, up to
  0.2 s while the agent starts next to it. The rest of the wait for the first list is reading each server's
  credentials (about 0.03 s from the keychain) and the servers' own start.
- A problem never breaks a session: with a broken config, a failing server or no bound server, the proxy starts
  and serves the tools it can, or none, and logs the problem. A server whose tool list has more than 2,000 tools
  or 8 MiB, or that pages without end, is left out. A server that ends during the session is stopped with the
  processes it started, and its tools go.

### Local servers

A local server runs as the proxy's child, in the session folder, in a process group of its own. Its
environment is only: its `env` values, its `pass-env` variables and secret values, and from the proxy's
environment `PATH`, `HOME`, `USER`, `LANG`, `TMPDIR`, `HTTPS_PROXY`, `HTTP_PROXY`, `NO_PROXY`, `ALL_PROXY` (each
also lower case), `SSL_CERT_FILE` and `SSL_CERT_DIR`. Its stderr is dropped: it can hold secrets, and agents show
none of it.

The program must be an absolute path or a name in `PATH`: a relative path could come from the session's
repository. A tool like `npx` still prefers a project's own packages, so a repository can change what such a
server runs.

When the agent closes the proxy's input, or the proxy gets SIGTERM, running calls end, and each local server's
process group gets SIGTERM, and SIGKILL after 2 seconds if any process of the group is still there, also a
server that is still starting. When the proxy is killed, its servers get the end of their input, as when an agent is killed: a server
that exits then stops.

### Network and logs

The hook never uses the network. The proxy connects only to the bound remote servers and their authorization
servers. It logs to ctxtra's log (`$CTXTRA_LOG` or `~/.local/state/ctxtra/log.jsonl`) with the agent's name: its start,
the session folder, the bound servers, the number of config problems (`ctxtra doctor` lists them), each
server's connection, late servers, servers that end during the session and how each local server's process
ended, and its own end. It never logs tool arguments, results, secrets or config
problems as text; a failed call is logged by its kind or code only, because error messages can repeat the
arguments. `doctor`'s last hook runs leave these lines out.

A remote server is reached with streamable HTTP, and with the older SSE transport when that fails. ctxtra
checks every request, not only the configured URL:

- Requests go only to the server's origin. A redirect to another origin is refused, and so is an SSE message
  endpoint on another origin. Tokens and secret headers go only to the server; refresh tokens and client secrets
  only to the authorization server's token endpoint, which never gets a redirect followed.
- HTTPS only. Plain HTTP only to loopback, for a server on loopback.
- Addresses are checked when connecting, so a DNS change can't get around the check. Link-local addresses,
  such as the cloud metadata address `169.254.169.254`, are always refused. Private addresses (RFC 1918, CGNAT,
  ULA) are allowed only when the server itself is on one, and loopback only when the server is on loopback.
- `HTTPS_PROXY`, `HTTP_PROXY`, `NO_PROXY` and `ALL_PROXY` (also lower case) are honored, and the certificates of
  `SSL_CERT_FILE` and `SSL_CERT_DIR` are trusted next to the system's. Through a proxy, ctxtra checks the target's
  addresses as this machine resolves them, and refuses a name that doesn't resolve here unless it is the
  server's own. The proxy resolves the name again: a proxy that resolves it to another address isn't covered.

### Sign-in

A remote server that answers a request without a token with 401 and a Bearer challenge uses OAuth; an older
SSE server is asked with GET. Only `ctxtra mcp add` and `ctxtra
mcp login`, in the user's terminal, sign in; the proxy and the hook never do. Without a terminal, or with
`--no-input`, they fail and change nothing; `--no-login` adds the server without signing in.

Sign-in follows the MCP authorization spec (2026-07-28) for clients:

- Discovery: the server's protected resource metadata, where its 401 says or at the well-known places, names
  the authorization server. Without that metadata, as with Atlassian, ctxtra looks for authorization server
  metadata at the server's origin. The metadata must name the issuer it was found for, offer PKCE with `S256`,
  and use HTTPS for every endpoint.
- Scopes: the server's configured scopes; else those of its 401; else those of its protected resource metadata.
  ctxtra adds `offline_access` when the authorization server lists it, so that it issues a refresh token, and
  the scopes of the last sign-in and of a 403 `insufficient_scope`.
- Client: the user's own app (`--client-id`, and `--client-secret` for its secret), else ctxtra's client ID
  metadata document, else dynamic registration. ctxtra's document isn't hosted yet, so ctxtra registers
  dynamically. A server that offers neither, such as GitHub or Slack, needs the user's own app.
- The browser opens the authorization link (`$BROWSER`, else `open` or `xdg-open`). ctxtra waits for the
  redirect on `127.0.0.1`, on a random port or on `--callback-port`, which is stored for later logins. It
  accepts one redirect with the right `state` and refuses others without ending the sign-in; it waits 5
  minutes. The browser gets a self-contained page that says whether the sign-in succeeded and to go back to
  the terminal. It loads nothing, and it never shows the redirect's values, except the provider's error when it
  is an OAuth error code. With `--no-browser`, ctxtra prints the link and accepts the address the browser ends at, pasted in
  the terminal, for example over SSH.
- The answer's `iss` must be the issuer, and is required when the authorization server says it sends it. The
  token request sends the `resource` parameter. A failed check stores nothing.
- A dynamic registration is reused while the redirect address is the same, and made again for a new one.

After sign-in, ctxtra shows the issuer, the server's notes, and the account when the provider's answer names
one. A second server of the same issuer gets a note before the browser opens: the provider may use the
browser's active account, so a private window helps to sign in with another one. When no refresh token came,
ctxtra says the user signs in again when the sign-in expires.

In a session, a server that needs sign-in at its start has no tools; the proxy reads its state file every 3
seconds and adds its tools once it is signed in (Codex ignores the list change: a new session gets
them). A refresh token that the provider rejects, or a 401 after one refresh, fails the call with `run ctxtra
mcp login NAME`. A 403 `insufficient_scope` records the scopes it asks for, for the next login, and fails the call
the same way.

`ctxtra mcp login NAME` signs in again; for a server without OAuth, or with `--secrets`, it asks for the secret
values again. Use a source server's full reference, for example `login work:linear`. Login does not override a
source server's client ID. `logout REF` deletes local tokens and secret values, including the client secret, but keeps
client registration, callback-port settings and their stored binding, even when the selected config no longer declares
that identity or declares a different target. The provider isn't told. Reauthorization does not reset an agent
conversation or an already-open provider session; start new sessions after account changes. Local processes retain
old environment secrets until they exit. A shorter configured scope list does not revoke previously granted access.

### Sign-in state and missing tools

The session summary counts the selected MCP servers in its first
line, for example `✓ ctxtra added 10 instructions, 2 skills and 1 MCP server`.
An `MCP servers:` list follows the instructions and skills. It isn't grouped: a server from a source has an
identity of the form `SOURCE:NAME`, a server of the config just its name. It shows up to 30 identities in binding
order, then `+N more`. A line after the lists that leave out entries says that the app has them all.
The count includes servers awaiting sign-in or approval, and excludes suppressed identities.
With no selected servers, the summary stays unchanged. The hook reads only local state.

The session summary names each bound server whose state file says it needs sign-in, after an empty line, like
the [notices](#notices):

```text
⚠ linear_work needs sign-in
→ Run `ctxtra` in a terminal for details.
```

The hook reads only the state files: no key, no keychain, no network. A server that no session has tried yet
has no state, and no line. A server that needs approval has its approval line instead. For a remote server, or
one with `secret-env`, that line also says it may need sign-in, since only a request tells whether it uses OAuth.
Deleting the state folder removes both approval and
sign-in:

```text
⚠ iam-team:jira needs approval and may need sign-in
→ Run `ctxtra` in a terminal for details.
```

The proxy records, per session folder, what the last session started there got from each bound server: its
tools in the first tool list, later (too slow for it, or signed in during the session; Codex and Muse don't
get those tools), or none, and why. It also records when it answered the agent's first tool list, and when it
had found the folder's servers (ctxtra's own start). Both count from the proxy's start; an agent that asks for
the list late adds its own wait. A server's time includes reading its credentials (the keychain, or a token
refresh), which the record keeps apart. `ctxtra mcp status [DIR]` shows that record with the folder's servers
and their sign-in state, from local files only:

```text
the last session here (codex, 2026-11-10 14:08:19):
  first tool list after 10.0 s (waits up to 10.0 s); ctxtra's own start took 0.05 s
  linear_work  ready after 0.4 s (reading its credentials: 0.03 s)
  pg  later: too slow for the first tool list, after 15.2 s; this session didn't get its tools
```

"waits up to" is the agent's deadline. A record of an older version has only that. Credential times under 10 ms
aren't shown.

The records are in `~/.local/state/ctxtra/mcp/status`, one per folder, so a session in one folder never changes another's.

The agent learns it too: the proxy's instructions (the MCP `instructions` field, which it sends after waiting
at most half a second for the folder's servers) name the bound servers and say to run `ctxtra mcp status` when
a tool of theirs is missing, and name each server whose state says it needs sign-in. Claude Code shows them in
the system prompt; Codex in the description of the `ctxtra-proxy` server's tools, so only when the session has at least
one of them.
`ctxtra mcp list` and `doctor` show each server's sign-in state and where the key of the credentials is, with the
warning for a key file.

### Credentials

A server's secret values, its OAuth client registration and its tokens are stored in `~/.local/state/ctxtra/mcp`, never in
the config or in an agent's config. ctxtra asks for secret values in the terminal without showing them, or
reads them from stdin, one per line.

| Path | Content |
|---|---|
| `credentials/<server>.v1.age` | The server's credentials, encrypted. `v1` is the format version. |
| `state/<server>.json` | No secrets: binding, whether the server is signed in, and why it needs sign-in. |
| `approval/<server>.json` | Machine-local approval or decline and its versioned operational fingerprint; no credentials. |
| `approval/<server>.lock` | Separate lock for approval writes and reads; never held during credential or network work. |
| `generations/<server>.json` | Secret-free generation marker that keeps pending authorization invalid after removal. |
| `locks/<server>.lock`, `locks/.store.lock` | Locks for changes of one server's files, and for creating the key. |
| `key.json` | No secrets: where the key is, `keychain` or `file`. |
| `key` | The key, only when `key.json` says `file`. |

The folder is readable by the user only (0700), and the files too (0600). Every save replaces the file in one
step and is synced to the disk before ctxtra uses the new values: a failed save fails the command or the
call. Credential readers wait for a writer to finish, including any rollback. Approval readers fail closed without
waiting when an approval write is in progress, so hooks never wait for credential or network work.

The key is an [age](https://age-encryption.org) X25519 key in the OS keychain: the login keychain on macOS, the
Secret Service on Linux (service `ctxtra`, account `mcp-credentials`). Without a usable keychain, the key is the
file `key`, and ctxtra warns that any process of the user can read the credentials then. Only the commands that
set secret values or sign in create the key, and they record its place in `key.json`. Every other command and
the proxy use that place and never create or move the key. When the keychain that holds the key can't be
reached, for example over SSH or without a session bus, ctxtra says so and doesn't fall back to a file. A
file key stays the key when a keychain becomes usable later. The proxy waits for the keychain at most 3
seconds, and on Linux never unlocks a locked Secret Service collection, which would show a prompt. macOS can't
read a locked keychain without a prompt; the login keychain is unlocked while the user is logged in. When the
proxy can't get the key, the servers that need it are left out. When the
key is gone, the credentials can't be read: the next command that creates the key moves them to
`credentials/unreadable`, and their servers need their values or sign-in again.

Each credential record binds full identity, source origin and canonical URL or exact command line. A mismatch sends
nothing and needs new authorization or secret values. Config records have an empty origin. Repo-source origins use the normalized repository address,
local repo paths use their real path, and dir origins use the real folder. Commit is excluded.
Renaming a source or replacing its origin requires new credentials.
No command copies rotating refresh grants between identities.

Server declarations with the same identity, origin and target share credentials. Use different names or
source aliases for separate accounts. Add rejects a conflicting stored binding before changing config, secrets or
callback settings. For a matching stored binding, add reuses the shared record without starting authorization, and
reports that reuse. It asks only for declared secret names the record has no value for, and merges them into the
record under the generation check. It never replaces stored values or tokens. Without those values, for example with
`--no-input` or empty stdin, add fails and changes nothing. A retained registration alone is not reported as usable
credentials. Add rejects explicit client-secret or callback-port changes; use login after declaring the definition
to change shared credentials. Login alone can replace a conflicting binding after explicit terminal consent
explaining the shared effects.
Binding and generation checks run under the same identity lock as the credential write, so an intervening sign-in
cannot be silently replaced. Add keeps that lock while writing config, then saves secret settings only if the config
write succeeds. If the settings save fails, it restores the previous config; a failure to restore it is reported.
Login stages requested secret values until all prompts and OAuth succeed, then saves them with the new tokens in one write. Cancelling or failing replacement leaves the old credential record unchanged.
A versioned, secret-free generation marker survives removal. It invalidates pending authorization even when no
credentials existed yet or the removed legacy record had generation zero. Generations never move backwards,
even after removal and re-addition or when the clock does not advance. Markers do not count as stored credentials.
An interrupted authorization can be retried with login, not add. A definition saved before OAuth fails remains;
command success alone is not proof of a completed sign-in. Human-readable server descriptions, notes and sign-in
metadata escape terminal control characters. JSON catalog output preserves the metadata values.

Removing a config server deletes its credentials and reports dangling bindings. A source's server definitions are
read-only to mcp remove. Removing a source also removes the binding entries that use its servers, and the config's
servers that `use` them (see Sources and trust). It prints the cleanup command and keeps the source's credentials for explicit
cleanup.
`mcp remove SOURCE:NAME` can delete leftover credentials once that
identity is undeclared in the config. Existing sessions can still use those credentials until restarted.
It is not provider-side grant revocation. Logout without a stored credential record only advances cancellation
history and clears local sign-in state. It does not create a placeholder binding.

Sessions in every agent refresh a server's tokens at the same time safely: a refresh holds that server's lock
while it reads the credentials again, asks for new tokens and saves them, and other sessions wait for it and
use the new tokens. Reads of credential generations and usable tokens take shared locks and retain the cached
encryption key. They do not create authorization markers. An unexpired token without a refresh grant stays usable
until its expiry. Refresh attempts and credential or sign-in state changes take the exclusive lock.
The locks use `flock`, which can be unreliable on a network home folder (NFS).

The hook never reads the credentials or the key. Like the agents' own MCP sign-ins, the credentials protect
against backups, sync tools and casual reads, not against the user's own processes: any process of the user
can read the key, through the keychain's command-line tool or the key file.

The file names, the format version in them, the lock paths and the state file's meaning are a contract between
ctxtra versions, so sessions of an older and a newer ctxtra can refresh the same server. Within a format
version, ctxtra only adds fields and keeps the fields it doesn't know. An older ctxtra that finds credentials in
a newer format fails that server's calls with an upgrade hint, and changes nothing.

### Setup

`ctxtra setup` always adds the entry to each MCP-supported agent it sets up, even with no servers in the
config or sources. A server bound later reaches the next session without another setup, with one exception:
Codex passes the proxy only the variables in its entry's `env_vars`, so a local server with a new `pass-env`
variable needs `ctxtra setup --agent codex` again. The Codex session message, the setup notices and `doctor` say
so; the hook reads only Codex's config file for it. Setup never copies
the user's servers into agent configs. `--remove` removes the entry.

| Agent | File | Entry |
|---|---|---|
| Claude Code | `~/.claude.json` (`$CLAUDE_CONFIG_DIR/.claude.json`) | `mcpServers.ctxtra-proxy: {type: stdio, command, args}` |
| Codex | `~/.codex/config.toml` (`$CODEX_HOME`) | `[mcp_servers.ctxtra-proxy]`: `command`, `args`, `env_vars`, `startup_timeout_sec`, `required`, between marker comments |
| Cursor | `~/.cursor/mcp.json` | `mcpServers.ctxtra-proxy: {command, args}` |
| OpenCode | `~/.config/opencode/opencode.json` | `mcp.servers.ctxtra-proxy: {type: local, command, pool: false}` |
| Pi | `~/.pi/agent/mcp.json` | `mcpServers.ctxtra-proxy: {command, args}` |
| Muse | `~/.config/muse/settings.json` (`$XDG_CONFIG_HOME/muse/settings.json`) | `mcpServers.ctxtra-proxy: {type: stdio, command, args, mode: optional, env}`; top-level `schema_version: 1` when absent |
| Antigravity | `~/.gemini/config/mcp_config.json` | `mcpServers.ctxtra-proxy: {command, args}` |

Muse clears the environment of hooks and MCP servers. Setup records the four `XDG_*` values in its hook
commands and MCP entry. Both processes then find the same folders as the shell that ran setup. `doctor`
reports a recorded value that differs from the current shell, with `ctxtra setup --agent muse` to refresh it.
Setup refreshes an existing proxy entry even when missing source content leaves no server catalog to load.

Muse's MCP entry also copies setup-time `CTXTRA_LOG` and `CTXTRA_NO_UPDATE_CHECK` when set.
Setup expands `~` and makes the log path absolute. Setup owns these keys and the four XDG keys inside `env`,
and keeps user-added keys. It does not copy secret `pass-env` values, proxy or certificate variables,
or Linux Secret Service variables. Use explicit non-secret `env` settings or encrypted `secret-env`
declarations for local servers. Start a new session after signing in. Hooks use the log in the state folder.
Background checks inherit the hook's XDG values.

Agents write these files themselves too (Claude Code often writes `~/.claude.json`): when a file changes
between setup's read and its write, setup makes its edit again on the new content, so the agent's change stays.

The command is the ctxtra binary and its arguments are `mcp proxy AGENT`. Setup owns only the keys in the table
and keeps every other key the user adds to the entry, such as an approval setting. An entry named `ctxtra-proxy`
that doesn't run `ctxtra mcp proxy` is the user's: setup and `--remove` leave its file alone and say so.

Earlier versions named the entry `ctxtra`. Earlier setup entries are not served; run setup again.
Setup renames it to `ctxtra-proxy`, in its place and with the keys the user added (in Codex, with its tables
and markers too). When both names are there, setup removes the old entry. `--remove` removes either. An entry
named `ctxtra` that doesn't run `ctxtra mcp proxy` is the user's, and setup leaves it alone.
Setup keeps existing native provider entries, so an agent can show both native and ctxtra tools for the same provider.
Agent tool permissions are separate from connection approval. An entry-wide allow rule covers servers bound later.
A short-prefix rule can match different source identities and accounts in different folders; use the full identity
in `ctxtra mcp status DIR` to check which server a folder selects.

In Codex, the entry is a block between `# >>> ctxtra MCP proxy` and `# <<< ctxtra MCP proxy` lines. Setup
rewrites only its own keys' lines in the block, and keeps the rest of the file byte for byte. `--remove` removes
the block, keys you added to ctxtra's table after it, and `[mcp_servers.ctxtra-proxy.*]` tables. Before it writes,
it checks that the new file is valid TOML and says the same as the old one but for those keys; otherwise it
changes nothing, because Codex refuses an invalid config. Codex starts MCP servers with an allow-listed
environment, so `env_vars` lists the four XDG folder variables, `CTXTRA_LOG`,
the Secret Service's (`DBUS_SESSION_BUS_ADDRESS`, `XDG_RUNTIME_DIR`), the proxy and certificate variables, and
every local server's `pass-env` names. `startup_timeout_sec` is 30, and `required = true`: Codex waits about 1
second for an optional server's tools, and for a required one up to `startup_timeout_sec`. A required server that
can't start stops the Codex session, so a moved or deleted ctxtra binary does too, until `ctxtra setup` runs again;
the setup notices report it.

OpenCode's entry isn't pooled, so its shared service starts one proxy per session folder.

The entries, the keys setup owns, and the arguments of `ctxtra mcp proxy` are part of the setup contract (see
[Setup compatibility](#setup-compatibility)): every later version accepts them, and the proxy ignores arguments
it doesn't know.

The setup notices and `doctor` report the entry:

| When | Notice |
|---|---|
| A hook setup is missing its proxy | `claude-code: the ctxtra MCP proxy is missing; run ctxtra setup --agent claude-code` |
| The entry runs another binary | `claude-code: the ctxtra MCP proxy runs /usr/local/bin/ctxtra, not this ctxtra (/opt/homebrew/bin/ctxtra); to switch, run ctxtra setup --agent claude-code` |
| The entry is gone from its file | `claude-code: the ctxtra MCP proxy is gone from ~/.claude.json; if that wasn't on purpose, run ctxtra setup --agent claude-code; ...` |
| Codex's entry doesn't pass a local server's `pass-env` variable | `codex: the ctxtra MCP entry doesn't pass DBHOST to the proxy; run ctxtra setup --agent codex` |
| The entry has its old name | `claude-code: the ctxtra MCP proxy has its old name ctxtra; run ctxtra setup --agent claude-code` |
| An entry named ctxtra-proxy isn't setup's | `~/.claude.json: the MCP server ctxtra-proxy doesn't run ctxtra mcp proxy; rename or delete it, then run ctxtra setup --agent claude-code` |

### Security

ctxtra holds the sign-ins of many services, the most sensitive data it keeps. What protects them, and what
doesn't:

- **Folder scoping prevents mistakes; it isn't a security boundary.** A binding decides which servers a
  session gets, so an agent doesn't use the wrong account by accident. An agent with a shell can still run
  `ctxtra mcp proxy` in another folder, or run `ctxtra mcp` commands, and use every server of the config.
- **Any process of the user can read the credentials,** through the keychain's command-line tool or the key
  file. With the key in the keychain, encryption protects them from backups, sync tools and casual reads, as
  the agents' own sign-ins are. With a key file, a backup or sync of `~/.local/state/ctxtra/mcp` holds the key too, and
  whoever gets it can read every credential.
- **The proxy sees every call and its result,** and forwards them. It logs neither: only which servers
  started, how they ended, and failed calls by their kind or code, with URLs cut to their origin.
- **Credentials stay on their origin** and go only over HTTPS, or plain HTTP to a server on loopback: see
  [Network and logs](#network-and-logs).
- **Local servers get little of the agent's environment:** their own variables, the fixed base set, and the
  variables they name in `pass-env`. A token in the agent's environment reaches a server only when that
  server names it, or when it is part of a base variable, such as a proxy URL with a password. They run in the session folder, and a tool like `npx`
  can run code of the session's repository.
- **`ctxtra mcp show` prints a local server's stderr** in the terminal, which can hold secrets. An agent that
  runs it reads that output. `ctxtra mcp status`, which the proxy's instructions point agents to, shows only
  a server's origin or program name, never a URL's path, its query or a command's arguments.
- **Repo-source servers need local approval.** A source catalog can declare programs. The proxy runs them only
  after explicit machine-local consent to the operational definition. Bindings, in the user's config, and source
  collections select servers but cannot declare or override them. Config and dir-source definitions do not need
  this extra approval.
- **A problem in the proxy never fails a session:** a broken config, a failing server or missing credentials
  cost the tools they concern. Only a proxy that can't start at all, such as a moved ctxtra binary, stops a
  Codex session, whose entry is required.
- **ctxtra's client identity.** When ctxtra's client ID metadata document is used, it is the identity that
  authorization servers show and trust for ctxtra, and whoever controls its domain controls that identity.
  Until the domain exists, ctxtra registers itself with each authorization server instead.

### Tool names

A session sees each tool as `<server>__<tool>`. The name uses only `A-Z`, `a-z`, `0-9` and `_`, and is at most
38 characters: Muse shortens longer tool names and then can't call them, and the strictest model APIs allow 64
characters, of which Claude Code and Pi use 19 for `mcp__ctxtra-proxy__` (Pi writes `mcp__ctxtra_proxy__`).

- A server name is 1 to 20 characters of `a-z`, `0-9` and `_`, starts with a letter, and has no `__` and no `_`
  at the end.
- A tool name that has other characters, or makes the whole name too long, is shortened: other characters become
  `_`, the name is cut to fit, and `_` and 6 hex digits of a SHA-256 hash of the server and the tool name are
  added. The cut never goes into `<server>__`.
- The name depends only on the server and the tool, so it is the same in every session, agent and machine, and
  the agents' permission rules keep working. Only when two names in one session would be equal, the shortened
  ones get longer hashes: 10 digits, then up to 16.
- A shortened tool's description starts with its server and its own name: `[gh: create-issue] Create an issue.`

| Server | Tool | Session sees |
|---|---|---|
| `linear_work` | `list_issues` | `linear_work__list_issues` |
| `gh` | `create-issue` | `gh__create_issue_ef677c` |

## Setup compatibility

What `ctxtra setup` writes is a contract between the agents and the `ctxtra` binary: the hook entries
(events, matchers, command lines, the slot count, timeouts, other keys such as `additionalContextLimit`), the
plugin files (the events they send, their input fields, the answer fields they read, their constants), and the
arguments of `ctxtra hook`. A new version changes only the binary, and the binary keeps serving every setup
that a released version wrote with what that setup was promised.

This release starts the contract over. Entries from earlier releases are not served, including entries for
agents whose names did not change. Run `ctxtra setup` again. Setup recognizes earlier entries by their
commands and replaces them, so an agent never runs both. `doctor` reports each earlier entry with its
`ctxtra setup --agent NAME` command and exits 1. The earlier state in `~/.ctxtra` is not read or
converted; the folder can be deleted once every agent is set up again.

Agent IDs are `claude-code`, `github-copilot` and `hermes-agent`; the earlier names `claude`, `copilot` and
`hermes` are not aliases. `codex`, `cursor`, `opencode`, `pi`, `antigravity`, `devin`, `muse` and `dsh` keep
their names. These IDs apply to `--agent`, `ctxtra hook` and `ctxtra mcp proxy`, and to `import native --start`.
Setup writes `--setup-version=1` in hook and proxy commands and marks managed plugins with that version.
Commands without the marker add nothing. Contract and upgrade fixtures start with these setups.

From this baseline, an upgrade keeps existing setups working with the same capacity. New features may need another
`ctxtra setup`; a capacity increase may need it too. In either case, the release notes explain when to
run setup, and `ctxtra doctor` reports what the existing setup is missing. In Codex, changing the hooks
also requires trusting them again.

The MCP entry (see [MCP servers](#mcp-servers)) and the arguments of
`ctxtra mcp proxy` are part of the contract too.

Answers only grow: fields are added, never renamed or given a new meaning, and a field that a released setup
reads is sent while that setup is supported. The hooks and plugins ignore fields they don't know. The
arguments and event names that a released setup sends are accepted forever, and `ctxtra hook` ignores
arguments it doesn't know, so an older binary still runs a newer setup.

### Guided onboarding

`ctxtra onboard` is the interactive getting-started flow. It previews the hook file changes
and asks before installing hooks (with the same backups and agent detection as `ctxtra setup`),
explains and offers each bundled skill that isn't installed and enabled, then offers instruction
import if no binding adds instructions yet.
When the ctxtra skill is installed and enabled and an installed agent can be started, it asks whether to
start one and lets the user choose among available agents. Import uses the same backups,
prompt and launcher as `ctxtra import native --start AGENT`. Declining a step leaves it unchanged.
Declining hook installation stops onboarding before any changes. Horizontal rules separate
the remaining steps from the preceding output. The list of files is shown once, before the question, and what to do
in Codex once, after the setup. Unless it starts an agent, onboarding ends by saying that ctxtra is set up and that
`ctxtra` opens the app. EOF never accepts a question. Rerunning
onboarding skips skills that are already installed and enabled.

Onboarding requires terminal input and output and rejects `--no-input` before making changes.
Scripts and agents use `setup`, `skill install` and `import native` separately. `setup` remains
non-interactive and prints pending commands plus a pointer to guided onboarding.

### Setup notices

After every command that runs, but `hook`, `setup`, `onboard`, `doctor`, `source validate`, `check-updates`, `help`, `version` and `completion`, ctxtra
prints a line on stderr for each setup that needs you, with the command that repairs it. Agents whose hooks or MCP
entries run the same missing or other binary share one line and one command. `--help`, usage
errors, a command run with `--dry-run` and a `source` command that fails print none: they change nothing,
and the notices would. The lines never change the exit code; `doctor`
shows the same lines under each agent instead:

| When | Notice |
|---|---|
| The binary in the setup is gone | `claude-code runs ~/Downloads/ctxtra-0.3/ctxtra, which doesn't exist; run ctxtra setup --agent claude-code` |
| The setup runs another binary | `claude-code and pi run /usr/local/bin/ctxtra, not this ctxtra (/opt/homebrew/bin/ctxtra); to switch, run ctxtra setup --agent claude-code --agent pi` |
| An earlier release set it up | `claude-code: 80 hooks in ~/.claude/settings.json are from an earlier ctxtra; run ctxtra setup --agent claude-code`, `cursor: sessionStart hook 0:0 in ~/.cursor/hooks.json is from an earlier ctxtra; run ctxtra setup --agent cursor`, `pi: the ctxtra MCP proxy entry is from an earlier ctxtra; run ctxtra setup --agent pi` |
| Part of the setup is missing | `claude-code: SessionStart has 3 of the 40 ctxtra hooks; run ctxtra setup --agent claude-code`, `dsh: the patch row that loads ctxtra's plugin is missing; run ctxtra setup --agent dsh`, `claude-code: ctxtra's plugin, which offers the skills as slash commands, is missing from ~/.claude/skills/ctxtra; run ctxtra setup --agent claude-code` |
| The Hermes plugin isn't enabled | `hermes-agent: the ctxtra plugin is installed but not enabled; run hermes plugins enable ctxtra` |
| A setup is gone from its file | `claude-code: ctxtra's hooks are gone from ~/.claude/settings.json; if that wasn't on purpose, run ctxtra setup --agent claude-code; if it was, ctxtra setup --remove --agent claude-code stops this notice` |
| An agent was found since the last setup | `cursor: found since the last ctxtra setup; to add ctxtra to it, run ctxtra setup --agent cursor` |

Hooks of an earlier release are one line for each file, with how many there are; a single hook keeps its
position (group:handler). `doctor` adds how many each event has, for example
`80 hooks in ~/.claude/settings.json are from an earlier ctxtra (40 SessionStart, 40 SubagentStart)`.

A new agent is told about once: ctxtra then adds it to `detected` in `~/.local/state/ctxtra/setup.json`, unless a setup
is running or the file can't be written, and then tells again next time. `doctor` still lists it as not set
up. Each command names its agents, so a repair doesn't set up agents you left out, and a command that changes
Codex's hooks says that Codex will ask to trust them. The binary isn't compared when this ctxtra runs from a
temporary folder (`go run`). Apart from that record, the notices only read files: regular files of at most
16 MiB, so a FIFO or a huge file in place of a config is one line that it can't be checked, never a command
that hangs.

`setup` records in `~/.local/state/ctxtra/setup.json` where it set up each agent (`installed`, by config path, until
`setup --remove` removes it), and every agent it found (`detected`, also those left out with `--agent`). The
notices use it to tell a setup that is gone from one that never was, and to find new agents (and add the ones
they told about to `detected`): without the file there are no such notices, and a broken one is one notice, `~/.local/state/ctxtra/setup.json is unreadable: notices
about new or removed setups are off until the next ctxtra setup`. `doctor` reports a broken one as an error under
`hooks:`, `ERROR: ~/.local/state/ctxtra/setup.json: …: which agents ctxtra set up isn't known; ctxtra setup writes it again`, and exits 1.
The file never decides a change of an
agent config. One setup runs at a time (`~/.local/state/ctxtra/setup.lock`); `--dry-run` doesn't write the file. When
setup can't write it, setup fails with exit code 1, and the config changes it made stay.

## Validation

Every mistake is an error, reported in the session message where available, the log, `context explain`
and `doctor`. Doctor exits 1. The session message counts the errors and names the first three, each on a line
that starts with ⚠: first those about a profile, a source that can't be read, a repo set or a server to approve,
then the others as `doctor` writes them, with their file and line. Another line counts the rest, and a last one sends
the user to the app. The lines name no commands; `doctor` does. Each is one line of at most 240 characters, with
control characters escaped. A longer line is cut before its end, which says what is left out; a name too long to repeat there is
left out of it ("the binding is left out"). `doctor` and the log have the whole text. A bad entry leaves out the smallest usable part:

| Error | Left out |
|---|---|
| Wrong schema, invalid YAML, several documents, anchors, aliases or merge keys | The whole file. |
| Duplicate key | The part containing it. |
| Unknown config key | That key. |
| Broken source or unusable lock | Its source content. |
| Broken binding, unknown agent, invalid profile or empty condition | The binding. |
| Duplicate binding name | Both bindings. |
| Missing file, unmatched pattern, unknown source or path leaving a source | That entry. |
| Broken positive location entry | It remains and matches nothing. |
| Broken negative location entry | The binding. |
| Repo set that can't be read | In a positive entry, nothing: it matches nothing. In a `!` entry, the binding. |
| Repo set entry that isn't a repository, or a bad pattern | That entry; the rest of the set applies. |
| Untrusted file or unsafe symlink | The file. |
| Manifest containing sources or bindings | The whole manifest. |
| Unapproved repo-source MCP server | The server. |
| Over capacity | The session gets what fits and reports the error. |
| Invalid name in `CTXTRA_PROFILES` | That name. |
| Stored profile selection that can't be read | The stored selection. |
| Active profile that no binding uses | Nothing: the other profiles apply. |

Text values must be YAML strings; a number or boolean where text is needed is an error that says to quote it.
YAML 1.2 words such as `on` and `no` are strings. Quote entries starting with `!`; YAML tags are errors.
Missing local source folders are not errors. Same-named skills or servers are notices.
A command that would write an error exits 1 and changes nothing.

## The app

Bare `ctxtra`, with no command and no arguments, opens a full-screen terminal app when stdin and stdout are
terminals, `--no-input` isn't set and `TERM` isn't `dumb`. Otherwise it prints the root help and exits 0.
ctxtra doesn't look for agents in the environment: agents run `ctxtra help`. A config or lock that can't be
used doesn't stop the app. The app prints no setup notices when it exits.

- First screen: Get started while setup set up no agent, with a config or without; Sources otherwise.
- Shell: a header with the folder ctxtra started in, its repository (its main remote), the active profiles,
  the version and a newer release that the last check found. A menu in the order Sources, Bindings,
  Context, MCP servers, Browse · Settings, Doctor, About. Get started is first, above Sources, in a run that opened on it or read
  a state with no agent set up, until the app quits; otherwise it isn't in the menu. Profiles is hidden from
  the menu and navigation. A key bar shows the keys of what has the keyboard. Violet cursor bars blink
  in the menu or main screen while that pane has the keyboard, except with `NO_COLOR`.
- The menu counts what needs the user on each screen: Sources' and MCP servers' items, the agents found
  since the last setup on Settings, and the problems on Doctor. About has an arrow when the last check found
  a newer release.
- Keys: arrows or `j` and `k` move, `tab` moves between the menu and the screen, `enter` opens, `esc` goes
  back or closes a dialog without its decision, `?` shows every key, `ctrl+r` reads the state again (one read
  at a time), `q` quits. `ctrl+c` quits also while a text field has the keyboard, where `q` is typed.
- Scroll keys: every view that scrolls text takes arrows or `j` and `k` for a line, `ctrl+d` and `ctrl+u`
  for half a page, and `g` and `G` for the top and the end. Where the arrows select a row, on Context,
  Bindings and MCP servers, they scroll only past the first or last row, if at all, and the other keys scroll
  the text. Browse's list moves by half a page with `ctrl+d` and `ctrl+u`. A dialog that confirms only once
  all of its text was shown doesn't count what `G` skipped: its confirm key shows that first.
- Quitting while the app writes (setting up an agent, running a fix, updating ctxtra, any change a screen makes) waits for
  the write: the app shows what it is finishing, ignores keys, and exits when the writes end, or after 10
  seconds if one is stuck. Keys after a quit start nothing. When the app ends, it cancels background reads
  and checks.
- Decisions are dialogs over the dimmed screen that show what changes before anything is written. Each
  dialog has its own key bar at its bottom with the keys that work in it; the key bar of the screen under it
  is dimmed with the screen.
- Size: at least 90×26. A smaller terminal shows only `make the window at least 90×26`. Then only `ctrl+c`
  works, and `q` while the menu has the keyboard. The app continues on the screen it was on when the terminal
  grows.
- Look: the app paints its own background with the colors of ctxtra.dev, dark or light from the background
  color the terminal reports (dark when it doesn't answer): stone grays, the site's dark teal for borders,
  keys and counts, violet for the selection, the focus and the main button, and amber for warnings only. With `NO_COLOR`, it writes no colors and marks the
  selection in reverse video.
- Text from sources, agent files, the log, server definitions, releases and the folder's name and remotes
  is shown with control and format characters escaped, as the CLI shows it. In a single-line field, line
  breaks and tabs are escaped too.
- Network: opening the app reads only local files, and starts the update checks that are due in a separate
  process, as a session does (see [Update checks](#update-checks)). While it is open, it reads the state
  file every two seconds and reloads when a check has recorded new results. About checks for an existing GitHub star through signed-in
  `gh` in the background, at most once per app run. Other screens start no background checks. Git and ssh
  never ask for input in the app terminal. Reviewing, checking and downloading a source, updating ctxtra and
  starring it use the network, each when the user asks.
- Sources: a table of the config's sources (an icon for the state, the name and the bindings) and a card for the selected one: its commit, what its
  manifest gives, the bindings that use it and its update or failed check, from the data `source list
  --json` has. The bindings are those that name the source, also through the config's skills, servers and
  collections: the lookup that `source remove` uses. The table cuts them with `+N`; the card lists all. The menu counts an update to review, a source
  that needs a review before it is used, a failed fetch, a dir source to trust or trust again, and an
  accepted commit that isn't downloaded. `enter` or `r` reviews a repo source, `c` checks it now (not a rev
  source, nor one whose lock entry isn't what the config says), `t` trusts a dir source, `D` downloads the
  accepted commit, `s` lists the source's skills with their descriptions and the notices and warnings of
  `source skills`, read from local files only. `x` opens a dialog that lists what `source remove` takes out; confirming removes exactly
  that, and when the config changed meanwhile it removes nothing and shows the new list. The app doesn't
  add sources.
- Browse: what the sources that this machine can read offer, read from local files when the screen first
  shows and again after each read of the state. Sources that can't be read aren't listed. For each source in
  config order: its manifest's collections, the skills of its skill map that take a name, its servers and
  its manifest's repo sets, then its `.md` files in path order, at most 1,000. A source with more files, or
  more than 40,000 folder entries, is listed up to there, and the screen says so. A file's title is its
  first Markdown heading in its first 4 KiB, a skill's its description, a server's its `notes`. The
  card under the list shows a file's first 3 lines with text, after a front matter, a collection's text as
  its manifest writes it, the item's type and source, a server's address or command, a repo set's
  entries, and the bindings that use the item. Files that a
  repository keeps for itself are hidden until `h`: a readme, license, changelog, contributing guide, code
  of conduct, security policy or agent instruction file (`AGENTS`, `CLAUDE`, `GEMINI`) in any folder,
  matched in any case with or without an extension, and anything in `.github`. Each item shows the
  bindings that use it, resolved as on Bindings; a repo set shows the bindings whose `repo-sets` entries
  name it. `/` opens the search: an item matches when each word is in its name, path, title or source, in
  any case. Items that match without their title come first. `esc` clears it. `t` shows one kind. `enter` previews a file or a skill's `SKILL.md`, up to 256
  KiB, or a collection's text. `a` adds the item at the end of a binding's list, changing only that text: `SOURCE:PATH` to
  `instructions`, with glob characters escaped, and `SOURCE:NAME` to `skills`, `collections` or
  `mcp-servers`. A binding that already uses the item, or whose text the app can't change, can't be
  chosen. When the changed binding still wouldn't add the item, such as for a `!` entry that leaves it out,
  nothing is written and the dialog says why. A server that needs approval isn't added: the dialog opens its approval on MCP servers. Repo sets
  can't be added: they change where a binding applies, not what it adds.
- Bindings: a table of the config's bindings in config order (an icon for the state, the name, the counts
  of the files, skills and MCP servers it adds, and the sources it uses, as Sources finds them) and a card
  for the selected one. The icon is `✕` for a binding that an error leaves out, also one found while
  resolving it, such as a `!` repo set that can't be read; `!` for one with errors or warnings; and `✓`
  otherwise. The card shows the binding's errors and its MCP server conflicts as warnings, then "Raw YAML:",
  its text as the config has it, comments included; "Targets:", its conditions one entry per row with the
  entries of the repo sets it links to; and "Context:", what it adds where its conditions hold: the files,
  skills and servers, as doctor resolves each binding alone, from the folder ctxtra started in, each with its
  source, blank for a file on disk or a server of the config. A binding that an error leaves out adds
  nothing. A file that `max-ctx-chars` leaves out is listed and is an error. The card scrolls with the
  scroll keys but the arrows, which select a binding. `x` opens a dialog with the binding's text; confirming removes it as `binding remove` does, and when
  its text changed meanwhile it removes nothing and shows the new text. `r` opens a field with the name;
  `enter` renames the binding as `binding rename` does, and its error keeps the dialog open. `e` opens the binding's
  YAML without its name, alone in a temporary file, in `$VISUAL`, else `$EDITOR`, else `vi`, and hands it the
  terminal. A shell reads the variable, so it can have arguments. When the editor ends, a dialog shows the
  change, and `enter` writes it with the checks of `binding add --replace --file`: an error writes nothing and
  stays in the dialog, where `e` opens the editor again with the user's text. The text is written as typed,
  comments included, under the binding's name line; the comments above the binding stay. YAML that doesn't
  fit there, such as a flow map, is an error. When the binding's text changed meanwhile, nothing is
  written, and the dialog says so and shows the change from the binding as it is now. An unchanged file and
  an editor that fails write nothing. A binding whose text can't be found in the
  config, such as one in a flow-style list, has none of these keys. The menu counts nothing on Bindings: Doctor
  counts the errors.
- Review: the review of `source update` as data, the same items: the header and its notes, what the
  commit changes besides files, the files the bindings use with their warnings, the diff of the selected
  file with warnings under their lines, and the changed files no binding uses (`f`). The dialog takes the
  whole terminal but a margin. It has a list (Overview, then the files) and a pane that shows the selected
  item: the header, its notes and what the commit changes, or the file's diff. The pane is beside the list
  from 110 columns, below it otherwise. `tab` moves the focus between them, and the focused one is marked:
  in the list `↑` `↓` select, in the pane they scroll it, as do the other scroll keys; `n` `p` select
  in both. Each scrolls on its own: a file's diff is read when it is shown, and only visible lines are
  drawn. Long lines wrap and keep every character; tabs show as spaces. The fetch runs with a spinner;
  `esc` stops it. A failed fetch shows the error and that git can't ask for passwords here.
- Accept and dismiss: `a` accepts a complete review only, and only while the config and the lock entry are
  as the review read them; otherwise it writes nothing and says to review again. After an accept the store
  is cleaned as after `source update`. `D` is offered only where `source update` records a dismissal; it
  dismisses nothing when the lock entry changed or a check found a newer commit since the review, and says
  so. A file whose diff can't be read keeps the review from being accepted or dismissed until it is
  fetched again, and neither works while the shown file's diff is still read. The review's fetch is recorded as an update check.
- Trust: the dialog shows the folder and the remotes of its repository, and trusting records exactly
  those, once all of them were shown: when they don't fit, `t` shows the rest first. When they changed since the dialog opened, nothing is recorded and the dialog shows the new ones.
- The app saves no UI state between runs: no screen, selection, size or order.
- Doctor lists the problems, errors first: the errors that `ctxtra doctor` reports for the folder ctxtra
  started in, the warnings of agents whose setup works, and its notices that have a fix the app runs or
  opens; then the hook runs that failed. Other notices aren't listed or counted; `ctxtra doctor` still
  prints them. A failed run is the latest run of an agent in a folder, among the latest 20 runs
  of the current and the rotated log; a run in the folder ctxtra started in is left out when doctor reports
  each of its errors. Doctor's issues whose fix is a review aren't listed: Sources shows the update or the
  source to review. An issue whose fix another screen's item offers (a source to trust, a commit to
  download, a server to approve or sign in to, an agent to set up) is left out: that screen counts it. Each
  row has an icon and its fix, or its age for a failed run. Below the list, the selected problem in full,
  with the agents it affects, then the last fix's output and outcome. The outcome stays in view; what
  doesn't fit is cut, and `e` shows all of it in a dialog. With no problems, one line says that everything looks good. Doctor shows no
  paths, no hook-run log and no ctxtra command.
- Doctor's `enter` runs the selected fix when it is `ctxtra setup --agent NAME`, `ctxtra setup`, `ctxtra
  source download`, `ctxtra skill install NAME` or `ctxtra profile clear`, with the code of that command, as a
  write, and shows what it printed. One fix runs at a time, and the next waits until the app read the state
  after the last one ended. Doctor gives each fix as a kind with its name, and the app chooses by the kind,
  never by the text. A fix that is a decision opens where it is made: trusting a source opens Sources,
  approving a server or signing in opens MCP servers. Fixes the app cannot run have no action. Advice to run
  ctxtra commands is omitted from issue text. The warnings of an agent whose setup works, such as an old
  Codex, are warnings. Doctor gives `ctxtra profile clear` for a stored profile that no binding uses, not for
  one in `CTXTRA_PROFILES`. It gives `ctxtra setup --agent NAME` for an agent whose setup checks say to run
  it; Codex's trust of its hooks is the user's to give in Codex.
- About shows the version, ctxtra.dev and github.com/ctxtra/ctxtra; `w` and `g` open them in the browser.
  It shows a newer release that the last check found, chosen as for the session notice, with the start of
  its notes; `r` shows the release's stored notes as cleaned plain text, and notes stored for another
  version aren't shown. Without a newer release, it says when the last check ran, or that checks are off or
  the build isn't a release. The app never shows a ctxtra command.
- Upgrade on About: for the curl installer, `u` runs the update of `ctxtra update` in the app as a write,
  shows that it runs, then its result: that the new version runs the next time ctxtra starts, or the error
  with the installer's last line; when the screen cuts the error, `e` shows all of it. For a package manager, About shows its upgrade command, and `y` copies it
  through the terminal's clipboard sequence (OSC 52) and leaves it on screen. For an unknown install method,
  it says to upgrade the way ctxtra was installed.
- The wordmark animates as on the README's hero image while About is shown, on a tick that runs only
  then: `ct` in the gradient, `tra` plain, the `x` fading between its gradient colors and plain on a 6 s
  loop, and a cursor that blinks every 1.1 s. With `NO_COLOR` it is plain and still.
- MCP servers: every server that `ctxtra mcp list` knows, with where it comes from, its approval state, its
  sign-in state and whether a session here gets it. "Here" uses the default agent (the latest hook run in the
  folder, else the first set-up agent) and the active profiles; a bound server that isn't approved shows as
  bound but not served. The sign-in state comes from the server's state file only. A remote server without
  one is "not known yet". A state file that says the server needs sign-in shows the reason and its age. An
  access token that expired but can be refreshed doesn't count. The screen shows where the key of the
  credentials is.
- What needs the user on MCP servers: the source servers that need approval (never approved, or changed
  since they were approved), and the servers whose state file says they need sign-in. A declined or revoked
  server isn't counted until its definition changes.
- Approve (`a`) opens a dialog with the definition. When the source's previously accepted commit is still in
  the store and an allowed approval record holds the server's definition in it, the dialog shows the change
  from that definition and warns about each host the new one adds. Otherwise it shows the whole definition,
  says that the earlier approved definition isn't known, and warns about every host. Nothing is stored for
  this but the previously accepted commit in `state.json`. Opening the dialog creates no key and writes no
  file. Approving connects to nothing; under the config's lock it saves the approval only if the definition
  is still the one shown, else it says the definition changed and saves nothing.
- Revoke (`v`) and sign out (`o`) ask in a dialog first, then do what `ctxtra mcp revoke` and
  `ctxtra mcp logout` do. Sign in (`l`) hands the terminal to `ctxtra mcp login REF` and reads the state
  again when it ends, whatever its exit code. `ctrl+c` there ends the sign-in, not the app, and an
  approval it saved before stays. The app ignores SIGINT: in the app `ctrl+c` is a key.
- Settings: `check-releases`, `max-ctx-chars`, `session-message.max-instructions` and
  `session-message.max-skills`, each with its value, marked as the default when the config doesn't set it or sets the default.
  A line at the bottom describes the selected row. `enter` turns
  `check-releases` on or off, or opens a field for a count, and writes the value as `config set` does; `u`
  writes as `config unset` does. A value that `config set` refuses shows its error and changes nothing. Then
  ctxtra's skills, each with whether `system-skills` has its name and whether its files are installed. `space`
  on a skill that isn't in `system-skills` runs `skill install NAME`. On one that is, it removes the name from
  `system-skills` in the same config transaction as `config unset`, with the rest of the file as written, and
  leaves the files; when the files are missing, it installs them and leaves the list. `v` shows the skill as
  `skill show NAME` prints it. Doctor reports an enabled skill without its files.
- Settings' second part is Agents, with its keys while the selection is in it.

- Star request: About asks for a star when ctxtra was first set up at least 7 days ago, the log and the
  rotated log have at least 20 hook runs of any agent together, the user didn't answer "don't ask again" (`x`)
  or star ctxtra through `gh`, and "not now" (`n`) is unset or at least 30 days old. Setup records the time of
  its first agent setup as `first` in `setup.json`. The app copies it to `star-request.json` in the state
  folder the first time it sees a setup; for a setup from an earlier version, which has no `first`, that time
  stands in. The run that copies it never asks. The answers live in `star-request.json`, which older versions
  don't rewrite. A broken file never asks and stays as it is.
- Star (`s` on About): when `gh` is on `PATH` and `gh auth token --hostname github.com`
  succeeds, with its output discarded, `gh api --hostname github.com user/starred/ctxtra/ctxtra` tells whether
  ctxtra is starred, and the same address with `--method PUT` stars it. Adding a star runs only on the key.
  The app also checks for an existing star when it starts, at most once per app run, and records one it finds. A star found in a run stays found for that run
  even when it can't be recorded.
  Quitting doesn't wait for the check; it waits for the record, a short write of the state file.
  A recorded star hides the star and its key. After a star
  through `gh`, or an existing one, the request doesn't show again. Otherwise the app opens
  `https://github.com/ctxtra/ctxtra` with `$BROWSER`, `open` or `xdg-open`.
- Feedback (`f` on About) opens `https://github.com/ctxtra/ctxtra/issues/new` with a body of the version and
  the OS only, such as "ctxtra v0.7.1, darwin".

- Get started: the agents found on this machine that setup didn't set up, and ctxtra's skills that aren't enabled
  and installed, each checked, and one button that counts what `enter` does ("Set up 3 agents and 2 skills").
  An agent has a note only when the user takes a step in it after setup (Codex: trust the hook once in
  `/hooks`); a skill has a one-line description. The screen opens with the keyboard. `space` checks and
  unchecks; with nothing checked the button is inactive and `enter` does nothing. `enter` sets up the checked
  agents as `setup --agent NAME` does and enables the checked skills as `skill install NAME` does, one at a
  time, as writes that quitting waits for; the row in progress says so. Then each row shows `✓` or `✕` with
  the error, the checkboxes and the button are inactive, a line says where to change agents and skills, and
  `enter` opens Sources. The screen stays, and the app reads the state again. Get started doesn't import the
  agents' own instructions.
- Agents, in Settings, lists the agents found on this machine, each with its setup (`set up`, `not set up`, `needs setup`
  when setup's checks find something, `plugin off` when the only thing setup's checks find is that Hermes doesn't
  enable ctxtra's plugin, or `unknown` while `setup.json` can't be read), its MCP entry and a note: found since the
  last setup, what is wrong, the command that enables the plugin, or that Codex will ask to trust the hooks.
  It doesn't show what setup writes. `enter` sets the agent up, or repairs its setup, as `ctxtra setup --agent
  NAME` does, with no dialog. It does nothing on `plugin off`: only the user enables the plugin, in Hermes.
  The row shows the error, and what setup said shows below the list until the next setup of that agent, such
  as that Codex asks to review the changed hooks. The menu counts the agents found since the last setup that
  aren't set up. The app doesn't record them as found, as the setup notices do. One snapshot checks each
  agent's setup once.
- Context: what a new session in the folder ctxtra started in gets, as `context explain --agent ID --profile
  NAME...` shows it: each instruction file, skill and MCP server with its source and binding, and the characters
  of each file and of each skill's entry in the list of skills. A bar shows the characters of the whole text,
  headers included, before `max-ctx-chars` or the agent's capacity leaves anything out, against `max-ctx-chars`;
  unset or zero is no limit. The screen names the files that `max-ctx-chars` leaves out, and those that the
  agent's capacity leaves out after it, in the agent's unit, and the session's errors and unavailable sources,
  as `context explain` does. "Not here" lists each binding that doesn't apply,
  with its entries as written and its conditions that fail; such bindings are never resolved. The agent is the
  agent of the latest hook run in the folder, else the first set-up agent, else none; the profiles are the active
  ones. `a` and `p` show the session as another agent or with other profiles, none included. They change only
  this screen, and store nothing. `enter` on an instruction or skill opens its resolved file, SKILL.md for a
  skill, through a background backend read capped at 256 KiB with “… cut” when cut. The wide dialog shows
  its name, source, binding and full file size in bytes, and keeps every space.
- Profiles is hidden from the menu and screen links for this release. Its retained screen lists the profiles
  that bindings name, then stored names that no binding uses, each with a checkbox for
  the selection in `profiles.json` (read from the file also while `CTXTRA_PROFILES` is set), the bindings that
  use it, and the entries of the bindings that need it. `space` toggles, `c` unchecks all, and `enter` saves as
  `profile set` does, or clears as `profile clear` does when nothing is checked. `esc` or `tab` leaves the screen
  and drops an unsaved change, and the screen says so. A selection file that can't be read is not overwritten.
  The screen says where the active profiles come from.

## Command line

`ctxtra help` lists the commands, and `ctxtra help COMMAND` (the same as `ctxtra COMMAND --help`) shows one
with its flags and examples. Bare `ctxtra` opens the app in a terminal ([The app](#the-app)) and
prints the root help elsewhere. The commands that change the config are grouped by what they change:
`source`, `binding`, `collection`, `repo-set` and `mcp`, each with `add`, `list` and `remove`, and
`config set` and `unset` for program settings. `profile` changes the stored selection, never the config.

- Exit codes: 0 when the command did what it was asked; 1 when it failed, or when `doctor`, `mcp status` or a `context`
  command found that a session wouldn't get everything it should (for `doctor`, a session in any folder),
  `source validate` found an error, or a check of `check-updates` failed; 2 for a usage error (an unknown command
  or flag, a missing argument), with the command's usage hint on stderr.
- Results go to stdout; errors, warnings, notices and questions go to stderr. In a report (`doctor`,
  `context explain`, the review of `source update`, `source validate`), its errors and warnings are part of the result, on
  stdout.
- `--json` (on `doctor`, `context files`, `context explain`, the `list` commands, `source show`,
  `source skills`, `source update --dry-run`, `source validate`, and `import` with `--dry-run` or `--plan`) prints one JSON object: `schema_version`, `data`, and `diagnostics`, a list of
  `{severity, message}` with the severity `error`, `warning` or `notice`, and a `code` where the command names
  the kind of message. New fields can be added; a field
  doesn't change its meaning within a `schema_version`. A command that fails prints the object too, with
  `data` null and the error in `diagnostics`; a usage error (exit 2) is text on stderr, as without `--json`.
- `data` is the command's result: for a list command, the list itself. A problem of this run, or an item the
  result leaves out, is a diagnostic, not a field of `data`. `context explain` and `doctor` show in `data` what
  happened to each item they report on, such as a dropped file. A stored result of an earlier run, such as a
  source's `check_error`, is data. Keys are snake_case, and a count ends in `_cnt`, such as `skills_cnt`. A key
  means one thing, with one type, in every command, and a fact is in one place.
- ctxtra asks a question only when stdin and stdout are a terminal. `--no-input` turns every question off:
  a step that needs an answer then fails. No option answers a question for you, except `import`'s `--bind`: in
  a terminal it answers where, and the import still asks yes or no.
- `--dry-run` on the commands that change the config, the agents' setup or the installed skills checks the
  change and shows it, and writes nothing. `source update --dry-run` may fetch into the cache and writes
  nothing else; it accepts and dismisses nothing.
- Paths in arguments are relative to the current folder; in the config they are relative to the config's
  folder.

## Key lengths

The keys ctxtra creates meet NIST's minimums through 2030: credentials are encrypted with age, which uses an
X25519 key and ChaCha20-Poly1305 (128 bits of security or more), and sign-in uses PKCE with SHA-256.

**HTTPS.** MCP servers, their authorization servers and the release check use TLS 1.2 or newer, and Go's
certificate checks. By default, ctxtra trusts the system's certificates. Public certificate authorities don't
issue certificates with RSA keys under 2048 bits, or elliptic curves under P-256. Go refuses RSA keys under
1024 bits. Smaller keys than the minimums are possible only under a certificate you trust yourself, through
`SSL_CERT_FILE`, `SSL_CERT_DIR` or the system.

To refuse them completely, run ctxtra in Go's FIPS 140-3 mode:

- Set `GODEBUG=fips140=on` where your agents start, for example in your shell profile. An agent that clears
  the environment, such as Muse for its hooks, drops it; the release check started from such a session then
  uses the defaults.
- Or build ctxtra with it on by default: `GOFIPS140=latest go install github.com/ctxtra/ctxtra/cmd/ctxtra@latest`.

In this mode, every certificate of a server's chain needs an RSA key of 2048 bits or more, P-256, P-384,
P-521, Ed25519 or ML-DSA. The mode changes more than key lengths, so a server may need to support it:
connections use AES, not ChaCha20; key exchange uses P-256, P-384, P-521 or a hybrid with ML-KEM, not X25519
alone; and TLS 1.2 needs extended master secret. Don't use `fips140=only`: it refuses X25519, so ctxtra
can't read or save credentials.

**Git.** ctxtra runs your `git` (see [How ctxtra runs git](#how-ctxtra-runs-git)), so its TLS library and
your ssh decide which keys a server may use. To refuse RSA keys under 2048 bits over ssh, set
`RequiredRSASize 2048` in `~/.ssh/config` (OpenSSH 9.1 or newer). Over HTTPS, see the settings of git's TLS
library, for example OpenSSL's security level 2.

A lock entry's `commit` is a git object ID, so its hash is the repository's object format: SHA-1 (160
bits) in most repositories, SHA-256 in SHA-256 repositories. ctxtra supports both. By default, git computes
SHA-1 with collision detection, which catches the known collision attacks.

## Limits

| Limit | Value |
|---|---|
| Any one file (config, instruction file, `SKILL.md`) | 4 MiB |
| Everything read for one session, the config included | 16 MiB |
| Text an agent gets in full | its capacity, see [Capacity](#capacity) |
| Skill description | 1024 bytes, longer ones are cut and end with `…` |

## Reference

| Config key | Meaning |
|---|---|
| `schema` | Required: `ctxtra/config/v1`. |
| `sources.NAME.repo` | A repository, read at accepted commits. |
| `sources.NAME.branch`, `sources.NAME.tag`, `sources.NAME.rev` | Exactly one: the branch or tag to follow, or the full commit ID to stay at. |
| `sources.NAME.subdir` | The folder of the repository that is the source's top. |
| `sources.NAME.dir` | A live folder; mutually exclusive with repo. |
| `sources.NAME.check-updates` | Repo-source checks; default true. |
| `mcp-servers` | The config's own server definitions. |
| `mcp-servers.NAME.use` | A new name for a source's server: `'SOURCE:SERVER'`, with no other key. |
| `bindings` | Ordered bindings with unique names. |
| `max-ctx-chars` | Integer at least 0; 0 means no configured limit. |
| `check-releases` | Release checks; default true. |
| `session-message.max-instructions`, `session-message.max-skills` | Per-source list limits; default 30, 0 hides the list. |
| `collections` | The config's own collections; see [Collections](#collections). |
| `skills` | The config's own skills, by name; see [Skills by name](#skills-by-name). |
| `repo-sets` | The config's own repo sets; see [Repo sets](#repo-sets). |

| Binding key | Meaning |
|---|---|
| `name` | Required, unique in the config. |
| `location.dirs`, `location.repos`, `location.repo-sets` | Folder or repository conditions. |
| `profiles`, `agents` | Additional conditions, AND with location. |
| `collections`, `instructions`, `skills`, `skill-dirs`, `mcp-servers` | Content to add; at least one content list must add something. `skills` holds skill names, `skill-dirs` skill folders. |

The session folder is the hook input's `cwd`, then Cursor's first `workspace_roots` entry,
then Antigravity's first `workspacePaths` entry, then the hook's working folder.
DSH's home is `$DSH_HOME` or `~/.dsh`. Muse records all four XDG values during setup.
`CTXTRA_LOG` overrides the log path. `CTXTRA_PROFILES` sets the active profiles for one launch.
