# Backend instructions

The Go API. The [root instructions](../AGENTS.md) apply too. Paths here start at `backend/`.

## Structure

- `internal/presentation/httpapi` → `internal/domain` ← `internal/adapters`. The domain does no I/O and declares the interfaces it needs. [bootstrap](internal/bootstrap/bootstrap.go) wires them. `make lint-go` checks the imports; do not add a library to the domain's allowlist without asking.
- Public types live in `api/v1/<area>/schemas.go`. Name a body after what it holds, never `Response`: names must be unique across the API, or it panics at startup.
- End the name of every event payload, the `Data` of an event, in `Payload`: `chat.ChangedPayload` in the domain, `ChatChangedPayload` in `api/v1/`. Constructors (`NewChanged`) and type names (`TypeChanged`) go without. See [Add an event](../docs/reference/api/events.md#add-an-event).
- Never hold a database transaction across git, Docker, or network calls.

More: [Repository](../docs/reference/codebase/repository.md#backend).

## Adding a route

Types, domain, adapter, controller, `bootstrap`, an API test, then `make generate`. Commit the generated files. [Your first change](../docs/tutorials/first-change.md) walks through one.

## Security and output

- Every route sits behind [Guard](internal/presentation/httpapi/guard.go). Never log or store the token.
- Stdout belongs to the [handshake](../docs/reference/api/local-api.md#starting-and-stopping). Log with `slog`.
- When you change the handshake, change [sidecar.rs](../frontend/src-tauri/src/sidecar.rs) and [shell.ts](../frontend/e2e/shell.ts) with it.

## Tests

- Unit tests sit beside the code. API tests go in `tests/api/`, and import nothing from `internal/`.
- Use testify: `require`, `assert`, and `testify/mock` for interfaces. See [Go tests](../docs/guides/testing.md#go-tests).
- While you work: `go test ./internal/...` and `make test-api`. Before you finish: `make lint-go` and `make test-go`.

## Code review

For agents reviewing a backend change. Look first for what tests and linters miss: code that is right on its own and wrong when something else runs, fails, or stops at the same moment. Leave formatting, naming, and imports to `make lint-go`.

Read the callers and the shutdown path, not only the diff. For each goroutine, lock, process, and open resource in the change, answer the questions below.

**Goroutines and channels**

- What makes it stop, and who waits for it? "The process exits" is an answer only in `cmd/`.
- Can a send or receive block forever when the other side has returned early?
- Does exactly one side close the channel, after the last send?
- Can a slow reader, such as an event stream, hold up everyone else? Is every queue bounded?

**Shared state**

- Handlers run at the same time. What guards each field they share, and is it held for every read as well as every write?
- Is there a gap between a check and the act that depends on it? Two requests to start, stop, or delete the same thing must not both win. Prefer a database constraint or a conditional update to a check in Go.
- Is a lock held during I/O, a callback, or a channel send? Are locks always taken in the same order?
- Does a map, slice, or pointer leave the lock that protects it?

**Cancellation and shutdown**

- Does the request's context reach every blocking call? Work that must outlive the request needs an owner and a context of its own.
- Does cleanup still run after cancellation? It needs a fresh context with a timeout, such as `context.WithTimeout(context.WithoutCancel(ctx), …)`.
- Does everything fit in the 5 seconds that [main.go](cmd/minke-api/main.go) allows? The shell kills the process after 10. `http.Server.Shutdown` does not wait for hijacked connections, such as WebSockets.

**Clean-up**

- Follow every early return. Is each file, response body, row set, transaction, timer, and temporary folder released, once, and in the right order?
- When step 3 of 4 fails, what is left from steps 1 and 2? Undo it, or record it so that the next start can finish the job.
- After a crash or `kill -9`, does the next start find and repair what was left? Deferred calls did not run.
- Are child processes waited for, and their own children stopped too? `exec.CommandContext` kills only the direct child.
- Can clean-up delete something the user made? It must check that Minke created it, and stop when unsure.
- Are clean-up errors returned or logged, without hiding the first error?

**Evidence**

- Run `go test -race -count=20` on the packages that changed. A clean run is not proof: the detector sees only what the tests execute.
- A concurrency fix needs a test that fails without it. `time.Sleep` in a test is a finding; wait for a signal or use `testing/synctest`.

**Reporting**

Order findings by harm: lost user work or a leaked secret, then deadlocks and corrupted state, then leaks. For each, give the file and line, the exact sequence that goes wrong ("A reads, B deletes, A writes"), its result, and a fix. If you cannot write that sequence, call it a question. Say what you ran and what you did not check. If you find nothing, say so; do not fill the list.
