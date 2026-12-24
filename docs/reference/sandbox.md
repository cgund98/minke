# Sandbox

What a sandbox is to Minke, and how it is started, stopped, and repaired. [Security](../concepts/security.md#what-an-agent-can-do) says what each kind protects from.

There are two kinds, behind the interface `sandbox.Runtime`. A session gets one when it is created, and keeps it:

| `runtime` in the [settings](sandbox-config.md) | Sandbox |
| --- | --- |
| `docker`, the default | A Docker container |
| `host` | The host sandbox, which restricts nothing |

## Containers

`backend/internal/adapters/docker/` talks to the Docker on this computer: `DOCKER_HOST` if it is set, or else the usual sockets of Docker Desktop and OrbStack. Only a Unix socket works, since a Docker elsewhere cannot see the worktrees.

Each session has a container of its own, `minke-<session>-g<n>`. The number grows when the container is made again. Programs run in it with the user's number and group, in the home `/home/minke`. The container has the network, and also reaches servers on this computer.

What it sees of this computer is under the same path as outside, so that paths in the chat are true on both sides:

| Folder | Access |
| --- | --- |
| The session's [worktree](worktrees.md) | Write |
| The worktree's `.git` file, and the repository's `.git` | Read. Minke commits, from [outside](branches.md) |
| Claude's settings for the project, in Minke's [own files](storage.md#files), at `/minke/claude` | Write |
| The session's conversations | Write |
| The files [attached](attachments.md) to its messages | Read |
| `skills`, `agents`, `commands`, `rules`, and `output-styles` of the user's `~/.claude` | Read |
| The file with [Claude's token](#signing-in), at `/minke/claude-token` | Read |

The user's `CLAUDE.md` is copied. Their `settings.json` is not used: its hooks belong to this computer.

A repository whose own Git settings hold a password or token is refused, because everything in the container could read them. Those of its submodules and worktrees count too. The message names the setting and the file.

### In the container

`minke-guest`, from `backend/cmd/minke-guest/`, is copied into each container when it starts. It is the first process, starts and ends programs, and signs Claude in. `scripts/build-guest.sh` builds it for both kinds of processor, and the API embeds it. Without it, a container does not start and the message says to run `make guest`.

### Signing in

Claude's sign-in on this computer is not visible in a container. Instead:

1. Run `claude setup-token`.
2. Save the token in `~/.minke/secrets/claude-token`. `chmod 600` keeps other users out.

The next container that starts Claude has it, without a restart of Minke. All copies of Minke on this computer use this file. For another one, outside of any project, start Minke with its path in [`MINKE_CLAUDE_TOKEN_FILE`](local-api.md#files-and-programs). That one has to exist.

**Minke stores only the path, and never opens the file.** `minke-guest` reads it, inside, when Claude starts. To renew the token, change or replace the file. A container that runs keeps a replaced one, so Minke restarts it the next time Claude starts.

### The image

`cgundlach13/minke-docker-agent` is the default: Debian with `git`, `curl`, Python, and Claude Code, for `arm64` and `amd64`. It is made from `resources/docker/agent.Dockerfile`, and holds no compilers or other languages. Python can make virtual environments, which bring `pip`. A project that needs more builds its own image `FROM` it, and names it as its [`image`](sandbox-config.md#the-file).

To release a new one, change `CLAUDE_VERSION` in the Dockerfile to a version from Anthropic's stable channel, raise the tag in `resources/docker/compose.yaml` and in `GlobalDefaults`, and run:

```bash
docker compose -f resources/docker/compose.yaml build
docker compose -f resources/docker/compose.yaml push
```

Push before you release a Minke that names the new tag. Sessions that use the default then get a new container at their next start. Never push different content under a tag that is in use: [Minke does not notice](sandbox-config.md#approval).

Minke pulls an image that is missing, without credentials. An image from a private registry has to be there already: pull it by hand. It uses an image that is there as it is, and does not look for a newer one.

## The host sandbox

This is `backend/internal/adapters/hostsandbox/`. **It restricts nothing.** Programs run on this computer as the user, with all of the user's files, network, and credentials. `GET /api/v1/sessions/{sessionId}/sandbox` says so with `isolated: false`.

It gives a session the same life cycle as a container. What it does do:

- Programs start in the session's [worktree](worktrees.md).
- `MINKE_` variables are taken out of their environment.
- Stopping the sandbox ends every program in it, with what those started.

It finds a program's descendants by a marker in their environment. One that clears its environment and leaves its process group can escape. One that Minke may not end, such as what `sudo` started, is reported as an error after all others have ended.

macOS hides the marker on its own programs. So one of those that a shell leaves behind, such as a `sleep` started with `disown`, is not found once the shell has ended by itself. If Minke ends the shell, it finds the program through its parent.

## Programs with a terminal

The engine can start a program with a terminal, and without a named program that is an interactive shell. The [terminals](terminal.md) in the sidebar are such shells.

| | Container | Host sandbox |
| --- | --- | --- |
| Shell | `bash`, or else `sh`. No login shell, since that replaces the image's `PATH` | The user's `$SHELL` as a login shell, or else `/bin/zsh` on macOS and `/bin/sh` on Linux |
| Terminal | Docker's | One that Minke opens on this computer |

- **The prompt in a container is only the folder inside the worktree,** such as `src/api $`, and `$` at its top. Other folders show their full path. A `~/.bashrc` in the container is read after that, so a project can have a prompt of its own. On this computer, the prompt is the one of the user's shell.
- A shell starts in the folder that it is given. If that is gone, it starts in the worktree.
- All output comes in one stream, and has to be read until the program has ended.
- The engine can say where a shell is, and whether a command has its terminal.
- A program with a terminal does not hold back changed settings, as an agent does. The restart that they need ends it.
- If nothing else says so, a shell on this computer is told that text is UTF-8. An app started from the Finder has no such setting.
- When Minke ends one, it sends `SIGHUP` as well as `SIGTERM`, which an interactive shell ignores. In the host sandbox, only programs on a terminal that Minke opened get it.

## Coming up

Every start goes through these, and the state names the one at work: the worktree, the sandbox itself with its image, a check that the image has what is needed, and the project's `setup` commands. The [settings are read again](sandbox-config.md#when-it-is-read) first. `setup` runs once in each new sandbox. One that failed is not tried again by itself.

## Commands

`POST /api/v1/sessions/{sessionId}/sandbox/{command}` waits for the result, and returns the state.

| Command | Does |
| --- | --- |
| `start` | Makes it run, from wherever it is |
| `retry` | The same, and tries a failed setup again |
| `stop` | Ends its programs and stops it. Waiting messages are [held](agent-runner.md#problems-and-holds) first |
| `restart` | Stop, then start |
| `rebuild` | Deletes the sandbox and makes a new one. The folder stays |

If several Dockers are on this computer, Minke uses the one that has its containers. When another one answers, or Docker was reset, a session's container is out of reach, and the state says so with `elsewhere`. `rebuild` then makes a new one where Docker answers, and deleting the session works too. If the old Docker comes back, Minke removes what is left there.

The folder is the session's [worktree](worktrees.md). Commands wait until it is created, and fail when it cannot be used. They never delete it. Deleting a session deletes its sandbox.

## What is measured

`GET /api/v1/sessions/{sessionId}/sandbox/details` returns the container's name and ID, its image and limits, the memory it uses, what it sees of this computer, how far its setup is, and its [servers](#servers). `settings` says whether the project's settings have changed since it was made. Each call runs a program in the container, so ask only while somebody looks. The host sandbox has no numbers of its own.

## Servers

A program that listens in a container, such as a development server, is reached at an address on this computer. Two sessions can use the same port inside, and the port does not have to be known when the container is made.

- `sandbox/details` finds the ports, and opens one on `127.0.0.1` for each. It closes those whose server has gone. All of them close when the container stops.
- They are links in the Environment window, and in the bar of each [terminal](terminal.md#development-servers).
- Each connection runs `minke-guest dial <port>` in the container. So a server that listens only on localhost there, as Vite does, is reached too.
- The port outside is any free one, and stays the same while Minke runs, if it can. It is never the number inside on purpose: a container could otherwise take the place of a server that programs on this computer expect there.
- Left out are ports from 32768 on, which programs get when they do not care which, and all after the first 20.

`backend/internal/adapters/hostports/` holds the ports outside. The host sandbox needs none of this, and its servers are not listed.

## The Environment window

It is in the sidebar, and the button in the top bar that names the sandbox opens it. It shows the state, the [commands](#commands), a failed setup with the end of its output, servers as links, and what is measured. Settings that were edited can be [approved](sandbox-config.md#approval) there too. For a session without a container, it says that every file of the user is within reach. Stop and Restart ask first while Claude works, and Rebuild always does.

The state follows the event [`minke.sandbox.v1.changed`](events.md#event-types). The rest is read every 3 seconds while the window is open. "Open in" [starts an editor or Finder](worktrees.md#open-in-another-app) with the worktree.

## How it recovers

Each sandbox has a row in the database, which is written before the runtime is called. So whatever exists, a row explains. One goroutine per sandbox does its work, and a later command can replace the one at work.

At the start of the API, and after an outage of the runtime, each sandbox is looked at again: programs of an earlier Minke are ended, and what was being torn down is finished. Containers are found by their labels, `dev.minke.*`, and Minke touches no others. A damaged file of the host sandbox counts as a missing one, and is logged. Every 30 seconds Minke checks that the runtime still answers.

## Verification

- `backend/internal/domain/sandbox/` has tests for the commands, their order, crashes, and outages, with a scripted runtime.
- `backend/internal/adapters/hostsandbox/` has tests with real processes: descendants, leftovers, damaged files, the environment, and shells in a terminal.
- `backend/internal/adapters/hostports/` has tests with real connections.
- `LiveEnvironment.test.ts` in `frontend/src/features/sidebar/` covers what the window says in each state, and `frontend/e2e/environment.spec.ts` uses it with a host sandbox.
- `backend/internal/adapters/agentprocess/` has tests for the engine, the runtime, and the database together.
- `backend/internal/adapters/docker/` and `backend/tests/api/docker_test.go` have tests with real containers. They [need Docker and an image](../guides/testing.md#tests-with-docker), so CI does not run them.
- `backend/cmd/minke-guest/` has tests for what runs in the container, as far as it works outside of one.
- Not covered: Docker that quits and comes back while an agent works, pulling an image, and a real token.
