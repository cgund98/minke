# Roadmap

What exists, what is next, and what is undecided. This page is the only one in the book about work that is not built. The [reference](reference/codebase/repository.md) and [concept](concepts/architecture.md) pages describe what is.

## Build order

Each step ends in something that runs. Write its spec in `scratch/` first. When it ships, delete its row here and [document what was built](guides/documentation.md#from-spec-to-page).

| Step | Contents |
| --- | --- |
| 4. Agent pane | What the chat view still lacks: the output of a command while it runs |
| 7. Settings, errors, release | Popups, signing, updates. The packaged app brings the program that runs VMs |

[Projects and sessions](reference/projects/projects.md) work: open a repository, start a session in it, and talk to Claude Code. A session has a [worktree](reference/projects/worktrees.md) of its own, and the sidebar shows its changes and [its branch](reference/projects/branches.md): commit, push, change commits, rebase, and resolve conflicts. A [code review](reference/projects/code-reviews.md) can be opened and followed, and its feedback sent to Claude. The sidebar shows the worktree's [files](reference/projects/files.md) too, and paths in the chat open them. Sessions work [in a container](reference/sandboxes/sandbox.md#containers) unless the user or the project [chooses](reference/sandboxes/sandbox-config.md) a [VM](reference/sandboxes/sandbox.md#vms), or this computer, where nothing restricts them. The new-session screen can choose another one for one session, and a session [can move](reference/sandboxes/sandbox.md#another-kind-of-sandbox) later. For a small task, a session can work [in the project folder](reference/projects/projects.md#in-the-project-folder) instead of a worktree, on this computer and without anything of Git. The sidebar has [terminals](reference/sandboxes/terminal.md) there too. Its [Environment window](reference/sandboxes/sandbox.md#the-environment-window) shows, stops, and rebuilds each.

The chat view is there to try, and does not settle the first question below. In settings, Colors, Open files in, and the [sandbox](reference/sandboxes/sandbox-config.md#in-settings) work.

Still missing: a setting for the path of `gh`, which an app started from Finder may not find, VMs on Linux, removing a project, shortening a conversation that has become too long, code reviews on hosts other than GitHub or from a fork, and removing the worktrees of archived sessions. In the sample data, "Open in" and "Copy worktree path" do nothing, and the terminal takes a command but does not run it. Terminals do not keep their history, and `git commit` in a container or VM is [not possible](reference/sandboxes/terminal.md#what-does-not-work).

Before step 4, test:

- whether a session can move between `claude -p` and the interactive CLI with `--resume`
- whether several containers can use one folder of Claude settings at the same time. Those of a project do now

## Undecided

Callum decides these. The proposals are not decisions; do not build on one without asking.

| Question | Proposal | Needed for |
| --- | --- | --- |
| Agent pane: the CLI's terminal or a chat view? | The CLI's terminal, then the chat view | Step 4 |
| What happens to a name whose branch is left over from a deleted session? It is refused now | Offer to go on with that branch | |
| Where do Git hooks run? The agent can change those in the worktree, and they run on the host, [outside the container](concepts/security.md#what-an-agent-can-do) | | Now |
