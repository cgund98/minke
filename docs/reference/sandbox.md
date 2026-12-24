# Sandbox

What a sandbox is to Minke, and how it is started, stopped, and repaired. [Security](../concepts/security.md#what-an-agent-can-do) says what the present one protects from: nothing.

## The host sandbox

There is one runtime, `backend/internal/adapters/hostsandbox/`. **It restricts nothing.** Programs run on this computer as the user, with all of the user's files, network, and credentials. `GET /api/v1/sessions/{sessionId}/sandbox` says so with `isolated: false`.

It gives a session the life cycle of a real sandbox, so that a container or VM can replace it behind the same interface, `sandbox.Runtime`. What it does do:

- Programs start in the session's [worktree](worktrees.md).
- `MINKE_` variables are taken out of their environment.
- Stopping the sandbox ends every program in it, with what those started.

It finds a program's descendants by a marker in their environment. One that clears its environment and leaves its process group can escape. One that Minke may not end, such as what `sudo` started, is reported as an error after all others have ended.

## Commands

`POST /api/v1/sessions/{sessionId}/sandbox/{command}` waits for the result, and returns the state.

| Command | Does |
| --- | --- |
| `start` | Makes it run, from wherever it is |
| `retry` | The same, and tries a failed setup again |
| `stop` | Ends its programs and stops it. Waiting messages are [held](agent-runner.md#problems-and-holds) first |
| `restart` | Stop, then start |
| `rebuild` | Deletes the sandbox and makes a new one. The folder stays |

The folder is the session's [worktree](worktrees.md). Commands wait until it is created, and fail when it cannot be used. They never delete it. Deleting a session deletes its sandbox.

## How it recovers

Each sandbox has a row in the database, which is written before the runtime is called. So whatever exists, a row explains. One goroutine per sandbox does its work, and a later command can replace the one at work.

At the start of the API, and after an outage of the runtime, each sandbox is looked at again: programs of an earlier Minke are ended, and what was being torn down is finished. A damaged file of the host sandbox counts as a missing one, and is logged. Every 30 seconds Minke checks that the runtime still answers.

## Verification

- `backend/internal/domain/sandbox/` has tests for the commands, their order, crashes, and outages, with a scripted runtime.
- `backend/internal/adapters/hostsandbox/` has tests with real processes: descendants, leftovers, damaged files, and the environment.
- `backend/internal/adapters/agentprocess/` has tests for the engine, the runtime, and the database together.
- Not covered: a runtime that isolates. There is none.
