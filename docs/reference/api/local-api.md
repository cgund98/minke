# Local API

How the shell starts and stops `minke-api`, and what a request must carry. [Security](../../concepts/security.md) explains why. The routes are in `openapi/openapi.json`, and at `/docs` on a running copy.

## Starting and stopping

The shell and the API speak one JSON object per line over stdin and stdout.

| Step | From | Line |
| --- | --- | --- |
| 1 | Shell | `{"token":"<64 hex characters>"}` |
| 2 | API, once it listens on a free port | `{"event":"ready","addr":"127.0.0.1:<port>","version":"<version>"}` |
| 3 | Shell, on quit | `{"event":"shutdown"}` |

- The shell waits 15 seconds for step 2 and 10 seconds after step 3, then kills the process. The API gives open requests 5 seconds to end. Connections without a request are closed at once.
- When stdin closes, the API stops as if asked to. That covers a crash of the shell.
- When the API stops by itself, the shell emits `api-stopped` with the reason, and the UI offers to start it again.
- After step 2, stdout is unused. Logs go to stderr and a file.

The two ends are `backend/internal/sidecar/` and `frontend/src-tauri/src/sidecar.rs`. `frontend/e2e/shell.ts` imitates the second, for the end-to-end tests and the [app CLI](../codebase/app-cli.md).

## Quitting

Quitting [stops the agents](../agents/agent-runner.md#shutdown) and ends the [shells](../sandboxes/terminal.md). So the window asks first when that would cut something off, and names the sessions.

1. Closing the window or choosing Quit makes the shell emit `quit-requested`. Nothing closes yet.
2. The UI asks `GET /api/v1/running`. If nothing runs, it calls the command `quit`.
3. Otherwise it asks the person, and then calls `quit` or `stay`.

| Counts | Does not count |
| --- | --- |
| An agent with a turn or a background task under way, also while it waits for an answer, or after a failed turn | An agent that is idle, or whose last turn failed with nothing left running |
| A sandbox or agent that is being started or set up, whoever asked for it | |
| A shell that runs a command, such as a server or `vim` | A shell at its prompt, with jobs in the background or suspended |
| A shell that does not answer within a second | |

Jobs in the background are left out because some setups of `zsh` always have one.

**Quitting does not depend on a healthy window:**

- The UI does not ask when the API has stopped, or does not answer within 2 seconds.
- A second request, while the question of the first is open, quits at once. That covers a page that hangs.
- **Quit in the Dock, logging out, and `SIGTERM` do not ask.** macOS does not let Tauri hold those back. The same is true of the system's Quit command, so the menu has one of Minke's own, in `frontend/src-tauri/src/quitting.rs`.

## Files and programs

| Flag | Variable | Meaning |
| --- | --- | --- |
| `--app-path` | `MINKE_APP_PATH` | The folder for everything Minke [stores](storage.md). Required |
| `--db-subpath` | `MINKE_DB_SUBPATH` | The database's folder inside it. `db` by default |
| `--claude-command` | `MINKE_CLAUDE_COMMAND` | Name or path of Claude's CLI on this computer. `claude` by default. The [user's setting](../sandboxes/sandbox-config.md#the-path-of-claude-code) wins over it |
| `--claude-token-file` | `MINKE_CLAUDE_TOKEN_FILE` | Full path of your file with a token of Claude, for [containers and VMs](../sandboxes/sandbox.md#signing-in). `~/.minke/secrets/claude-token` by default, which may be missing |
| `--microsandbox-home` | `MINKE_MICROSANDBOX_HOME` | Full path of the folder with the program that runs [VMs](../sandboxes/sandbox.md#vms), their images, and their disks. `~/.minke/microsandbox` by default, which may be missing |
| `--gh-command` | `MINKE_GH_COMMAND` | Name or path of GitHub's CLI, for [code reviews](../projects/code-reviews.md#the-host). `gh` by default |

A flag wins over its variable. The shell passes `--app-path`.

## Who may call it

Every route sits behind `httpapi.Guard`, in `backend/internal/presentation/httpapi/guard.go`:

1. `Host` must be a loopback name. This stops DNS rebinding.
2. `Origin`, when sent, must be Minke's window. A request without one must not be marked cross-site by the browser.
3. The token must be in `Authorization: Bearer`. It is new at every start.

The token is never logged or stored. A refusal is a [problem](problems.md), like every other error.

## Development mode

`--dev` listens on a known port and asks for no token, so a browser can use the API through Vite's proxy. Rules 1 and 2 still apply.

## Verification

- `backend/internal/sidecar/sidecar_test.go` and the tests in `sidecar.rs` cover each end of the protocol.
- `backend/internal/presentation/httpapi/guard_test.go` covers every rule. `backend/tests/api/access_test.go` shows the guard is in front of the real routes, and `lifecycle_test.go` beside it covers stopping.
- `backend/tests/api/running_test.go` covers what counts as running, and `frontend/e2e/quit.spec.ts` the question.
- `frontend/e2e/startup.spec.ts` covers what the user sees when the API starts, fails, and crashes.
- Not automated: the real shell and API together. See [the manual checks](../../guides/testing.md#the-tauri-shell).
