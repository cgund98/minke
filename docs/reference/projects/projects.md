# Projects and sessions

What can be a project, how sessions belong to one, and what each may be called. The routes and types are in `openapi/openapi.json`, under Projects and Sessions.

## Projects

A project is a Git repository with at least one commit. It is stored as the path of its main worktree, and opening it changes nothing in it. The first session adds a folder, [`.minke`](worktrees.md#where-they-are). `POST /api/v1/projects` opens a folder:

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

Every session belongs to one project, and stays in it. The client makes the ID and sends `PUT /api/v1/sessions/{sessionId}` with the project, a name, and the source branch. Doing it again changes nothing. That creates its [worktree](worktrees.md#creation). The agent starts with the [first message](../agents/agent-runner.md#messages).

**The agent works in the session's own worktree**, on a branch of its own. So sessions of a project do not change each other's files.

| Name | Rule |
| --- | --- |
| Of a new session | One that a Git branch can have, without slashes, up to 200 bytes: it also names the worktree and the branch. No branch may have it yet |
| After `PATCH` | Any text |
| Both | Up to 80 characters, and once per project, whatever the capitals. Archived sessions count |

`PATCH` also moves a session to the archive and back. That changes nothing else about it. `DELETE` stops the agent, [removes the worktree](worktrees.md#deletion), and forgets the session. The branch and the CLI's record of the conversation stay, and [attached files](../agents/attachments.md) go. The database notes the deletion before anything is stopped, so one that was cut off is finished at the next start. It also goes on when the client closes the connection.

## In the navbar

The navbar groups sessions by project, and leaves out projects without any. It shows the 8 sessions in which something happened last, and any that wait for the person or run. Opening a session does not count. Search finds the others.

## Verification

- `backend/internal/domain/project/project_test.go` covers the rules, and `backend/internal/adapters/git/inspector_test.go` what a real Git says about each kind of folder.
- `backend/internal/domain/session/` has tests for names, changes, and deletions that were cut off.
- `backend/tests/api/projects_test.go` covers opening, refusing, and a restart with the real API.
- `frontend/e2e/projects.spec.ts` covers the whole way from an empty app to a chat, with a [fake agent](../../guides/testing.md#end-to-end-tests).
- Not automated: the system's folder picker itself. `frontend/e2e/shell.ts` answers in its place.
- A project whose folder is moved or deleted later is a [condition](worktrees.md#conditions) of its sessions' worktrees.
