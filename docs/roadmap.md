# Roadmap

What exists, what is next, and what is undecided. This page is the only one in the book about work that is not built. The [reference](reference/repository.md) and [concept](concepts/architecture.md) pages describe what is.

## Build order

Each step ends in something that runs. Write its spec in `scratch/` first. When it ships, delete its row here and [document what was built](guides/documentation.md#from-spec-to-page).

| Step | Contents |
| --- | --- |
| 3. Terminal | A shell in the sidebar |
| 4. Agent pane | What the chat view still lacks: context usage, the output of a command while it runs |
| 7. Settings, errors, release | Popups, signing, updates |

[Projects and sessions](reference/projects.md) work: open a repository, start a session in it, and talk to Claude Code. Every session has a [worktree](reference/worktrees.md) of its own, and the sidebar shows its changes and [its branch](reference/branches.md): commit, push, change commits, rebase, and resolve conflicts. A [code review](reference/code-reviews.md) can be opened and followed, and its feedback sent to Claude. The sidebar shows the worktree's [files](reference/files.md) too, and paths in the chat open them. Sessions work [in a container](reference/sandbox.md#containers) unless the user or the project [chooses](reference/sandbox-config.md) this computer, where nothing restricts them. The sidebar's [Environment window](reference/sandbox.md#the-environment-window) shows, stops, and rebuilds either.

The UI for the rest of steps 3 and 4 is built ahead of them, on [sample data](reference/repository.md#sample-data): the choice of a sandbox, and the other windows of the sidebar. Those steps connect it to the API. The chat view is there to try, and does not settle the first question below. The same goes for the choice between a container and a VM: there are no VMs. In settings, Colors, Open files in, and the [sandbox](reference/sandbox-config.md#in-settings) work.

Still missing: removing a project, shortening a conversation that has become too long, code reviews on hosts other than GitHub or from a fork, and removing the worktrees of archived sessions. In the sample data, "Open in" and "Copy worktree path" do nothing, and the terminal takes a command but does not run it.

Before step 4, test:

- whether a session can move between `claude -p` and the interactive CLI with `--resume`
- whether several containers can use one folder of Claude settings at the same time. Those of a project do now

## Undecided

Callum decides these. The proposals are not decisions; do not build on one without asking.

| Question | Proposal | Needed for |
| --- | --- | --- |
| Agent pane: the CLI's terminal or a chat view? | Terminal in step 3, then the chat view | Step 4 |
| What happens to a name whose branch is left over from a deleted session? It is refused now | Offer to go on with that branch | |
| Where do Git hooks run? The agent can change those in the worktree, and they run on the host, [outside the container](concepts/security.md#what-an-agent-can-do) | | Now |
| Does Minke ask before it quits while an agent works? Agents [stop with it](reference/agent-runner.md#shutdown) either way | Ask | Step 3 |
