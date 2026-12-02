# Import existing instructions

The rules and warnings in the ctxtra skill's `SKILL.md` apply to every step.

The user's agents can have instruction files of their own. Move their rules into files that ctxtra adds,
so that every agent gets them. Do every step; don't skip the files of an agent.

1. Find the files. `ctxtra import native --start AGENT` starts an agent with a prompt that lists them and
   the folder with their backup. Without that prompt, run `ctxtra import native`: it backs up the files of
   every agent that is set up and lists them. Don't look for other files: the list is complete.
2. Read every file in full, and the files they import (a line `@path` in Claude Code's files). Rules 6 and
   7 in `SKILL.md` apply.
3. Ask the user where to keep the new file. Suggest `~/.config/ctxtra/instructions.md`, or their own
   instructions or dotfiles folder if they have one. A folder in a git repository needs a trusted source (rule 5).
4. Draft one file with every rule of every file. Don't write it yet:
   - Rules that say the same thing become one rule. Keep the user's words; don't add rules of your own.
   - Drop no rule. If two rules disagree, ask the user which one to keep.
   - A rule for one agent only (it names that agent's tools, commands or settings) doesn't fit every
     agent. List these rules and ask the user: keep them in that agent's file, or move them.
   - A Claude Code rule file with `paths` in its frontmatter applies only when Claude works on matching
     files; ctxtra adds a file to the whole session. Keep such a file in Claude Code, unless the user
     wants its rules in every session.
5. Show the user the new file and, for each old file, which rules moved, which were merged, and which stay.
   Wait for their OK.
6. Write the file, and bind it to every session: `ctxtra binding add NAME --instruction FILE`
   (rule 1). Check with `ctxtra context files` that a session gets it.
7. Ask whether to remove the moved rules from the old files. Recommend it, and say why in short: it saves
   tokens, and more importantly the agents don't get two copies that drift apart once the user changes
   only the new file. Say where ctxtra's backup is, and suggest that they make a backup of their own too.
   Remove nothing unless they agree; if they don't, tell them that these agents get the rules twice.
8. If they agree, remove the moved rules from the old files. Show each change and wait for their OK
   (rule 1). Empty a file that has nothing left; don't delete it. Codex reads `AGENTS.md` when
   `AGENTS.override.md` has no text: emptying the override makes Codex read `AGENTS.md` again, so clean
   both. A file that is a symlink changes at its target: say so first. Other tools can read the same file
   (Gemini CLI reads `~/.gemini/GEMINI.md`): say so first, too. Don't change the files that the old files
   import: removing the import line is enough.
9. Tell the user where the backup is, and that new sessions get the new file.

# Add skills from an install line

The rules and warnings in the ctxtra skill's `SKILL.md` apply to every step. Rules 1 and 3 apply: the
import adds a source repository that other people push to, and binds its skills. For this import, the plan
you show takes the place of rule 6: the user sees the files and the warnings, and you read a skill's files
only when the user asks you to.

ctxtra reads a skill site's install line as data and fetches the repository with git. You plan the import,
the user decides, then you apply exactly that plan.

1. Never run the line itself, and never run `npx` or `gh`. Run ctxtra's plan in the folder the skills are
   for, with each word of the line in single quotes. Keep a word the line quotes as one word, and write a `'`
   inside a word as `'\''`, so that the shell runs nothing in it. ctxtra's options go before `npx` or `gh`:

   ```bash
   ctxtra import --dry-run --json 'npx' 'skills' 'add' 'OWNER/REPO' '--skill' 'NAME'
   ctxtra import --dry-run --json 'gh' 'skill' 'install' 'OWNER/REPO' 'NAME'
   ```

   Exit 2 means ctxtra doesn't read that line, exit 1 that the import can't work: tell the user the message,
   which says what to do instead, and stop.
2. When `data.plan` is null, the line names no skill. List `other_skills` and ask which ones the user wants.
   Plan again with each one's `selector` added to the line, quoted the same way (for a `gh` line, in place
   of the skill after the repository).
3. Show the user the plan in your own words. Don't leave out:
   - `repository`, and `version`: the commit, its date and what the source follows.
   - Whether the source is new or reused, and `source_config` for a new one: adding it accepts that commit
     without a review (rule 3), so give the warning in "Remote repositories".
   - Each skill's name and folder, and its files.
   - Every diagnostic. A `content_warning` names a file, a line and a check: offer to read that file with the
     user. Don't open the skills' files on your own; when you read one, rule 7 applies.
   - The `choices`: each `bind` with its `place`.
4. Ask where the skills apply, with the choices, and stop. Apply only after the user has seen this plan and
   answered, even when they named the place before you planned.
5. Apply with the answer, in the same folder:

   ```bash
   ctxtra import --plan ID --bind CHOICE
   ```

   It writes exactly the plan you showed, the same commit even when the branch moved on since. When it fails,
   the plan no longer holds: tell the user why, plan again with the command the message names, and show the
   new plan before you apply it. A plan lasts a day.
6. Tell the user what it added. New sessions get the skills; a running session, also this one, keeps what it got
   at its start.

Don't import without `--dry-run` or `--plan`, and don't make the import look like a terminal (`script`,
`expect`): only the user answers its questions.
