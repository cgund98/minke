# Skills

How a person gives Claude a skill, and how the skills of the user and the project reach a [sandbox](../sandboxes/sandbox.md). A skill is a `SKILL.md` file, with the files that sit beside it. For agent files, which work the same way, see [Agents](agents.md). Minke does not write skills or turn them off: it lists them, mounts them, and starts one when a message asks.

## Where they come from

| Where | Group in the list | Needs |
| --- | --- | --- |
| `.claude/skills/<name>/SKILL.md` in the project | This project | Nothing: the worktree has it. A session's list is read from its worktree, so a skill that is not committed on its branch is not offered |
| `~/.claude/skills/<name>/SKILL.md` | Yours | Nothing: the [home files](../sandboxes/sandbox.md#in-the-sandbox) hold it |
| The [`skills` setting](../sandboxes/sandbox-config.md#skills) of the project's file, a folder of skills | This project | A [rebuild](#a-changed-list) when it changes |
| The same setting of the user's file | Yours | The same |

Minke has no knowledge of other folders such as `.agents`. A skill that lives elsewhere is named in the setting. The two lists add up: the project's lines first, then the user's, and neither replaces the other.

## What a sandbox gets

Each line of the setting is the path of a **folder of skills**, such as `~/.agents/skills`. Minke searches it for `SKILL.md` files, up to two levels down: `<folder>/<skill>/SKILL.md` and `<folder>/<group>/<skill>/SKILL.md`. It does not search inside a skill's own folder. A folder holds at most 200 skills, and Minke looks into at most 2000 folders. Each skill's **real folder** is mounted read-only, with everything beside the file, so a skill keeps its templates and scripts. Nothing else of the listed folder is mounted.

- Skills of one listed folder share one `--add-dir`, and each is mounted at `/minke/listed/<slug>/.claude/skills/<name>`, also those of the second level. `<slug>` is the last two parts of the listed folder, in lower case, with `-` for anything but letters and digits, and `-2` after it when two folders have the same one.
- The CLI is started with `--add-dir /minke/listed/<slug>` for each. It reads `.claude/skills` of an added folder, and Minke merges nothing.
- When two skills have one name, Claude decides. The user's own skill wins, then the first folder that was added. A later one is `<slug>:<name>`, and the list shows it so.
- The [host sandbox](../sandboxes/sandbox.md#the-host-sandbox) gets none of the listed skills. It has what the CLI finds by itself.
- A skill folder with more than 500 files is a warning, and not refused: the agent sees all of it. The warning is in Settings beside the line, and in `warnings` of the list.
- Paths that cannot be used are [refused](../sandboxes/sandbox-config.md#refused-paths), when they are written and again at each start.

## A changed list

A change to the skills alone **never** interrupts Claude and never makes a sandbox again by itself, also at the next start. The change is shown, with a button that rebuilds, which asks first:

- in the [Environment window](../sandboxes/sandbox.md#the-environment-window), as a notice above the facts (`skillsChanged` in the sandbox details), and
- as a line above the message box, which leads to it, once Claude rests. The line comes from the list of skills, which the chat reads when it opens and every 30 seconds, and shows when the sandbox lacks a listed skill. A skill that was only taken out of the list shows in the Environment window alone.

Until then the list marks what the sandbox lacks (`available: false`), and cannot choose it: "Rebuild the sandbox to use it". Saving the setting in Settings says that sessions that run need a rebuild. A change of any other setting is applied as always.

## The list in the window

`GET /api/v1/projects/{projectId}/skills` and `GET /api/v1/sessions/{sessionId}/skills` return the skills in the order shown: the project's, then the user's. A skill with `user-invocable: false` is left out. One with `disable-model-invocation` is shown as any other. The window reads the list when it opens, and every 3 seconds while it is open. There is no event.

| Field | Meaning |
| --- | --- |
| `name` | What Claude calls it: `name` in the frontmatter, else the folder's name. A name with spaces cannot be started, since a command ends at the first space: Claude Code lists such a skill by its folder's name, and so does Minke, with a `problems` entry |
| `description`, `argumentHint` | From the frontmatter. The hint is shown as written |
| `group` | `project` or `yours` |
| `source` | The line of the setting whose folder holds it. Missing for what Claude finds by itself |
| `hasFile` | Whether `GET /api/v1/sessions/{sessionId}/skills/{name}/file` has its text. Answers 404 [skill-not-found](../api/problems.md#skill-not-found) for a name that is not in the list |
| `available` | The session's sandbox has it |
| `problems`, `warnings` | What is wrong with the file, and what a person should look at |

A `SKILL.md` that is a link to a place of secrets (Minke's own files, or a folder of credentials) is left out of the lists that the agent reads by itself. A file is read up to 256 KiB, and its frontmatter up to 8 KiB.

## Asking for a skill

In the window a skill is a field of the message, and not text. One goes with a message, as a chip first in the line under the box, where attached files wait. **Skills ( / )** beside the paper clip opens the list, and so does a `/` typed in an empty box, with what follows as the search. Escape gives the text back. Pasting `/name words` with a name from the list makes the chip and keeps the words. The box shows the skill's `argument-hint` as written, or "Add anything Claude should know", and a skill can be sent alone. The new-session screen works the same way.

`POST`s of a message take `skill`, a name that matches `^[A-Za-z0-9][A-Za-z0-9:._-]*$`, and `text`, the words that go with it, which may be empty when there is a skill or a file. The skill is part of the message that waits in the outbox.

Claude gets `/name words` as the first words of the message. Text that begins with `/name` and no other slash, and is no skill, gets a space in front, so that the CLI does not run it. A path such as `/etc/hosts` is sent as it is. Words that only look like a command stay text when they are read back.

## In the chat

The transcript shows a skill as a line with `<command-message>`, `<command-name>`, and `<command-args>`. Read back, it is a message with the skill and its words, with attachments and feedback in it as for any message. The CLI's own commands, such as `/compact`, stay hidden, and so does the line that holds the skill's text. Above the message the skill's name is a button that opens its `SKILL.md` in the sidebar. While nothing has followed the message, the activity says "Following <name>".

## Verification

- `backend/internal/domain/skill/` and `backend/internal/adapters/skillfiles/` have tests for every refused path, links, slugs, frontmatter, and the warning.
- `backend/internal/domain/sandbox/` has tests that a change of skills alone does not replace a sandbox, also at a start.
- `backend/internal/adapters/claude/` has tests for the mounts, for how a skill goes into a message and comes out of the transcript, and for text that only looks like a command.
- `backend/internal/domain/session/skills_test.go` covers the lists, the order, names that clash, and the host sandbox.
- `backend/tests/api/skills_test.go` covers the routes, a refused line, and a message with a skill.
- `frontend/src/features/composer/Composer.test.ts` and `frontend/src/state/skills.test.ts` cover the list and the typing rules.
- Not covered: the mounts in a real container and VM, and a real Claude that starts a skill. Both were tried by hand with Claude Code 2.1.352.
