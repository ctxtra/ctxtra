<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/hero-dark.svg">
    <img src="docs/assets/hero-light.svg" alt="ctxtra: your own layer of agent context. Personal and team instruction files and skills, bound to agent sessions" width="100%">
  </picture>
</p>

<p align="center">
  <a href="https://ctxtra.dev">Website</a> ·
  <a href="https://ctxtra.dev/docs/getting-started/install/">Get started</a> ·
  <a href="https://ctxtra.dev/docs/why/">Why ctxtra</a> ·
  <a href="https://ctxtra.dev/docs/reference/changelog/">Changelog</a>
</p>

<p align="center">
  <a href="https://github.com/ctxtra/ctxtra/blob/main/RELEASING.md#provenance"><img src="https://slsa.dev/images/gh-badge-level3.svg" alt="SLSA Build Level 3"></a>
  <a href="https://scorecard.dev/viewer/?uri=github.com/ctxtra/ctxtra"><img src="https://api.scorecard.dev/projects/github.com/ctxtra/ctxtra/badge" alt="OpenSSF Scorecard"></a>
  <a href="https://www.bestpractices.dev/projects/16672"><img src="https://www.bestpractices.dev/projects/16672/badge" alt="OpenSSF Best Practices"></a>
</p>

ctxtra is a session-aware context composer for AI coding agents. It gives each session the instructions,
skills and MCP servers meant for it, based on the folder, the repository and the kind of work.

Agents read context from a repository, shared with everyone who works there, or from your user folder, for
every session of that one agent. ctxtra covers what's between: instructions for a group of repositories, your
own instructions in a repository you don't control, or a team's skills in only the services that need them. You
keep one config for all your agents, and nothing is written into your repositories.

## Install

On macOS and Linux:

```bash
curl -q -fsSL --proto '=https' https://ctxtra.dev/install.sh | sh
```

Or with Homebrew:

```bash
brew install atelpis/tap/ctxtra
```

Then set up your agents:

```bash
ctxtra onboard
```

After that, start your agents as usual. `ctxtra onboard` also offers a skill that teaches them to operate
ctxtra, so you can ask in plain words: "Load my instructions from ~/agent-context/frontend in all our frontend
repos."

## How it works

Bindings in `~/.config/ctxtra/config.yaml` say which sessions get what:

```yaml
schema: ctxtra/config/v1

sources:
  common:
    repo: git@github.com:acme/common-context.git
    branch: main

bindings:
  - name: me  # No location: every session.
    instructions: [~/agent-context/me.md]

  - name: billing  # Every clone and worktree of this repository.
    location:
      repos: [github.com/acme/billing]
    instructions: ['common:billing-runbook.md']
    skills: ['common:release']

  - name: oncall  # Only while the profile is active: CTXTRA_PROFILES=oncall claude
    profiles: [oncall]
    instructions: ['common:incident-playbook.md']
```

When a session starts, ctxtra finds the bindings that match and adds their content through the agent's own
hooks. Agents that can show a message start with a summary:

```text
~/work/acme/billing $ claude
✓ ctxtra added 2 instructions and 1 skill
Instructions:
  local
  - ~/agent-context/me.md
  common
  - billing-runbook.md
Skills:
  common
  - release
```

If a session didn't get what you expected, `ctxtra context explain` shows why each binding matched or didn't.

## The app

Run `ctxtra` without a command to open the terminal app. It shows what a session in the current folder gets,
and lets you review source updates, browse what your sources offer and add it to bindings, approve and sign in
to MCP servers, and fix setup problems.

## What you can do

- **[Target sessions](https://ctxtra.dev/docs/targeting/overview/)** by folder, Git remote, part of a monorepo,
  profile or agent.
- **[Share context from git](https://ctxtra.dev/docs/sources/overview/).** Add your own or your team's
  repository as a source. It stays at the commit you accepted, and you
  [review updates](https://ctxtra.dev/docs/sources/review/) before sessions get them.
- **[Import skills](https://ctxtra.dev/docs/features/import-skills/)** for all your agents from an
  `npx skills add` or `gh skill install` line, or from an agent plugin.
- **[Set up MCP servers once](https://ctxtra.dev/docs/mcp/proxy/).** Sign in once, and a local proxy gives
  their tools to the agents that support it, only where you bind them.

Adding a source accepts its current commit, and its text goes to your agents. Read a source before you add it,
as you would read code before running it.

## Supported agents

Claude Code · Codex CLI · Cursor (CLI and app) · GitHub Copilot CLI · OpenCode · Pi · Antigravity · Devin ·
Hermes Agent · Muse Code · DeepSeek Harness

MCP support and size limits differ: see [Agents support](https://ctxtra.dev/docs/reference/agents/).

## Learn more

The documentation is at [ctxtra.dev](https://ctxtra.dev/docs/getting-started/concepts/). For the version you
have installed, run `ctxtra help`.

ctxtra is in preview, and the config format may still change. To contribute, see
[CONTRIBUTING.md](CONTRIBUTING.md); to report a vulnerability, see [SECURITY.md](SECURITY.md).

Created and maintained by [Alex Telpis](https://github.com/atelpis). [MIT license](LICENSE).
