# Worktrees

Where a session's Git worktree is, how it is made and removed, and what happens when it disappears. [Architecture](../../concepts/architecture.md#worktrees) says why sessions have one. Those [in the project folder](projects.md#in-the-project-folder) have none, and nothing here is about them unless it says so. What is done with the branch is in [Branches](branches.md).

## Where they are

| Thing | Value | Changes later |
| --- | --- | --- |
| Worktree | `<project>/.minke/worktrees/<name>` | No. Claude Code finds its conversations by folder |
| Branch | The session's name, as typed | Not by Minke. Renaming the session leaves it |
| Source branch | A local branch, chosen on the new-session screen. Its commit is stored | With a [rebase](branches.md#the-source-branch) onto another one |

- `.minke/.gitignore` leaves out everything but the project's [`sandbox.toml`](../sandboxes/sandbox-config.md), so Git in the project sees nothing of the worktrees. Minke writes this default when the file is missing, and never changes one that exists.
- You can edit `.minke/.gitignore`, and commit it. With only `*` in it, Git ignores `sandbox.toml` too, unless it is tracked already. Keep `worktrees/` ignored: otherwise `git add -A` in the project stages the worktrees.
- A session is refused when `.minke` or `.minke/worktrees` is a link or a file, or when the repository tracks something else than `sandbox.toml` and `.gitignore` in `.minke`.
- Minke does not fetch before it starts a session. The branch suggested as the source is the default branch of `origin`, or else the one that the project has checked out.
- The worktree is locked. `git worktree prune`, `git gc`, and `git worktree remove --force` leave it alone, and Git does not delete its branch.
- **`git clean -ffdx` in the project deletes all worktrees,** with everything that is not committed. `git clean -fdx` does not.

## Creation

`PUT /api/v1/sessions/{sessionId}` checks the names and stores the session. A job then runs `git worktree add`, without hooks, for up to 10 minutes. The first message waits for it.

A job that failed or was cut off is done over: by **Try again**, or by the next start. It clears only a worktree that Git lists for this repository at this path. A branch with commits, or a folder with files that Git does not know, is never touched; the job then fails and says so.

## Conditions

Git is asked before the sandbox starts and before each Git step. In between, Minke looks at every worktree each 5 seconds without Git. What seems wrong has to be so for 2 more seconds. The first match counts:

| Condition | When | Way out |
| --- | --- | --- |
| `creating` | The job runs | |
| `create_failed` | The job failed | Try again |
| `project_missing` | The repository is not at its path | Put it back, then Check again |
| `missing` | There is no folder, or an empty one | Restore worktree |
| `disconnected` | The files are there without their `.git` file, and Git still knows the worktree | Restore worktree |
| `unrecognized` | Something else is there, or the `.git` file names another place | Move it away, then Check again |
| `ready` | The `.git` file names this worktree, and Git can use it | |

It is not enough that Git answers. Without its `.git` file, Git finds the project around the worktree, and `git add -A` would stage files there. And a `.git` file that somebody changed can lead Git to settings that [start a program](../../concepts/security.md#what-an-agent-can-do). So for each command in a worktree, Minke:

1. Reads the `.git` file itself, and refuses when it does not name this worktree as Git would write it. A path through a link does not count, because the link can lead elsewhere later.
2. Tells Git the worktree's own folder in `GIT_DIR`. Git then does not read the file, also when it changes in between. Hooks see the same `GIT_DIR` as when you commit by hand.

For the agent's own Git, and for hooks, `GIT_CEILING_DIRECTORIES` keeps Git from looking above the worktree. That does not help where the path of the project has a colon in it.

**When a worktree is gone, its sandbox is stopped.** A folder moved to the Trash takes running programs along: the agent would go on writing there. Up to 7 seconds of work can end up in the Trash. For `project_missing` nothing is stopped, except for a session [in the project folder](projects.md#in-the-project-folder), which has lost its own.

When the folder comes back by itself, the condition is `ready` again.

## Restore

`POST /api/v1/sessions/{sessionId}/worktree/restore` never overwrites a file, so it asks for no confirmation. It does what fits:

| Found | Does |
| --- | --- |
| Git still knows the worktree | Writes the `.git` file, and if the folder was gone, the files from the index. Staged changes come back too |
| Only the branch is left | `git worktree add` with that branch |
| Neither is left | Refuses. The chat can still be read |
| The branch is checked out elsewhere, or the worktree was moved with Git | Refuses, and names the place |

Commits are always safe. **Changes that were neither committed nor staged are lost,** and so are ignored files such as `.env.local`. The next message tells the agent that the worktree was restored.

## Deletion

`DELETE /api/v1/sessions/{sessionId}` removes the worktree in the [background](projects.md#deletion), and keeps the branch and its commits.

| `worktree=` | Does |
| --- | --- |
| `remove`, the default | Refuses with [worktree-has-changes](../api/problems.md#worktree-has-changes) if something would be lost |
| `discard` | Removes it with its changes |
| `keep` | Leaves the folder |

The UI sends `discard` only for exactly the losses that its dialog has named. Commits that only a submodule in the worktree has count too: its repository is deleted with the worktree. So do changes in a submodule, which count as one file. A repository that Git did not make itself for a submodule [is not entered](branches.md#submodules), and counts as a change. Ignored files do not count, but are deleted. Minke looks once more right before, when nothing runs there any more. If there is something new, the deletion stops and asks.

Changes that a rebase has [set aside](branches.md#when-commits-conflict) are in the repository. They count also when the worktree is `missing`.

A folder that is `unrecognized` always stays. For `project_missing`, the deletion waits until the repository is back, or for `keep`.

Then, in this order, so that a deletion that was cut off can always go on:

1. The folder is renamed to `.minke/worktrees/..deleting-<session ID>`. From there on, everything in it goes. `keep` now only leaves that folder where it is.
2. Git forgets the worktree. It looks for nothing itself, as it would follow the `.git` file for that.
3. The folder is deleted, also what is read-only. A link in it is deleted, and never followed.

Archiving a session leaves its worktree as it is.

## Open in another app

**Open in** starts another app with the worktree, or the project folder of a session without one. It is in the session menu and in the [Environment window](../sandboxes/sandbox.md#the-environment-window), while the worktree is `ready`. The [menu of a file](files.md#actions) opens that file in an editor, in the window of its worktree. All of them work only in the desktop app: a browser cannot start apps. There, both menus show a grayed-out item instead, and the Environment window shows nothing.

| App | Found by |
| --- | --- |
| VS Code, VS Code Insiders, Cursor, Zed | The app in `/Applications` or `~/Applications` |
| Finder | Always there. It shows the worktree in the folder around it |

- Settings, under General, has a switch for each app that is installed. The menus leave out those that are off. All are on at first, also one that is installed later. This is remembered on this computer. "Show in Finder" in the menu of a file always stays.
- The menus list only what is installed. Minke looks when a session is shown and when its window gets the focus.
- An editor is started through the program inside its app, such as `code`, so its shell command does not have to be installed.
- Minke does not ask Spotlight for apps elsewhere. It would also find an app in a repository that only pretends to be an editor, and Minke would run it outside of the sandbox.
- VS Code, its Insiders version, and Cursor do not get a `.code-workspace` file: they would load the folders that it names, which can be outside of the worktree.
- An editor that stops with an error within 10 seconds could not be opened, and the chat says so. The Environment window shows its own errors.
- The shell refuses a file that is not in the worktree, or a link that leads out of it.
- An editor runs outside of the sandbox. [Security](../../concepts/security.md#what-an-agent-can-do) says what that means for a worktree that an agent has changed.

`frontend/src-tauri/src/open_in.rs` does this.

## Verification

- `backend/internal/domain/worktree/` has tests for the conditions, what Restore does, the jobs, and removals.
- `backend/internal/adapters/git/worktrees_test.go` covers the same with a real Git, among it a `kill -9` during the checkout.
- `backend/internal/adapters/git/remove_test.go` covers a removal that was cut off after each step, links that lead outside, and read-only folders.
- `backend/internal/adapters/git/git_file_test.go` puts another repository in place of the `.git` file, with settings that start a program, and checks that nothing runs.
- `backend/tests/api/worktrees_test.go` covers the real API: deleted, restored, refused, and removed worktrees.
- `frontend/e2e/worktrees.spec.ts` covers the screens.
- `frontend/src-tauri/src/open_in.rs` has tests for finding an editor and for refused paths, and `frontend/e2e/open-in.spec.ts` covers the menus. That an editor really opens is a [check by hand](../../guides/testing.md#the-tauri-shell).
- Tried by hand with Claude Code: a conversation goes on after its worktree was moved away and restored.
- Not covered: submodules except in a deletion and [in commits](branches.md#submodules), Git LFS, the Trash of the Finder itself, and a project that is moved for good.
