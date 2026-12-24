# Development environment

The ports, logs, and generated files behind the Make targets. `make help` lists the targets themselves. To use them, see [Run Minke](../../guides/development.md).

## Ports

| Started by | UI | API |
| --- | --- | --- |
| `make up` | Free port, then kept for this worktree | Free port, then kept for this worktree |
| `scripts/app up` | Free port at every start | Free port at every start |
| `make dev` | 1440 | Free port at every start |
| `make dev-web`, `make dev-api` | 1440 | 1441 |
| `make test-e2e` | Free port | Free port for every test |
| `make docs-serve` | 8000 | None |

`make up` keeps its state, including the ports, in `.stack/`.

## Files

A local copy stores its [files](../api/storage.md) in `scratch/local/`, so its database is in `scratch/local/db/`. Each worktree has its own. To start afresh, stop the copy and delete the folder.

`.env.local` in the root, which git ignores, can set any [`MINKE_` variable](../api/local-api.md#files-and-programs) for `make up`, `make dev`, and `make dev-api`. A relative `MINKE_APP_PATH` starts at the root. A variable that is already set wins.

```text
MINKE_APP_PATH=scratch/other
MINKE_CLAUDE_COMMAND=/opt/homebrew/bin/claude
```

## Logs

| Started by | Where |
| --- | --- |
| `make up` | `.stack/api.log` and `.stack/web.log` |
| `scripts/app up` | `.stack/app/`. See [App CLI](app-cli.md#processes-and-files) |
| `make dev` | The terminal, and `~/Library/Logs/com.github.cgund98.minke/minke-api-dev.log` |
| Packaged app | `~/Library/Logs/com.github.cgund98.minke/minke-api.log` |
| `make test-e2e`, for a failed test | `minke-api.log` in the test's report |

## Generated files

| File | Made from | By |
| --- | --- | --- |
| `openapi/openapi.json` | The Go routes and `backend/api/v1/` | `make generate` |
| `frontend/src/api/schema.d.ts` | `openapi/openapi.json` | `make generate` |
| `backend/internal/adapters/guest/programs/` | `backend/cmd/minke-guest/` | `make guest` |
| `site/` | `docs/` | `make docs` |

The first two are committed, and the others are not. `make up`, `make dev-api`, and the build of the app make the third by themselves.

## Verification

CI fails when the committed files are out of date. Nothing checks the ports, files, and logs on this page: their sources are `scripts/stack.sh`, `scripts/dev-env.sh`, `backend/internal/config/config.go`, `frontend/vite.config.ts`, and `frontend/src-tauri/src/sidecar.rs`.
