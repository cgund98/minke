# Repository

Where code goes, and what may depend on what. [Architecture](../../concepts/architecture.md) explains why.

## Top level

| Path | Holds |
| --- | --- |
| `backend/` | The Go API |
| `frontend/src/` | The UI |
| `frontend/src-tauri/` | The Tauri shell |
| `frontend/app-cli/` | The [app CLI](app-cli.md), which `scripts/app` starts |
| `openapi/` | The generated API description |
| `scripts/` | What the Make targets run |
| `resources/docker/` | The images for agents, in [containers](../sandboxes/sandbox.md#the-image) and [VMs](../sandboxes/sandbox.md#the-image-for-vms), and the Compose file that builds and pushes them |
| `resources/dev-container/` | The image for agents that work on Minke itself, and [how to use it](../../guides/development.md#let-an-agent-work-on-minke) |
| `docs/` | This book |

## Backend

| Layer | Path | Role |
| --- | --- | --- |
| Presentation | `backend/internal/presentation/httpapi/` | Routes. Validate, call a service, map the result |
| Domain | `internal/domain/` | Rules, and the interfaces they need. No I/O |
| Adapters | `internal/adapters/` | Databases, programs, and services behind those interfaces |

The domain has a folder per area, which also defines that area's events, and `events/` for the [bus](../api/events.md) that carries them. Dependencies point at the domain. `backend/internal/bootstrap/` builds everything. `backend/api/v1/` holds the public types, one folder per area.

| Area in `backend/internal/domain/` | Holds |
| --- | --- |
| `project/` | [Projects](../projects/projects.md): Git repositories |
| `session/` | Sessions: work in a project, with a sandbox and an agent |
| `worktree/` | The sessions' [worktrees](../projects/worktrees.md), and who may work in one |
| `branch/` | What is on their [branches](../projects/branches.md), and the steps on them |
| `worktreefiles/` | The [files](../projects/files.md) in them, to look at |
| `attachment/` | Copies of the files that people [attach](../agents/attachments.md) to messages |
| `filecontent/` | What a [file](../projects/files.md#reading-a-file) holds, as far as a window can show it |
| `picture/` | Which files are [pictures](../agents/attachments.md#images), and how large |
| `sandbox/` | The [sandbox engine](../sandboxes/sandbox.md) |
| `sandbox/config/` | How each project [wants its sandboxes](../sandboxes/sandbox-config.md) |
| `terminal/` | The shells in the [terminals](../sandboxes/terminal.md) |
| `chat/` | What people do in the chats with the [agents](../agents/agent-runner.md) |
| `agent/` | The [agent runner](../agents/agent-runner.md) |
| `db/` | [Transactions](../api/storage.md#transactions), for services that change several things at once |
| `keyedlocks/` | A lock per session, for the areas above |
| `health/` | The health check |

| Adapter in `backend/internal/adapters/` | Provides |
| --- | --- |
| `claude/` | Claude Code as an agent |
| `fakeagent/` | The agent of the [end-to-end tests](../../guides/testing.md#end-to-end-tests). Only in a build with the tag `fakeagent` |
| `docker/` | [Containers](../sandboxes/sandbox.md#containers) |
| `microsandbox/` | [VMs](../sandboxes/sandbox.md#vms) |
| `guest/` | [`minke-guest`](../sandboxes/sandbox.md#in-the-sandbox), the helper that runs inside |
| `runtimecontract/` | No adapter: the [tests](../../guides/testing.md#tests-with-docker) that each runtime that isolates has to pass |
| `hostports/` | Ports on this computer that lead to [servers in sandboxes](../sandboxes/sandbox.md#servers) |
| `hostsandbox/` | The sandbox that restricts nothing |
| `programterminal/` | [Terminals](../sandboxes/sandbox.md#programs-with-a-terminal) for programs on this computer and, through `minke-guest`, in VMs |
| `imagearchive/` | `.tar` files with [images for VMs](../sandboxes/sandbox-config.md#an-image-from-a-file) |
| `sandboxfile/` | The projects' `.minke/sandbox.toml` |
| `agentprocess/` | Agent CLIs inside sandboxes. The only package that knows both engines |
| `sqlite/` | The [database](../api/storage.md), with the repositories in `repo/` |
| `folders/` | The user's folders: checks, and the files in worktrees. Copies of attached files |
| `git/` | Git: folders, worktrees, branches, and ignore rules |
| `github/` | GitHub as the host of [code reviews](../projects/code-reviews.md), through `gh` |

## Frontend

| Path | Holds |
| --- | --- |
| `frontend/src/app/` | The window itself |
| `frontend/src/api/` | Typed HTTP |
| `frontend/src/features/` | Product UI, one folder per area: `navbar`, `new-session`, `chat`, `composer`, `sidebar`, `quit`, `settings` |
| `frontend/src/components/ui/` | Generic parts, with no product words in them |
| `frontend/src/state/` | Stores and types that several features read |
| `frontend/src/mock/` | The [sample data](#sample-data), and stand-ins for rules the API will own |
| `frontend/src/infra/` | The only code that imports `@tauri-apps/*` |
| `frontend/src/styles/` | Colors, global styles, and the look of Bits UI parts |

Screens get their projects and sessions from a `Workspace`, an abstract class in `frontend/src/state/workspace.svelte.ts`. There are two:

| Workspace | Shows |
| --- | --- |
| `LiveWorkspace` in `state/live-workspace.svelte.ts` | What the API has, kept up to date by its [events](../api/events.md). Each session is a `LiveSession`, which holds the chat while it is on the screen |
| `SampleWorkspace` in `mock/workspace.svelte.ts` | The sample data |

## Sample data

With `?sample` before the `#` in the address, such as `/?sample#/new`, the UI shows sample projects and sessions instead of real ones. That is how to see what is built ahead of the API. The terminals there run nothing. It plays out replies with timers, and forgets everything on a reload.

Each sample session holds its own `branch`, `environment`, and `sidebar`, all in `frontend/src/state/`. What happens to them is pretended in one file each, which the API will replace. When the API gets an area, its part of `mock/` goes.

| File in `frontend/src/mock/` | Stands in for |
| --- | --- |
| `git.ts` | Git on the sample sessions, and code reviews with their checks. What the buttons say comes from `state/branch-steps.ts`, for live sessions too |
| `sandbox.ts` | Starting and stopping a container or VM, and its facts |
| `files.ts` | The files of the sample worktrees. Live sessions have [real ones](../projects/files.md) |

## Addresses

The screen is in the address, after the `#`:

| Address | Shows |
| --- | --- |
| `#/` | The most recent session, or the new-session screen when there is none |
| `#/new/<project>` | A new session. Without a project, it asks for one |
| `#/sessions/<id>` | A session. In the sample data, the ID is `<project>/<worktree>` |
| `#/settings` | Settings, over the screen that was open |

How it looks is in [Design language](design-language.md).

## Verification

`frontend/eslint.config.js` refuses Tauri imports outside `infra/`. In Go, the `depguard` rules in `backend/.golangci.yml` check imports:

- The domain may import only itself and the standard library, without the packages that do I/O. Its tests may also use testify.
- Adapters may not import presentation or bootstrap.

They see imports, not behavior: a domain package could still read the clock, for example.
