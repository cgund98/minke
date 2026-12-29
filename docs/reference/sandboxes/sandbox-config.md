# Sandbox settings

How a project says what its [sandboxes](sandbox.md) are made of, when Minke reads that, and how the API changes it. The routes and types are in `openapi/openapi.json`, under Projects.

## The file

`<project>/.minke/sandbox.toml`, in the project's main worktree. It can be committed, so that everybody who works on the project gets the same sandbox. To keep it to yourself, [change `.minke/.gitignore`](../projects/worktrees.md#where-they-are). The one in a session's own worktree is not read.

No project needs one: without it, sessions work in a container with every default.

```toml
image = "acme/shop-dev:3"
memory_mb = 8192
setup = ["pnpm install --offline"]
copy = [".env.local"]
caches = ["~/.local/share/pnpm"]

[env]
SHOP_MODE = "dev"
```

| Setting | Default | Meaning |
| --- | --- | --- |
| `image` | Minke's own, for [containers](sandbox.md#the-image) or [VMs](sandbox.md#the-image-for-vms) | A Linux image with `/bin/sh`, `git`, and `claude` on its `PATH`. It is pulled when it is missing |
| `image_archive` | None | A `.tar` file with an [image that you built](../../guides/own-vm-image.md), for VMs, where it wins over `image`. A path that starts at the project, or a full one |
| `runtime` | `"docker"` | Where new sessions work, unless the user chooses otherwise for one. `"microvm"` is a [VM](sandbox.md#vms), which can run Docker and does not reach servers on this computer. `"host"` is this computer, in the [host sandbox](sandbox.md#the-host-sandbox), which **restricts nothing** |
| `memory_mb` | 4096 | From 512 to 65536. There is no swap on top |
| `cpus` | 2 | From 1 to as many as this computer has |
| `setup` | None | Shell commands that run in each new sandbox, in order |
| `copy` | None | Files that Git ignores, copied from the project into the worktree when they are missing there. Each by its name: patterns do not work |
| `caches` | None | Folders in the sandbox's home, as `~/path`. They outlive the sandbox. The project's containers share them, and each session in a VM has its own |
| `skills` | None | Folders of skills that every session gets, [see below](#skills). At most 50 |
| `agents` | None | Folders of agent files that every session gets, [see below](#agents). At most 50 |
| `env` | None | Variables. **Not for secrets:** the file is often committed |

The defaults are `GlobalDefaults` in `backend/internal/domain/sandbox/config/settings.go`, unless the user has [others](#the-users-defaults). A setting that is unknown or out of range is an error, never ignored. `env` cannot set what Minke relies on, or anything that starts with `CLAUDE_`, `ANTHROPIC_`, or `MINKE_`: a repository could send the token elsewhere with it.

## The user's defaults

`sandbox.toml` in the [app path](../api/storage.md#files) holds what the user wants for all projects. Settings shows its full path. It can have `image`, `runtime`, `memory_mb`, `cpus`, [`skills`](#skills), [`agents`](#agents), and [`host_claude_path`](#the-path-of-claude-code). The other settings belong to one project, and are an error here. `skills` and `agents` do not replace those of the project: both lists count.

Each setting is looked up on its own: first in the project's file, then in the user's, and then in Minke's own defaults. So a project that only names an `image` still gets the user's `memory_mb`.

- It needs no approval, since it does not come from a repository.
- When it cannot be used, no sandbox starts in any project, and the message names this file.
- It can be a link, for example into a repository of settings. A change through Minke keeps the link.
- Each development copy has its own, since it has an app path of its own.

### The path of Claude Code

`host_claude_path` says where Claude's CLI is, for sessions [on this computer](sandbox.md#the-host-sandbox) only. An app started from Finder gets the `PATH` `/usr/bin:/bin:/usr/sbin:/sbin`, on which one from Homebrew or npm is not found. In Settings, it is **Path to Claude Code** under **Sandbox**, and the message that Claude Code was not found has a button that leads there.

- This setting counts first, then [`--claude-command`](../api/local-api.md#files-and-programs), then `claude` on the `PATH`. While the field is empty, it shows what would be found without it.
- It is a full path, or starts with `~/`. A new path is refused by the API if there is no program there. One that has gone since does not keep other settings from being changed.
- Written by hand, a path that cannot be used is an error when the CLI starts: Minke takes no other `claude` instead. A mistake in another line of the file does not matter.
- A link is kept as a link, so Homebrew's stays right after an update.
- It counts from the next start of the CLI on, without a restart of Minke. One that runs goes on. After an edit by hand, it counts once Minke has read the file again: when Settings or the new-session screen opens, or at the next start of Minke.
- The program's folder comes first in its `PATH`. A CLI that npm installed is a script, and usually finds `node` there.
- **It is an error in a project's file,** or a `git pull` could choose a program that runs on this computer.
- It is no part of what a container or VM is made of, so changing it rebuilds none.

## Skills

`skills = ["~/.agents/skills", ".agents/skills"]` lists folders of [skills for Claude](../agents/skills.md). Each line is a folder, which is searched two levels down for `SKILL.md` files. The folder of each skill found is mounted read-only, with what is beside the file. A line that names a file is refused.

| In | Allowed | Refused |
| --- | --- | --- |
| The project's file | `~/…`, `$HOME/…`, and paths relative to the project that stay inside it (links are followed) | Full paths, other variables, `~user` |
| The user's file | `~/…`, `$HOME/…`, and full paths | Relative paths |

Each file has at most 50 lines. The lists of both files are used, the project's first. A line whose folder is not there is skipped, and does not fail the start.

A change to `skills` is **not** applied to sandboxes that exist: the [Environment window](../sandboxes/sandbox.md#the-environment-window) says "Your skills have changed", with a rebuild that asks first. A new sandbox has the list as it is then. The [approval](#approval) screen lists the `skills` and `agents` lines: the agent reads the whole folder around each skill, and follows the text of each agent file.

### Agents

`agents = ["~/code/team/agents"]` lists folders of [agent files](../agents/agents.md), which give Claude named subagents. Each line is a folder, and only the `*.md` files directly in it count: nothing below is searched. Each file is mounted read-only, **alone**, so nothing else of the folder is visible. The path rules, the limit of 50 lines, the lists of both files, the missing folders, the rebuild, and the approval are those of `skills`. The refused paths below are also those of `agents`, with `agents:` in the message and "agent" where it says "skill". `not-a-skill` reads `agents: {entry} has to be a folder of agents.`, and `too-many` reads `agents: there are {n} agents, and a file may name 50 at most.` The location of a problem is `body.settings.agents[<index>]`.

### Refused paths

The check is made on the real folder, after links, when a line is written and each time a sandbox starts. A line that is refused is a [`sandbox-config-invalid`](../api/problems.md#sandbox-config-invalid) with the `location` `body.settings.skills[<index>]` for a request, and an error of the file when it was edited by hand: no sandbox starts until it is fixed. `{entry}` is the line as written, and `{real}` the folder after links.

| Code | Refused | Message |
| --- | --- | --- |
| `root` | `/` | `skills: {entry} is in the top folder of this computer. Put the skill in a folder of its own.` |
| `home` | The home folder itself, or a link to it | `skills: {entry} is directly in your home folder, so every file in it would be visible to the agent. Put the skill in a folder of its own.` |
| `minke` | Minke's own files, or a folder that holds them | `skills: {entry} is in Minke's own files, which hold your Claude token. Skills cannot come from there.` |
| `worktree` | A session's worktree, or anything in it | `skills: {entry} is in a session's worktree, which an agent can change. Use the project's own folder.` |
| `parent` | A folder that holds a project or its worktrees | `skills: {entry} is in a folder that holds your projects, so all of them would be visible to the agent. Put the skill in a folder of its own.` |
| `credentials` | `~/.ssh`, `~/.aws`, `~/.gnupg`, `~/.kube`, `~/.docker`, `~/.config`, `~/.netrc` | `skills: {entry} is in ~/{name}, where credentials are kept. Skills cannot come from there.` (`{name}` is the folder, such as `.ssh`) |
| `link` | A link, to the listed folder or to a skill inside it, whose real folder is refused for one of these | The reason's message, ending `({entry} is a link to {real}.)` |
| `outside` | In the project's file: a path that leaves the project. Also `..` in a path that starts with `~/` | `skills: {entry} leaves the project. Use a path inside the project, or one that starts with ~/.` For `..` after `~/`: `skills: {entry} uses .. to leave your home folder. Write the full path instead.` |
| `absolute` | In the project's file: a full path | `skills: {entry} is a full path. In a project's file, use a path inside the project, or one that starts with ~/ or $HOME/.` |
| `not-a-skill` | A file | `skills: {entry} has to be a folder of skills.` |
| `relative` | In the user's file: a relative path | `skills: {entry} needs a full path or one that starts with ~/ or $HOME/. The user's defaults belong to no project.` |
| `variable` | A variable other than `$HOME`, or `~user` | `skills: {entry} uses a variable or a user name that does not work. Only ~/ and $HOME/ at the start are understood.` |

More than 50 lines is refused (`too-many`) with `skills: there are {n} skills, and a file may name 50 at most.` A skill folder with more than 500 files is only a warning.

## When it is read

Minke reads both files each time it starts a container, a VM, or an agent in one, and when a session is created. It does not watch them. Sessions on this computer use nothing of them but the [path of Claude Code](#the-path-of-claude-code). Work that is under way goes on with the old settings.

When the result differs from what the sandbox was made of, the sandbox is deleted and made again, and `setup` runs again. The worktree, the conversation, and the caches stay. What else was in the sandbox is lost, except for the images and volumes of a VM's [own Docker](sandbox.md#docker-in-a-vm). Its [shells](terminal.md) end.

`runtime` only counts for new sessions. One that exists stays where it is, whatever the files say later, and takes the other settings as they are. Only the user moves it, [in the Environment window](sandbox.md#another-kind-of-sandbox).

## Approval

The file names an image and commands that run with the user's token of Claude in reach, and it can arrive with a `git pull`. So nothing runs until the user has approved its exact content. The new-session screen, [Settings](#in-settings), and the [Environment window](sandbox.md#the-environment-window) show what is in it, and ask.

- That goes for `runtime = "host"` too, so a `git pull` cannot take the sandbox away unseen. A user who chooses this computer or the [project folder](../projects/projects.md#in-the-project-folder) for one session needs no approval, since nothing of the file is used then.
- An approval counts for one content in one project. Any edit, also to a comment, needs a new one. Going back to an approved content does not.
- A change through the API, which Settings uses, is approved at once, since the user made it.
- An approval names the `revision` that the user has seen. If the file is another by then, the answer is [`sandbox-config-changed`](../api/problems.md#sandbox-config-changed).
- Until then, sessions cannot be created, and messages in existing ones are [held](../agents/agent-runner.md#problems-and-holds).

An image is approved by its name. When somebody pushes another image under the same tag, Minke does not notice. A digest, `name@sha256:…`, rules that out.

An `image_archive` is approved by its path, not by what is in it, so a new build needs no approval. That is safe because only the user can put a file there. Minke refuses one that Git tracks, since a `git pull` could replace it, and one in the worktree of a session, where an agent can write.

## An image from a file

`image_archive` names a file that `docker save` or `docker buildx build` wrote. [The guide](../../guides/own-vm-image.md) shows how to use one.

- Each time the settings are read, Minke looks which image is in the file. Its name is then `minke-local/<project>:<start of the image's ID>`. So a build that changed the image makes a new VM at the next start, and one that changed nothing does not, though the file differs.
- The ID is the digest of the image's configuration, as in `docker images`.
- The image is imported when the VM is made, and that also removes older ones of the project that no VM uses. So one old image usually stays until the next import. The file stays too.
- Names in the file are left out of the import. One could be that of Minke's own image, and take its place for every project.
- A file that is missing, not complete, compressed, for another processor, or that holds several images is an error that says what to do. Minke never takes another image instead.
- A session in Docker does not use the file. If the project names no `image` for it, it does not start.

`backend/internal/adapters/imagearchive/` reads the files.

## Changes through the API

| Route under `/api/v1/projects/{projectId}/` | Does |
| --- | --- |
| `GET sandbox-config` | Returns what the file says, the defaults, what counts of both, and what is wrong with it |
| `PUT sandbox-config` | Writes the file, which is created if need be |
| `POST sandbox-config/approve` | Approves a revision |

`GET` with `?runtime=` says what a session gets that chooses this one instead of the project's, and why it could not start there.

`imageArchive` in the answer is the image that was found in the file, and `imageArchiveCommand` a command that builds one.

`GET` and `PUT /api/v1/sandbox-defaults` do the same for the user's defaults.

`PUT` takes all settings. One that is missing is taken out of the file, and gets its default. `expectedRevision` is the revision that the change is based on, so an edit in between is never overwritten. A file that waits for approval cannot be changed: its other lines would be approved unseen.

Lines that do not change stay as they are, with their comments. A comment on a line that does change is lost.

## In Settings

Settings edits the files through these routes: the user's defaults under **Sandbox**, and each project's file under its name.

- A file that waits for approval is shown for approval first. One that cannot be used has to be fixed in an editor.
- "MicroVM" cannot be chosen while this computer [cannot run any](sandbox.md#vms). The reason is beside it.
- An empty field is not in the file, and shows the default that counts.
- When the file has changed since it was opened, nothing is written. What was typed stays until the user discards it.
- A path of Claude Code that cannot be used is refused, with the reason beside its field. So is a path of skills, beside its row, and a folder with very many files has its warning there.
- Closing Settings with changes that are not saved asks first.

## Verification

- `backend/internal/domain/sandbox/config/skills_test.go` has tests for both lists and the refusal before anything is written. `backend/internal/domain/skill/` has those for each refused path.
- `backend/internal/domain/sandbox/config/` has tests for the rules, defaults, approvals, and what a sandbox is made of.
- `backend/internal/adapters/sandboxfile/` has tests with real files: links that lead out of the project, comments, and copies.
- `backend/internal/adapters/imagearchive/` has tests for each way in which Docker writes an image, and for files that cannot be used. An import into a real VM is among the [tests with VMs](../../guides/testing.md#tests-with-vms).
- `backend/tests/api/sandbox_config_test.go` covers the routes, and the path of Claude Code down to the next start. `docker_test.go` beside it changes the settings of a running container and VM.
- `frontend/e2e/projects.spec.ts` covers a broken file and its approval on the new-session screen.
- `frontend/src/features/settings/sandbox-form.test.ts` and `frontend/e2e/settings.spec.ts` cover Settings, down to the file on the disk.
- `backend/internal/adapters/claude/host_command_test.go` covers which program is started, and what is said when it cannot be.
- Not covered: a CLI from npm with a real `node`, and the packaged app started from Finder. Also archives from Podman, and two programs that write the file in the same instant.
