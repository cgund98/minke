# Roadmap

What exists, what is next, and what is undecided. This page is the only one in the book about work that is not built. The [reference](reference/repository.md) and [concept](concepts/architecture.md) pages describe what is.

## Build order

Each step ends in something that runs. Write its spec in `scratch/` first. When it ships, delete its row here and [document what was built](guides/documentation.md#from-spec-to-page).

| Step | Contents |
| --- | --- |
| 3. Worktree, container, terminal | Session creation with visible stages, a shell in the sidebar, stop, restart, delete. Claude Code works here, signed in through the terminal |
| 4. Agent pane | What the chat view still lacks: attachments, command output, context usage |
| 5. Files, Changes, Branch | Commit, fold, squash, undo, force push with a lease |
| 6. Pull requests | Open, follow, pick feedback, send it to the agent |
| 7. Settings, errors, release | Popups, signing, updates |

[Projects and sessions](reference/projects.md) work: open a repository, start a session in it, and talk to Claude Code. Until step 3, every session of a project works in the repository itself, on the branch that is checked out, in a [sandbox that restricts nothing](reference/sandbox.md). Two sessions can therefore change the same files.

The UI for the rest of steps 3 to 6 is built ahead of them, on [sample data](reference/repository.md#sample-data): worktrees and branches on the new-session screen, and the sidebar with its windows. Those steps connect it to the API. The chat view is there to try, and does not settle the first question below. The same goes for the choice between a container and a VM. In settings, only Colors works.

Still missing: removing a project, and shortening a conversation that has become too long. In the sample data, "Open in" and "Copy worktree path" do nothing, and the terminal takes a command but does not run it.

Before step 4, test:

- whether a session can move between `claude -p` and the interactive CLI with `--resume`
- whether several containers can share one Claude config volume

## Undecided

Callum decides these. The proposals are not decisions; do not build on one without asking.

| Question | Proposal | Needed for |
| --- | --- | --- |
| Agent pane: the CLI's terminal or a chat view? | Terminal in step 3, then the chat view | Step 4 |
| Container or VM first? | Container | Step 3 |
| Where does Claude's sign-in live? | One Docker volume shared by all sessions. Code in any session could then read it | Step 3 |
| Where do worktrees go? | `~/minke/<project>/<name>` | Step 3 |
| Does Minke ask before it quits while an agent works? Agents [stop with it](reference/agent-runner.md#shutdown) either way | Ask | Step 3 |
