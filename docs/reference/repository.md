# Repository

Where code goes, and what may depend on what. [Architecture](../concepts/architecture.md) explains why.

## Top level

| Path | Holds |
| --- | --- |
| `backend/` | The Go API |
| `frontend/src/` | The UI |
| `frontend/src-tauri/` | The Tauri shell |
| `openapi/` | The generated API description |
| `scripts/` | What the Make targets run |
| `docs/` | This book |

## Backend

| Layer | Path | Role |
| --- | --- | --- |
| Presentation | `backend/internal/presentation/httpapi/` | Routes. Validate, call a service, map the result |
| Domain | `internal/domain/` | Rules, and the interfaces they need. No I/O |
| Adapters | `internal/adapters/` | Databases, programs, and services behind those interfaces |

The domain has a folder per area, which also defines that area's events, and `events/` for the [bus](events.md) that carries them. So far the only area is `health/`. The adapter folder has no code yet; create it with its first file. Dependencies point at the domain. `backend/internal/bootstrap/` builds everything. `backend/api/v1/` holds the public types, one folder per area.

## Frontend

| Path | Holds |
| --- | --- |
| `frontend/src/app/` | The window itself |
| `frontend/src/api/` | Typed HTTP |
| `frontend/src/features/` | Product UI, one folder per area: `navbar`, `new-session`, `chat`, `composer`, `sidebar`, `settings` |
| `frontend/src/components/ui/` | Generic parts, with no product words in them |
| `frontend/src/state/` | Stores and types that several features read |
| `frontend/src/mock/` | Sample projects and sessions, and stand-ins for rules the API will own |
| `frontend/src/infra/` | The only code that imports `@tauri-apps/*` |
| `frontend/src/styles/` | Colors, global styles, and the look of Bits UI parts |

The UI asks the API only for its health. Projects and sessions live in `frontend/src/state/workspace.svelte.ts`, which starts from the sample data, plays out replies with timers, and forgets everything on a reload. When the API gets an area, its part of `mock/` goes.

Each session holds its own `branch`, `environment`, and `sidebar`, all in `frontend/src/state/`. What happens to them is pretended in one file each, which the API will replace:

| File in `frontend/src/mock/` | Stands in for |
| --- | --- |
| `git.ts` | Commit, squash, undo, push with a lease, pull requests, checks, and reviews |
| `sandbox.ts` | Starting and stopping a container or VM, and its facts |
| `files.ts` | The worktree's files and what they contain |

The screen is in the address, after the `#`:

| Address | Shows |
| --- | --- |
| `#/` | The most recent session, or the new-session screen when there is none |
| `#/new/<project>` | A new session. Without a project, it asks for one |
| `#/sessions/<project>/<worktree>` | A session |
| `#/settings` | Settings, over the screen that was open |

How it looks is in [Design language](design-language.md).

## Verification

`frontend/eslint.config.js` refuses Tauri imports outside `infra/`. In Go, the `depguard` rules in `backend/.golangci.yml` check imports:

- The domain may import only itself and the standard library, without the packages that do I/O. Its tests may also use testify.
- Adapters may not import presentation or bootstrap.

They see imports, not behavior: a domain package could still read the clock, for example.
