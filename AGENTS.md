# Project instructions

Minke is a desktop workbench around agent CLIs. It has no agent loop of its own.

Read [the roadmap](docs/roadmap.md) first, then the [concepts](docs/concepts/architecture.md) and `docs/reference/` pages for the area you are changing. The roadmap also lists what is undecided: ask about those, do not pick.

Before you change code, read the instructions for its area:

- [backend/AGENTS.md](backend/AGENTS.md): the Go API
- [frontend/AGENTS.md](frontend/AGENTS.md): the Svelte UI and the Tauri shell

| Path | Role |
| --- | --- |
| `backend/` | Go API with all business logic |
| `frontend/src/` | Svelte 5 UI, built with plain Vite |
| `frontend/src-tauri/` | Rust shell: the window, OS features, and the API's lifetime |
| `openapi/openapi.json` | Generated from Go; the source of the UI's types |
| `docs/` | The book: `concepts/`, `tutorials/`, `guides/`, `reference/`, and the roadmap |

## Finishing a change

1. **Tested.** A test fails without your change. Which kind goes where: [Testing](docs/guides/testing.md).
2. **Seen working.** Run your own copy with `scripts/app up`, use it with [its commands](docs/reference/codebase/app-cli.md), look at a screenshot, read the log, then `scripts/app down`.
3. **Documented.** The page that owns the area is still true, and a new page is in the right module: [Documentation](docs/guides/documentation.md).
4. **Clean.** `make fix`, `make lint`, and `make test` pass. Run single layers while you work: `make test-api`, `make test-e2e`.
5. **Reported.** Say what you ran, what you saw, and what you did not check.

Do not weaken, skip, or delete a test to make it pass. If it is wrong, say why.

## Everywhere

- Use American English spelling everywhere: code, comments, UI text, and docs. For example, `color`, not `colour`.
- Specs for work in progress go in `scratch/specs/`, which git ignores. Never commit them; `docs/` describes only what is built.
- Create a folder when its first code lands, not before.
- CI runs the same Make targets, except the end-to-end tests. Run those yourself. Change the targets and workflows together.
