# Agents

How a person gives Claude a subagent: a named helper with its own prompt, such as a code reviewer or a software architect. An agent is one Markdown file with a frontmatter. Minke does not write agents or list them in the chat: it mounts the files that the settings name, and Claude decides when to use one. [Skills](skills.md) work the same way, and this page says where agents differ.

## Where they come from

| Where | Needs |
| --- | --- |
| `.claude/agents/<name>.md` in the project | Nothing: the worktree has it |
| `~/.claude/agents/<name>.md` | Nothing: the [home files](../sandboxes/sandbox.md#in-the-sandbox) hold it |
| The [`agents` setting](../sandboxes/sandbox-config.md#agents) of the project's file, a folder of agent files | A [rebuild](#a-changed-list) when it changes |
| The same setting of the user's file | The same |

The two lists add up: the project's lines first, then the user's, and neither replaces the other.

## What a sandbox gets

Each line of the setting is the path of a **folder of agent files**. Minke takes the `*.md` files directly in it, and nothing below. A folder holds at most 200 files. A file needs a `name` and a `description` in its frontmatter, or it is skipped with a problem and the rest still work. The `name` is how Claude knows the agent, so it is also the name of the mounted file: characters other than letters, digits, `.`, `_`, and `-` become `-`.

- Each file's **real file** (after links) is mounted read-only, alone. Nothing else of the folder is mounted.
- The target is `/minke/listed/agents-<slug>/.claude/agents/<name>.md`. `<slug>` is made as for skills, with `agents-` before it, so that a folder in both settings has two add-dirs that do not hide each other.
- The CLI is started with `--add-dir /minke/listed/agents-<slug>` for each. It reads `.claude/agents` of an added folder, and Minke merges nothing. This was tried by hand with Claude Code 2.1.352: an agent in `.claude/agents` of an added folder is offered to the Agent tool.
- A file that is already in `~/.claude/agents` or the project's `.claude/agents` is not mounted again.
- When two agents have one name, Claude decides. In one folder, the second is skipped, with a problem.
- The [host sandbox](../sandboxes/sandbox.md#the-host-sandbox) gets none of the listed agents. It has what the CLI finds by itself.
- A file that is a link to a place of secrets makes the line [refused](../sandboxes/sandbox-config.md#refused-paths), as it does for skills. So does everything that skills refuse.

Frontmatter such as `hooks`, `mcpServers`, or `tools` is not read by Minke. Claude acts on it in the sandbox, as it does for a committed `.claude/agents` file, so [approval](../sandboxes/sandbox-config.md#approval) shows the lines of the setting.

## A changed list

As for [skills](skills.md#a-changed-list): a change never interrupts Claude and never makes a sandbox again by itself. The Environment window says "Your skills or agents have changed", with a button that rebuilds and asks first, and so does the line above the message box. One notice covers both settings, and `skillsChanged` of the sandbox details is true for either.

An edited agent file is a different thing: the mount is of the real file, so a running sandbox sees the new text, and Claude reads it at its next start. A file that is replaced by another (an editor that saves by renaming) is the old one in a running sandbox, until a rebuild.

## In Settings

Settings has a list of **Agent folders** beside the skills, for the user's own lists (under General) and for each project (under Sandbox). A refused line shows its reason beside it. A line that works only in part shows a note beside it, and the rest of its files still count:

| Note | When |
| --- | --- |
| `This folder was not found.` | The folder is not there |
| `{file} needs a name and a description in its frontmatter.` | A file has no `name` or no `description`, and is skipped |
| `This folder has more than 200 agent files, and only the first 200 are used.` | The cap |
| `{file} cannot be read: {reason}.`, `Also named {name} in {file}.`, `{file} has no name that can be mounted.` | Other files that are skipped |

The notes come with `agentNotes` of `GET /api/v1/projects/{projectId}/sandbox-config` and of `GET /api/v1/sandbox-defaults` (and of the answers of the routes that change them): `entry` is the line as written, `fromProject` says which file it is in, and `message` is the sentence. A project's page shows the notes of its own lines, and the user's page those of the user's. They are read when the settings are, and only for settings that were approved and can be used: Minke reads nothing of a folder that a repository names before somebody has approved the file. Sessions do not read them. The list of agents that were found is not shown in the chat, since a person does not pick one.

## Verification

- `backend/internal/domain/skill/agents_test.go` covers the files that count, the cap, every refused kind, links to secrets, a file named as a folder, slugs, and names.
- `backend/internal/adapters/claude/sandbox_test.go` has the mounts, and `backend/internal/domain/sandbox/skills_test.go` that a changed list waits for a rebuild.
- `backend/internal/domain/session/skills_test.go` has the notice of a changed list, and that the host sandbox gets no agents. `backend/internal/domain/sandbox/config/agents_test.go`, `backend/internal/adapters/sandboxfile/files_test.go`, and `backend/tests/api/agents_test.go` cover the setting, its file, its refusals, the approval of a changed line, and the notes.
- `frontend/src/features/settings/sandbox-form.test.ts` covers the fields, the problems, and the notes beside them. `frontend/src/features/new-session/SandboxApproval.test.ts` covers the Agents row of approval, with and without a sandbox.
- Not covered by a test: the mounts in a real container and VM, and a real Claude that uses a mounted agent. The probe was run on the host with a plain folder, not through a mount, so the mounts themselves were not tried in a real container or VM.
