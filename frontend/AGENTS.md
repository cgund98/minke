# Frontend instructions

The Svelte UI in `src/`, and the Tauri shell in `src-tauri/`. The [root instructions](../AGENTS.md) apply too. Paths here start at `frontend/`.

## UI

- Business rules belong in the API, not here.
- Runes only. Use `$derived` for computed values, and `$effect` only to drive something outside Svelte.
- `src/features/<name>/` holds product UI, `src/components/ui/` generic parts, `src/state/` what several features read, `src/api/` typed HTTP, and `src/app/` the window.
- Only `src/infra/` imports `@tauri-apps/*`, so the UI also runs in a browser.
- Read [Design language](../docs/reference/codebase/design-language.md) before you add or restyle anything on screen. Colors come only from the names in [tokens.css](src/styles/tokens.css), and have to work in every [palette](src/styles/palettes.css).
- Build menus, dropdowns, dialogs, tabs, and anything else that opens or takes the keyboard on [Bits UI](https://bits-ui.com), styled with the classes in [bits.css](src/styles/bits.css). Do not write your own.
- Projects, sessions, chats, worktrees, files, branches, code reviews, sandboxes, and terminals come from the API. The choice of a sandbox and most settings are [sample data](../docs/reference/codebase/repository.md#sample-data) for now, shown with `?sample`. What stands in for the API is in `src/mock/`; nothing outside it may invent product rules.
- Never edit [schema.d.ts](src/api/schema.d.ts) by hand. `make generate` writes it from the Go API.

## Tauri shell

- It owns the window, OS features, and the API's lifetime. Product data goes over HTTP, not through Tauri commands.
- A new command needs a function in [commands.rs](src-tauri/src/commands.rs), or in a file of its area such as [open_in.rs](src-tauri/src/open_in.rs), a permission in [api.toml](src-tauri/permissions/api.toml), a wrapper in [infra/shell.ts](src/infra/shell.ts), and an answer in [e2e/shell.ts](e2e/shell.ts), which stands in for the shell in tests.
- No automated test opens the real window. After a change, do [the manual checks](../docs/guides/testing.md#the-tauri-shell).

## Tests

- Unit tests sit beside the code as `*.test.ts`. End-to-end tests go in `e2e/`, and import `test` from [e2e/test.ts](e2e/test.ts). See [End-to-end tests](../docs/guides/testing.md#end-to-end-tests).
- While you work: `make test-web`, and `make test-e2e ARGS="-g 'part of the name'"`. Before you finish: `make lint-web` and `make test-e2e`, which CI does not run. For Rust: `make lint-rust` and `make test-rust`.
- Look at what you changed: `scripts/app up`, then `scripts/app snapshot`, `click`, and `screenshot`. See [App CLI](../docs/reference/codebase/app-cli.md).
