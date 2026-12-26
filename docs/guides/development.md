# Run Minke

You need Go, Rust, Node.js 24, and pnpm. `make lint` needs [golangci-lint](https://golangci-lint.run), `make dev-api` needs [air](https://github.com/air-verse/air), and the docs need [uv](https://docs.astral.sh/uv/). Then run `make setup` once per checkout.

Ports and log files are in [Development environment](../reference/codebase/environment.md).

## Look at a change while you work

Each worktree can run its own copy in the background.

1. `make up` builds the API and starts it with the UI. It prints the URLs.
2. Open the UI's URL, or save a screenshot to `.stack/shot.png` with `make shot`. `PAGE=` picks the page, `OUT=` the file.
3. The UI reloads by itself. After a Go change, run `make up` again.
4. `make down` stops both. Do this when you finish.

`make status` shows the URLs, health, and log files again.

To use a copy from the command line, as a coding agent does, see [App CLI](../reference/codebase/app-cli.md).

`make up` runs in a browser, without the Tauri shell, and [without a token](../reference/api/local-api.md#development-mode).

## Run the desktop app

`make dev` opens the window with the real sidecar and rebuilds on a Rust or UI change. It rebuilds the API only when you start it again. Only one checkout can run it at a time.

`make build` makes the packaged app. [Build the desktop app](build-desktop-app.md) has the steps from a fresh Mac.

## Run one half in the foreground

`make dev-api` runs the API and reloads it on a change. `make dev-web` runs the UI against it.

## Change a route or its types

Run `make generate` after the Go change, and commit the files it writes. CI fails when they are out of date.

## Let an agent work on Minke

Minke's own `.minke/sandbox.toml` gives sessions in this repository a [container](../reference/sandboxes/sandbox.md#containers) with all of these tools, and WebKit for the end-to-end tests. Build its image once, on a computer with an arm64 processor, such as a Mac with Apple silicon:

```bash
docker compose -f resources/dev-container/compose.yml build
```

Then start a session, and [approve](../reference/sandboxes/sandbox-config.md#approval) the settings.

- After a change to `resources/dev-container/agent.Dockerfile`, raise the tag in `compose.yml` beside it and in `.minke/sandbox.toml`, and build again.
- When you update `@playwright/test`, change `PLAYWRIGHT_VERSION` in the Dockerfile too.
- The container has no Docker, so `make test-docker` and `make test-microvm` do not run in it. `make dev` and `make build` are for the Mac: the container has no screen.
- Three end-to-end tests fail there and pass on a Mac: the two in `deletions.spec.ts` about a change that was written late, and "goes on after the API crashed". Run `make test-e2e` on the Mac before you merge.
