# Roadmap

What exists, what is next, and what is undecided. This page is the only one in the book about work that is not built. The [reference](reference/repository.md) and [concept](concepts/architecture.md) pages describe what is.

## Build order

Each step ends in something that runs. Write its spec in `scratch/` first. When it ships, delete its row here and [document what was built](guides/documentation.md#from-spec-to-page).

| Step | Contents |
| --- | --- |
| 2. Projects and the frame | SQLite, Open Folder and its rules, navbar, new-session screen |
| 3. Worktree, container, terminal | Session creation with visible stages, a shell in the sidebar, stop, restart, delete. Claude Code works here, signed in through the terminal |
| 4. Agent pane | The chat view, with status marks in the navbar |
| 5. Files, Changes, Branch | Commit, fold, squash, undo, force push with a lease |
| 6. Pull requests | Open, follow, pick feedback, send it to the agent |
| 7. Settings, errors, release | Popups, signing, updates |

The UI for steps 2 and 4 is built ahead of them, on [sample data](reference/repository.md#frontend): the navbar, the new-session screen, the chat, and a settings dialog where only Colors works. Those steps connect it to the API. The chat view is there to try, and does not settle the first question below.

Still missing from the UI: the right sidebar and what opens in it, errors in the chat and as popups, the system's folder picker, and "Open in" and "Copy worktree path" in the session menu, which do nothing.

Before step 4, test:

- whether a session can move between `claude -p` and the interactive CLI with `--resume`
- how approvals and Claude's own questions reach a host program in stream-JSON mode
- whether several containers can share one Claude config volume

## Undecided

Callum decides these. The proposals are not decisions; do not build on one without asking.

| Question | Proposal | Needed for |
| --- | --- | --- |
| Agent pane: the CLI's terminal or a chat view? | Terminal in step 3, then the chat view | Step 4 |
| Container or VM first? | Container | Step 3 |
| Where does Claude's sign-in live? | One Docker volume shared by all sessions. Code in any session could then read it | Step 3 |
| Where do worktrees go? | `~/minke/<project>/<name>` | Step 3 |
| What happens to agents when Minke quits? | Ask if one is working, then stop the containers and keep them | Step 3 |
