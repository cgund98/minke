# Sandbox

What a sandbox is to Minke, and how it is started, stopped, and repaired. [Security](../../concepts/security.md#what-an-agent-can-do) says what each kind protects from.

There are three kinds, behind the interface `sandbox.Runtime`. A session gets one when it is created: the one that the project's [settings](sandbox-config.md) name, unless the user chooses another. It can be [changed](#another-kind-of-sandbox) later.

| `runtime` | Sandbox |
| --- | --- |
| `docker`, the default | A Docker container |
| `microvm` | A [VM](#vms) with a kernel and a Docker of its own |
| `host` | The host sandbox, which restricts nothing |

## Containers

`backend/internal/adapters/docker/` talks to the Docker on this computer: `DOCKER_HOST` if it is set, or else the usual sockets of Docker Desktop and OrbStack. Only a Unix socket works, since a Docker elsewhere cannot see the worktrees.

Each session has a container of its own, `minke-<sandbox's ID>-g<n>`. The number grows when the container is made again. Programs run in it with the user's number and group, in the home `/home/minke`. The container has the network, and also reaches servers on this computer.

What it sees of this computer is under the same path as outside, so that paths in the chat are true on both sides:

| Folder | Access |
| --- | --- |
| The session's [worktree](../projects/worktrees.md) | Write |
| The worktree's `.git` file, and the repository's `.git` | Read. Minke commits, from [outside](../projects/branches.md) |
| Claude's settings for the project, in Minke's [own files](../api/storage.md#files), at `/minke/claude` | Write |
| The session's conversations | Write |
| The files [attached](../agents/attachments.md) to its messages | Read |
| `skills`, `agents`, `commands`, `rules`, and `output-styles` of the user's `~/.claude` | Read |
| The file with [Claude's token](#signing-in), at `/minke/claude-token` | Read |
| The folders of the [skills](../agents/skills.md) that the settings name, at `/minke/listed/<slug>/.claude/skills/<name>` | Read |
| The files of the [agents](../agents/agents.md) that the settings name, at `/minke/listed/agents-<slug>/.claude/agents/<name>.md` | Read |

The user's `CLAUDE.md` is copied. Their `settings.json` is not used: its hooks belong to this computer.

A repository whose own Git settings hold a password or token is refused, because everything in the container could read them. Those of its submodules and worktrees count too. The message names the setting and the file.

### In the sandbox

`minke-guest`, from `backend/cmd/minke-guest/`, runs in containers and VMs. A container gets a copy when it starts, and a VM sees the file itself. It is the first process that Minke starts there, starts and ends programs, and signs Claude in. `scripts/build-guest.sh` builds it for both kinds of processor, and the API embeds it from `backend/internal/adapters/guest/`. Without it, no sandbox starts and the message says to run `make guest`.

### Signing in

Claude's sign-in on this computer is not visible in a container or VM. Instead:

1. Run `claude setup-token`.
2. Save the token in `~/.minke/secrets/claude-token`. `chmod 600` keeps other users out.

The next sandbox that starts Claude has it, without a restart of Minke. All copies of Minke on this computer use this file. For another one, outside of any project, start Minke with its path in [`MINKE_CLAUDE_TOKEN_FILE`](../api/local-api.md#files-and-programs). That one has to exist.

**Minke stores only the path, and never opens the file.** `minke-guest` reads it, inside, when Claude starts. To renew the token, change or replace the file. A sandbox that runs may keep a replaced one, so Minke restarts it the next time Claude starts.

### The image

`cgundlach13/minke-docker-agent` is the default: Debian with `git`, `curl`, Python, and Claude Code, for `arm64` and `amd64`. It is made from `resources/docker/agent.Dockerfile`, and holds no compilers or other languages. Python can make virtual environments, which bring `pip`. A project that needs more [builds its own image](../../guides/own-container-image.md) `FROM` it, and names it as its [`image`](sandbox-config.md#the-file).

To release a new one, change `CLAUDE_VERSION` in the Dockerfile to a version from Anthropic's stable channel, raise the tag in `resources/docker/compose.yaml` and in `GlobalDefaults`, and run:

```bash
docker compose -f resources/docker/compose.yaml build
docker compose -f resources/docker/compose.yaml push
```

Push before you release a Minke that names the new tag. Sessions that use the default then get a new container at their next start. Never push different content under a tag that is in use: [Minke does not notice](sandbox-config.md#approval).

The default for VMs is [another one](#the-image-for-vms).

Minke pulls an image that is missing, without credentials. An image from a private registry has to be there already: pull it by hand. It uses an image that is there as it is, and does not look for a newer one.

## VMs

`backend/internal/adapters/microsandbox/` runs each session in a small VM of its own, with [microsandbox](https://github.com/superradcompany/microsandbox) and its program `msb`. Choose them when an agent needs Docker, for example for dev containers: it gets a daemon of its own, which leads nowhere else. They need a Mac with Apple silicon.

**To set them up,** run `make microvm-runtime`. It fetches `msb` in the one version that Minke accepts, to `~/.minke/microsandbox/`, which all copies of Minke on this computer use. The first VM downloads the [image](#the-image-for-vms) to there too. Then choose "MicroVM" in [Settings](sandbox-config.md#in-settings), or set `runtime = "microvm"`. The packaged app does not bring `msb` yet.

When VMs cannot run, `GET /api/v1/sandbox-runtimes` says why, and so do Settings and the session. Minke never takes a container instead.

A VM sees the same [folders](#containers) as a container, under the same paths. What differs:

| | Container | VM |
| --- | --- | --- |
| Docker | None | Its own |
| Servers on this computer, and its local network | Reachable | **Not reachable** |
| Claude's settings, and [`caches`](sandbox-config.md#the-file) | Shared by the project's sessions | Each session has its own |
| Images | Those of the Docker on this computer | A store of their own. Images that you built [come from a file](sandbox-config.md#an-image-from-a-file) |
| A file that this computer replaces, as Git and most editors do | Seen at once | **Can be missing for up to 5 seconds** |
| Programs that watch files | See changes from this computer | **Do not see them** |
| Out of memory | The container stops | A program in it is killed, and the VM goes on |
| Nothing uses it for 30 minutes | Runs on | [Stops](#idle-vms) |

- Changes that the agent makes in the VM are seen at once, inside and outside. After you edit a file on this computer, a development server in the VM may need a restart.
- A folder with `:`, `;`, or `,` in its path cannot be used in a VM. The session says so.
- The VM is a child process of the API. However the API ends, the VM ends too.
- Its disk holds 20 GB. It takes the space on this computer only as it fills.

### Docker in a VM

`minke-guest` starts the daemon before `setup` runs, if the image has one. The agent uses it as the person's user. Containers go on when Claude is done with a turn, and end with the VM. Their published ports are among the session's [servers](#servers).

Images and volumes are on a disk of 20 GB that belongs to the session. It outlives the VM, also a [rebuild](#commands), and goes when the session is deleted.

If Docker does not start, the session still does. `dockerProblem` and the Environment window say why.

### The locked `.git` file

While a VM starts or runs, the `.git` file of the session's worktree is locked on this computer, with `chflags uchg`. An agent with Docker is as good as root in its VM, where a read-only file can be uncovered and changed. That file decides [which programs Git starts](../../concepts/security.md#what-an-agent-can-do) on this computer.

Minke takes the lock off when the VM has stopped. When a stop was cut off, such as by a message, or somebody else has started the VM, its state is `must_stop`: programs may still run in it. Then the lock stays, and Minke stops the VM before it touches the file and starts it again. If it is still there after a crash, and you want to delete the worktree yourself, run `chflags nouchg` on the file.

### Idle VMs

A VM keeps the memory that it once used. So Minke stops one that nothing has used for 30 minutes: no program of Minke's runs in it, no connection to its servers is open, no [shell](terminal.md) runs a command, and nobody has typed into one. A shell that only waits does not count, and neither does what it runs in the background, such as with `&` or `nohup`. Both end with the VM. An idle Claude ends after 10 minutes, so that is about 40 minutes after its last turn. The state then has the `stopCause` `idle`. The next message starts it again, and containers inside have to be started again.

### The image for VMs

`cgundlach13/minke-vm-agent` is the default: [the image for containers](#the-image), with Docker Engine, Compose, and buildx. It is made from `resources/docker/vm-agent.Dockerfile`. A project's [own image for VMs](../../guides/own-vm-image.md) starts `FROM` it. Any image that works in a container also works in a VM, but without Docker unless it has one.

Minke pulls it when it is missing. `make microvm-image` builds it from the Dockerfile instead and loads it for VMs, for work on the image. Releasing it works as for [the other image](#the-image).

## The host sandbox

This is `backend/internal/adapters/hostsandbox/`. **It restricts nothing.** Programs run on this computer as the user, with all of the user's files, network, and credentials. `GET /api/v1/sessions/{sessionId}/sandbox` says so with `isolated: false`.

What protects the computer is that Claude Code [asks before each command](../agents/agent-runner.md#approvals). It gives a session the same life cycle as the others. What it does do:

- Programs start in the session's [worktree](../projects/worktrees.md), or [in the project folder](../projects/projects.md#in-the-project-folder). Only this kind of sandbox works there.
- `MINKE_` variables are taken out of their environment.
- Stopping the sandbox ends every program in it, with what those started.

It finds a program's descendants by a marker in their environment. One that clears its environment and leaves its process group can escape. One that Minke may not end, such as what `sudo` started, is reported as an error after all others have ended.

macOS hides the marker on its own programs. So one of those that a shell leaves behind, such as a `sleep` started with `disown`, is not found once the shell has ended by itself. If Minke ends the shell, it finds the program through its parent.

## Programs with a terminal

The engine can start a program with a terminal, and without a named program that is an interactive shell. The [terminals](terminal.md) in the sidebar are such shells.

| | Container or VM | Host sandbox |
| --- | --- | --- |
| Shell | `bash`, or else `sh`. No login shell, since that replaces the image's `PATH` | The user's `$SHELL` as a login shell, or else `/bin/zsh` on macOS and `/bin/sh` on Linux |
| Terminal | In a container, Docker's. In a VM, one that `minke-guest` opens there | One that Minke opens on this computer |

- **The prompt in a container or VM is only the folder inside the worktree,** such as `src/api $`, and `$` at its top. Other folders show their full path. A `~/.bashrc` there is read after that, so a project can have a prompt of its own. On this computer, the prompt is the one of the user's shell.
- A shell starts in the folder that it is given. If that is gone, it starts in the worktree.
- All output comes in one stream, and has to be read until the program has ended.
- The engine can say where a shell is, and whether a command has its terminal.
- A program with a terminal does not hold back changed settings, as an agent does. The restart that they need ends it. Nor does it keep [an unused VM](#idle-vms) running, unless it is a shell that runs a command.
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
| `stop` | Ends its programs and stops it. Waiting messages are [held](../agents/agent-runner.md#problems-and-holds) first |
| `restart` | Stop, then start |
| `rebuild` | Deletes the sandbox and makes a new one. The folder stays |

If several Dockers are on this computer, Minke uses the one that has its containers. When another one answers, or Docker was reset, a session's container is out of reach, and the state says so with `elsewhere`. `rebuild` then makes a new one where Docker answers, and deleting the session works too. If the old Docker comes back, Minke removes what is left there.

The folder is the session's [worktree](../projects/worktrees.md), or the project's own. Commands wait until it is created, and fail when it cannot be used. They never delete it. Deleting a session [deletes its sandbox](../projects/projects.md#deletion). While Docker or the VMs do not answer, that waits for them.

### Another kind of sandbox

`PUT /api/v1/sessions/{sessionId}/sandbox/runtime` moves a session into a sandbox of another kind, and waits until it runs. It is a new sandbox with an ID of its own.

- **What stays:** the worktree, the conversation, and the [files attached](../agents/attachments.md) to it. The transcript is copied to where the CLI looks for it in the new place, and the old one is left there.
- **What is lost:** all else in the old sandbox, as with a `rebuild`. The images and volumes of a VM's own Docker go too. A working agent is stopped, and the [shells](terminal.md) end.
- **When it is refused:** if the new kind does not answer, or the project's settings cannot be used for it or wait for [approval](sandbox-config.md#approval). The session then keeps its sandbox. This computer needs no settings, so that is always possible. A session [in the project folder](../projects/projects.md#in-the-project-folder) cannot leave this computer.
- If the old kind does not answer, the session moves all the same. Minke removes what is left there when it answers again.
- With the kind that the session has already, it is a `start`.

## What is measured

`GET /api/v1/sessions/{sessionId}/sandbox/details` returns the sandbox's name and ID, its image and limits, the memory it uses, what it sees of this computer, how far its setup is, and its [servers](#servers). `settings` says whether the project's settings have changed since it was made. Each call runs a program in the sandbox, so ask only while somebody looks. The host sandbox has no numbers of its own.

## Servers

A program that listens in a container or VM, such as a development server, is reached at an address on this computer. Two sessions can use the same port inside, and the port does not have to be known when the sandbox is made.

- `sandbox/details` finds the ports, and opens one on `127.0.0.1` for each. It closes those whose server has gone. All of them close when the sandbox stops.
- They are links in the Environment window, and in the bar of each [terminal](terminal.md#development-servers).
- Each connection runs `minke-guest dial <port>` in the sandbox. So a server that listens only on localhost there, as Vite does, is reached too.
- The port outside is any free one, and stays the same while Minke runs, if it can. It is never the number inside on purpose: a sandbox could otherwise take the place of a server that programs on this computer expect there.
- Left out are ports from 32768 on, which programs get when they do not care which, and all after the first 20.

`backend/internal/adapters/hostports/` holds the ports outside. The host sandbox needs none of this, and its servers are not listed.

## The Environment window

It is in the sidebar, and the button in the top bar that names the sandbox opens it. It shows the state, the [commands](#commands), a failed setup with the end of its output, servers as links, and what is measured. Settings that were edited can be [approved](sandbox-config.md#approval) there too. **Change** moves the session to [another kind of sandbox](#another-kind-of-sandbox), and says first what is lost. For a session on this computer, it says that every file of the user is within reach. One [in the project folder](../projects/projects.md#in-the-project-folder) has no **Change**. Stop and Restart ask first while Claude works, and Rebuild always does.

The state follows the event [`minke.sandbox.v1.changed`](../api/events.md#event-types). The rest is read every 3 seconds while the window is open. "Open in" [starts an editor or Finder](../projects/worktrees.md#open-in-another-app) with the worktree.

## How it recovers

Each sandbox has a [row in the database](../api/storage.md#sandboxes), which is written before the runtime is called. So whatever exists, a row explains. One goroutine per sandbox does its work, and a later command can replace the one at work.

At the start of the API, and after an outage of the runtime, each sandbox is looked at again: programs of an earlier Minke are ended, and what was being torn down is finished. Containers and VMs are found by their labels, `dev.minke.*`, and Minke touches no others. A VM that an earlier Minke left running is stopped first. A damaged file of the host sandbox counts as a missing one, and is logged. Every 30 seconds Minke checks that the runtime still answers.

## Verification

- `backend/internal/domain/sandbox/` has tests for the commands, their order, crashes, and outages, with a scripted runtime. `switch_test.go` has those for another kind of sandbox.
- `backend/internal/adapters/claude/` has tests for the copy of a conversation. `docker_test.go` moves one out of a real container or VM and back.
- `backend/internal/adapters/hostsandbox/` has tests with real processes: descendants, leftovers, damaged files, the environment, and shells in a terminal.
- `backend/internal/adapters/hostports/` has tests with real connections.
- `LiveEnvironment.test.ts` in `frontend/src/features/sidebar/` covers what the window says in each state, and `frontend/e2e/environment.spec.ts` uses it with a host sandbox.
- `backend/internal/adapters/agentprocess/` has tests for the engine, the runtime, and the database together.
- `backend/internal/adapters/runtimecontract/` has the tests that describe any runtime that isolates: its life, what programs can reach, how they run and end, its shells, and its servers. An adapter runs them with the real thing.
- `backend/internal/adapters/docker/`, which runs those, and `backend/tests/api/docker_test.go` have tests with real containers. They [need Docker and an image](../../guides/testing.md#tests-with-docker), so CI does not run them.
- `backend/internal/adapters/microsandbox/` has tests with a stand-in for `msb`, for its failures and leftovers. Those with real VMs, there and in `backend/tests/api/`, [need `msb` and an image](../../guides/testing.md#tests-with-vms). They cover Docker inside, and what root in a VM tries against this computer.
- `backend/cmd/minke-guest/` has tests for what runs in the sandbox, as far as it works outside of one.
- Not covered: Docker that quits and comes back while an agent works, pulling an image, a real token, and an idle VM after the real 30 minutes.
