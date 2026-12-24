# Terminal

The shells in the sidebar: when they live and end, what they can reach, and how they get to the window. The engine below them is described in [Sandbox](sandbox.md#programs-with-a-terminal).

## In the sidebar

**Terminal** in the list of windows opens a new shell each time, up to 10 in a session. Each is a tab with the lowest number that is free. The bar says where it runs: "Inside the container", "Inside the VM", or "On this computer", where nothing restricts it.

A shell needs a sandbox that runs, or whose setup has failed. Opening a tab does not start one, but has a button that does.

| What happens | The shell |
| --- | --- |
| Another tab, pane, or session is in front | Goes on |
| The page reloads | Goes on, and its tab comes back |
| Its tab is closed | Ends, with all that it started. Nobody asks |
| `exit`, or a crash | Ends. The tab keeps the output, and offers a new shell |
| The sandbox is stopped, restarted, or rebuilt, also to apply [changed settings](sandbox-config.md#when-it-is-read) | The same |
| Nothing uses a VM for [30 minutes](sandbox.md#idle-vms) | The same, unless it runs a command. One in the background, such as with `&` or `nohup`, does not count |
| The session is deleted | Ends |
| Minke quits | Ends. While it runs a command, Minke [asks first](../api/local-api.md#quitting) |

- **A new shell starts in the folder of the last one,** and nothing else is kept. The folder is looked up one second after Enter was pressed, so a `cd` just before the end is lost. If the folder is gone, the shell starts in the worktree.
- After a reload, a tab whose shell had ended has a new shell. Which pane a tab was in is forgotten.
- Only one window shows a terminal. A second one takes it over, and the first offers to take it back.

## Development servers

The bar lists the [servers](sandbox.md#servers) that listen in the container or VM, such as "5173 ↗". Each leads to the right address on this computer, which is not the number that the server prints. The list is that of the whole sandbox, whichever tab started them, and is read every 3 seconds while a terminal is on screen.

- Two sessions of a project can run the same servers at the same time.
- **A page that calls a second server by a fixed address does not reach it.** `http://localhost:8080` in a browser is this computer's port, not the sandbox's. Let the first server pass the calls on, as Vite's `proxy` does: that happens inside.
- Browsers keep cookies for `localhost` whatever the port, so sessions share them.
- Claude and all servers share the sandbox's [memory](sandbox-config.md#the-file). When it runs out, a container may stop, with every shell in it. In a VM, one program is killed.

On this computer, the printed address is right, and nothing is listed. Two sessions can collide on a port there.

## What does not work

- **`git commit` in a container or VM.** The repository's `.git` is [read-only](sandbox.md#containers) there. Commit in Branch.
- **`claude` in a container or VM** is not signed in: only the Claude that Minke starts gets the [token](sandbox.md#signing-in).
- Programs cannot write to the clipboard, and the titles that they set are ignored. An address in the output is a link only if the program marks it as one.

## Keyboard and screen readers

| Key | Does |
| --- | --- |
| Ctrl+Shift+Tab | Leaves the terminal for its tab. Tab alone belongs to the shell |
| Cmd+K | The search. Ctrl+K belongs to the shell |

**Screen reader support** is a button in the bar that shows when the keyboard reaches it. Minke remembers it. It is off at first, because xterm.js then drops text that comes without a key, such as from the emoji picker.

## How it works

```text
xterm.js ◄── output, server-sent events ── domain/terminal ── sandbox engine ── the shell
         ── input, size, position: POST ──►
```

`backend/internal/domain/terminal/` holds the terminals, in memory only. One goroutine reads each shell, also while no window shows it. `frontend/src/state/live-terminal.svelte.ts` is the window's side. It knows nothing of xterm.js, which `frontend/src/features/sidebar/terminal-screen.ts` holds and which is loaded with the first terminal.

The window chooses a terminal's ID. Each shell in it has one too, and every request names it, so a late key never reaches the next shell. The routes are in `openapi/openapi.json`, under `/api/v1/sessions/{sessionId}/terminals/{terminalId}`.

### Output

Each terminal on screen has a [stream of its own](../../concepts/architecture.md#events), two at most. Leaving the tab closes it. A window that comes back, or whose connection was lost, clears its screen and gets everything again:

| Event | Holds |
| --- | --- |
| `output` | Bytes in Base64, which may end within a letter, and `position`: how many the shell has written up to there |
| `replayed` | What was there before ends here. What follows is new |
| `ended` | `reason`, and `exitCode` if there is one. The last event |

| `reason` | Means |
| --- | --- |
| `exited` | The shell ended by itself |
| `sandbox_stopped` | The sandbox was stopped or restarted, for whatever reason |
| `taken_over` | Another window shows the terminal now. The shell goes on |
| `not_drawn` | The window has not said for 20 seconds that it draws. The shell goes on, and the window connects again |
| `gone` | There is no such shell, such as after a restart of the API |

- **Kept:** at least the last 256 KB, and up to twice as much. When the beginning is dropped, the modes that it had switched on and not reset are sent first, and the program is told to draw again. So `vim` comes back whole.
- **A fast program waits for the window,** as in any terminal. The window says after every 64 KB how much it has drawn, and the API sends at most 256 KB more than that.

### Input

- The window sends one request at a time, and gathers what is typed meanwhile. A request that failed is not sent again, because a command could run twice.
- **Nothing is sent before `replayed` is drawn.** Programs ask a terminal questions, and xterm.js answers by typing. An old question would get a second answer, which the shell would take for a command.
- **On this computer, input that nobody reads for 2 seconds is dropped,** such as a large paste while a server runs, and the window says so. Ctrl+C gets past any input that is not read: Minke drops that input and sends the signal itself, so no `^C` shows. A program that takes Ctrl+C as a key, such as `vim`, gets the key. In a container, such a paste waits inside Docker, and Ctrl+C behind it. Closing the tab works. In a VM, `minke-guest` does the same as on this computer, and the window says it [with the next key](../api/problems.md#earlier-input-not-read), which arrives.
- Input and output are never logged. The requests that come with each key are at the debug level.

## Verification

- `backend/internal/domain/terminal/` has tests for starting, numbers, attaching, slow windows, folders, and trimmed output, on a fake clock.
- `backend/tests/api/terminals_test.go` runs real shells through the real API, and measures how soon a key comes back. `isolated_terminals_test.go` beside it does so in containers and VMs, with the same port in two sessions. It needs [Docker](../../guides/testing.md#tests-with-docker) or [`msb`](../../guides/testing.md#tests-with-vms).
- `frontend/src/state/live-terminal.test.ts` covers input, drawing, and lost connections, and `frontend/src/features/sidebar/LiveTerminal.test.ts` what the window says in each state.
- `frontend/e2e/terminal.spec.ts` runs servers in two tabs, reloads, restarts the sandbox, and leaves by keyboard.
- Not covered: copying, an input method such as Japanese, a real screen reader, and shells on Linux without a container or VM.
