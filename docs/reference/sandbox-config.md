# Sandbox settings

How a project says what its [sandboxes](sandbox.md) are made of, when Minke reads that, and how the API changes it. The routes and types are in `openapi/openapi.json`, under Projects.

## The file

`<project>/.minke/sandbox.toml`, in the project's main worktree. It can be committed, so that everybody who works on the project gets the same sandbox. The one in a session's own worktree is not read.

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
| `image` | [Minke's own](sandbox.md#the-image) | A Linux image with `/bin/sh`, `git`, and `claude` on its `PATH`. Docker pulls it when it is missing |
| `runtime` | `"docker"` | Where new sessions work. `"host"` is this computer, in the [host sandbox](sandbox.md#the-host-sandbox), which **restricts nothing** |
| `memory_mb` | 4096 | From 512 to 65536. There is no swap on top |
| `cpus` | 2 | From 1 to as many as this computer has |
| `setup` | None | Shell commands that run in each new sandbox, in order |
| `copy` | None | Files that Git ignores, copied from the project into the worktree when they are missing there. Each by its name: patterns do not work |
| `caches` | None | Folders in the sandbox's home, as `~/path`. The project's sandboxes share them, and they outlive each one |
| `env` | None | Variables. **Not for secrets:** the file is often committed |

The defaults are `GlobalDefaults` in `backend/internal/domain/sandbox/config/settings.go`, unless the user has [others](#the-users-defaults). A setting that is unknown or out of range is an error, never ignored. `env` cannot set what Minke relies on, or anything that starts with `CLAUDE_`, `ANTHROPIC_`, or `MINKE_`: a repository could send the token elsewhere with it.

## The user's defaults

`sandbox.toml` in the [app path](storage.md#files) holds what the user wants for all projects. Settings shows its full path. It can have `image`, `runtime`, `memory_mb`, and `cpus`. The other settings belong to one project, and are an error here.

Each setting is looked up on its own: first in the project's file, then in the user's, and then in Minke's own defaults. So a project that only names an `image` still gets the user's `memory_mb`.

- It needs no approval, since it does not come from a repository.
- When it cannot be used, no sandbox starts in any project, and the message names this file.
- It can be a link, for example into a repository of settings. A change through Minke keeps the link.
- Each development copy has its own, since it has an app path of its own.

## When it is read

Minke reads both files each time it starts a sandbox or an agent, and when a session is created. It does not watch it. Work that is under way goes on with the old settings.

When the result differs from what the sandbox was made of, the sandbox is deleted and made again, and `setup` runs again. The worktree, the conversation, and the caches stay. What else was in the container is lost, and its [shells](terminal.md) end.

A session stays where it began, because `runtime` only counts for new ones. One that started in a container never moves to this computer, whatever the files say later. It takes the other settings as they are. One that started on this computer stays there too.

## Approval

The file names an image and commands that run with the user's token of Claude in reach, and it can arrive with a `git pull`. So nothing runs until the user has approved its exact content. The new-session screen, [Settings](#in-settings), and the [Environment window](sandbox.md#the-environment-window) show what is in it, and ask.

- That goes for `runtime = "host"` too, so a `git pull` cannot take the sandbox away unseen.
- An approval counts for one content in one project. Any edit, also to a comment, needs a new one. Going back to an approved content does not.
- A change through the API, which Settings uses, is approved at once, since the user made it.
- An approval names the `revision` that the user has seen. If the file is another by then, the answer is [`sandbox-config-changed`](problems.md#sandbox-config-changed).
- Until then, sessions cannot be created, and messages in existing ones are [held](agent-runner.md#problems-and-holds).

An image is approved by its name. When somebody pushes another image under the same tag, Minke does not notice. A digest, `name@sha256:…`, rules that out.

## Changes through the API

| Route under `/api/v1/projects/{projectId}/` | Does |
| --- | --- |
| `GET sandbox-config` | Returns what the file says, the defaults, what counts of both, and what is wrong with it |
| `PUT sandbox-config` | Writes the file, which is created if need be |
| `POST sandbox-config/approve` | Approves a revision |

`GET` and `PUT /api/v1/sandbox-defaults` do the same for the user's defaults.

`PUT` takes all settings. One that is missing is taken out of the file, and gets its default. `expectedRevision` is the revision that the change is based on, so an edit in between is never overwritten. A file that waits for approval cannot be changed: its other lines would be approved unseen.

Lines that do not change stay as they are, with their comments. A comment on a line that does change is lost.

## In Settings

Settings edits the files through these routes: the user's defaults under **Sandbox**, and each project's file under its name.

- A file that waits for approval is shown for approval first. One that cannot be used has to be fixed in an editor.
- An empty field is not in the file, and shows the default that counts.
- When the file has changed since it was opened, nothing is written. What was typed stays until the user discards it.
- Closing Settings with changes that are not saved asks first.

## Verification

- `backend/internal/domain/sandbox/config/` has tests for the rules, defaults, approvals, and what a sandbox is made of.
- `backend/internal/adapters/sandboxfile/` has tests with real files: links that lead out of the project, comments, and copies.
- `backend/tests/api/sandbox_config_test.go` covers the routes. `docker_test.go` beside it changes the settings of a running container.
- `frontend/e2e/projects.spec.ts` covers a broken file and its approval on the new-session screen.
- `frontend/src/features/settings/sandbox-form.test.ts` and `frontend/e2e/settings.spec.ts` cover Settings, down to the file on the disk.
- Not covered: two programs that write the file in the same instant.
