# Projects and sessions

What can be a project, how sessions belong to one, and what each may be called. The routes and types are in `openapi/openapi.json`, under Projects and Sessions.

## Projects

A project is a Git repository with at least one commit. It is stored as the path of its main worktree, and opening it changes nothing in it. The first session with a worktree adds a folder, [`.minke`](worktrees.md#where-they-are). `POST /api/v1/projects` opens a folder:

| The folder | Result |
| --- | --- |
| Is a repository with a commit | It is a project. When it was one already, that one is returned |
| Is inside a repository | Refused. The answer names the [folder to open instead](../api/problems.md#repository-elsewhere) |
| Is a worktree of a repository, or inside one | Refused, with the main worktree to open instead |
| Is a repository without a commit | Refused |
| Is a bare repository, or a worktree of one | Refused |
| Is no repository, no folder, or not a full path | Refused. A path may start with `~` |

In the desktop app, **Open Folder** shows the system's folder picker. In a browser it asks for a path, which is on the computer that runs Minke.

Git itself says what a folder is, in `backend/internal/adapters/git/`. So `git` has to be on the `PATH`. When Git refuses a repository, such as one that belongs to another user, the answer holds its reason.

`GET /api/v1/projects` lists the most recently used first. A project is used when it is opened and when a session in it is added.

Two projects can have the same folder name. The UI shows the later one with a part of its path, such as `app (work)`.

## Sessions

Every session belongs to one project, and stays in it. The client makes the ID and sends `PUT /api/v1/sessions/{sessionId}` with the project, a name, and the source branch. Doing it again changes nothing. That creates its [worktree](worktrees.md#creation), unless `location` is [`project`](#in-the-project-folder). The agent starts with the [first message](../agents/agent-runner.md#messages).

**The agent works in the session's own worktree**, on a branch of its own. So these sessions do not change each other's files.

| Name | Rule |
| --- | --- |
| Of a new session with a worktree | One that a Git branch can have, without slashes, up to 200 bytes: it also names the worktree and the branch. No branch may have it yet |
| Of a new session in the project folder, or after `PATCH` | Any text |
| Both | Up to 80 characters, and once per project, whatever the capitals. Archived sessions count |

`PATCH` also moves a session to the archive and back. That changes nothing else about it.

### Deletion

`DELETE /api/v1/sessions/{sessionId}` answers `202` once the deletion is stored. Before that, Git only looks for [what would be lost](worktrees.md#deletion). A job does the rest: it stops the agent, deletes the sandbox, the worktree, and [attached files](../agents/attachments.md), and then the session. The branch and the CLI's record of the conversation stay.

Until the end, the session is in the list with its name taken, and `deletion` says how far it is:

| `state` | When | Goes on |
| --- | --- | --- |
| `working` | A step runs, or one of the first two failures is tried again after 5 and 30 seconds | By itself |
| `waiting` | Docker or the VMs do not answer | When they answer, or after 5 minutes |
| `needs_you` | `problem` says why: changes that nobody was told of, a repository that is not at its place, or a third failure | When somebody decides. Except for changes, also every 5 minutes |

- For `remove`, everything is stopped first, and Git looks once more. Up to there, nothing is deleted. While `canCancel` is true, `POST .../deletion/cancel` makes it an ordinary session again. Its sandbox stays stopped, and messages that wait are held.
- Another `DELETE` tries again at once. It can go from `remove` to `discard` or `keep`, and from `discard` to `keep`, but never back. While a step runs, it changes nothing, and `keep` is refused with [worktree-in-use](../api/problems.md#worktree-in-use), as the folder may go in that moment.
- When it stopped because of changes, `discard` counts them again. If there are others by now, it is refused with [worktree-has-changes](../api/problems.md#worktree-has-changes), and `problem` has the new ones.
- Everything else that would change the session is refused with [session-deleting](../api/problems.md#session-deleting).
- Each step can be repeated, and the next start goes on with a deletion that was cut off. Quitting does not ask because of one.

In the UI, the next session opens at once, and the row says "Deleting" until it disappears. Opening it shows what is wrong, with the ways out, in place of the chat. An archived session has no row unless something is wrong.

### In the project folder

With **Project folder** on the new-session screen, or `location: "project"`, a session has no worktree. The agent works in the project's own checkout, whatever branch is there, beside the user's changes. [Architecture](../../concepts/architecture.md#worktrees) says what that gives up.

| | |
| --- | --- |
| Sandbox | Always the [host sandbox](../sandboxes/sandbox.md#the-host-sandbox). Any other `runtime` is refused with [runtime-needs-worktree](../api/problems.md#runtime-needs-worktree), also [later](../sandboxes/sandbox.md#another-kind-of-sandbox). The project's `sandbox.toml` is not used, and needs no approval |
| How many | Any number for one project. Nothing keeps them apart |
| `branch`, `baseBranch` | Missing. All routes about [branches](branches.md) and [code reviews](code-reviews.md), reading included, and `worktree/restore` answer [session-has-no-worktree](../api/problems.md#session-has-no-worktree) |
| In the window | Chat, Activity, Files, Terminal, and Environment. Changes, Branch, Code review, and the strip about the branch are hidden |
| `worktree.condition` | `ready` or `project_missing`. When the folder is gone for [2 seconds](worktrees.md#conditions), the agent is stopped. Minke sees by itself when it is back |
| [Deletion](#deletion) | Stops the agent and forgets the session. The folder stays as it is, whatever `worktree=` says, so nothing is counted first, nothing waits for a missing folder, and there is nothing to cancel |

This goes by the worktree, and not by the sandbox: a session on this computer that has a worktree keeps everything about its branch. Minke writes nothing into the folder, not even `.minke`. The agent may, and it can run `git` and `gh` once the user approves the command.

A session cannot move between the two kinds of folder.

## In the navbar

The navbar groups sessions by project, and leaves out projects without any. It shows the 8 sessions in which something happened last, and any that wait for the person, run, or are being [deleted](#deletion). Opening a session does not count. Search finds the others.

## Verification

- `backend/internal/domain/project/project_test.go` covers the rules, and `backend/internal/adapters/git/inspector_test.go` what a real Git says about each kind of folder.
- `backend/internal/domain/session/` has tests for names, changes, and each step of a deletion: failed, cut off, and tried again.
- `backend/tests/api/projects_test.go` covers opening, refusing, and a restart with the real API.
- `backend/tests/api/deletions_test.go` covers deletions with the real API: events, a crash, a missing repository, and a late change. `frontend/e2e/deletions.spec.ts` covers the row and the page.
- `backend/tests/api/project_folder_test.go` covers sessions in the project folder: that every file, also in `.git`, stays as it is through turns, a restart, and each kind of deletion, and that every route about Git is refused. It takes the routes from `openapi.json`, so a new one cannot be forgotten. `frontend/e2e/project-folder.spec.ts` covers the screens.
- `frontend/e2e/projects.spec.ts` covers the whole way from an empty app to a chat, with a [fake agent](../../guides/testing.md#end-to-end-tests).
- Not automated: the system's folder picker itself. `frontend/e2e/shell.ts` answers in its place.
- A project whose folder is moved or deleted later is a [condition](worktrees.md#conditions) of its sessions' worktrees.
