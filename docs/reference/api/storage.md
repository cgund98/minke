# Storage

What Minke stores, where, and how code changes several rows at once. The paths of a development copy are in [Development environment](../codebase/environment.md#files).

## Files

Everything is in one folder, the app path. The shell passes the operating system's data folder for the app.

| Path in the app path | Holds |
| --- | --- |
| `db/` | The SQLite database. `--db-subpath` or `MINKE_DB_SUBPATH` names another folder inside the app path |
| `sandbox.toml` | The user's [defaults](../sandboxes/sandbox-config.md#the-users-defaults) for the sandboxes of all projects. Missing until there are any |
| `projects/<id>/claude/` | Claude's settings in the project's [containers](../sandboxes/sandbox.md#containers) |
| `sessions/<id>/transcripts/` | The conversations of a session that runs, or once ran, in a container or VM. They stay when the session is deleted |
| `sessions/<id>/claude/` | Claude's settings of a session that runs in a [VM](../sandboxes/sandbox.md#vms). Deleted with the session |
| `sessions/<id>/uploads/`, `sessions/<id>/attachments/` | Copies of [attached files](../agents/attachments.md#where-they-are) |
| `host-sandboxes/` | A small file for each [host sandbox](../sandboxes/sandbox.md#the-host-sandbox) and each program in it |

One API at a time can use a database. A second one refuses to start.

The conversations of other sessions are not here, but in the CLI's own files. Caches of projects are Docker volumes with the label `dev.minke.owner`, which Minke never deletes. VMs, their images, and their disks are in `~/.minke/microsandbox/`, and a session's go with it. Nor is anything of a repository, except its path. While a rebase is paused, uncommitted changes are in the repository itself, under [`refs/minke/`](../projects/branches.md#when-commits-conflict). The [worktrees](../projects/worktrees.md) are inside the projects, and so are the folders of those that are [being deleted](../projects/worktrees.md#deletion).

## Database

`backend/internal/adapters/sqlite/` holds the connection, the migrations, and the transaction manager. Migrations run at the start, each once and in a transaction. While nothing is released, there is only one, `0001_initial.sql`. Change it, and [start afresh](../codebase/environment.md#files) with your copy. From the first release on, add another instead. The driver is `modernc.org/sqlite`, which needs no C compiler.

### Sessions

A row in `sessions` also holds the session's [worktree](../projects/worktrees.md). For a session [in the project folder](../projects/projects.md#in-the-project-folder), `worktree_state`, `worktree_folder`, `branch`, `base_branch`, and `base_commit` are all `NULL`, and a `CHECK` allows only all or none. That is the only record of which kind it is: the API derives `location` from it, and the folder is that of the project. In Go, `session.Session.Worktree` is `nil`.

### Sandboxes

Each session has one row in `sandboxes`, made in the same transaction as the session's own.

| Column | Holds |
| --- | --- |
| `id` | A UUID of its own, which the container or VM has in its name and labels. It is a new one with [another kind of sandbox](../sandboxes/sandbox.md#another-kind-of-sandbox) |
| `session_id` | The session. The row of a session cannot be deleted while its sandbox has one (`ON DELETE RESTRICT`), so nothing is left behind that no row explains |
| `runtime` | `host`, `docker`, or `microvm` |
| `record` | The rest of its state, as JSON. Only the engine reads it, and always as a whole |

Everything outside of the engine, such as routes and events, names a sandbox by its session.

## Repositories

Each area of the domain declares a `Repository` interface in its own `repository.go`, such as `backend/internal/domain/session/repository.go`. All of them are implemented in `backend/internal/adapters/sqlite/repo/`, one file each. `chat/` and `agent/` declare what each of them needs, and `AgentRepository` is both.

| Method | Does |
| --- | --- |
| `GetByID`, `GetBySessionID` | Returns one, or the domain's error for a missing one |
| `List` | Returns all |
| `Create`, `Update`, `Delete` | Changes one. `UpdateRunID` and the like change one part of it |
| `CreateOrTouch` | Creates one, or marks the one that is there as used |

A repository only reads and writes. What belongs together, and when, is the service's business.

## Transactions

Services decide what belongs together, and know nothing of SQL. A service that needs a transaction takes a `db.TransactionManager`, from `backend/internal/domain/db/`:

```go
type TransactionManager interface {
	WithTransaction(ctx context.Context, fn func(ctx context.Context) error) error
}
```

`sqlite.TransactionManager` puts the transaction into the context that `fn` gets, and every repository looks for it there. It commits when `fn` returns nil, and rolls back after an error or a panic.

- **Pass on the context that `fn` gets.** There is one connection, so a repository call with the outer context waits forever.
- A transaction inside another joins it. When the inner one fails and the outer one goes on, nothing is rolled back.
- Outside a transaction, a repository call works, and is a transaction of its own.
- Never call git, a sandbox, or the network inside `fn`.

## Verification

- `backend/internal/adapters/sqlite/sqlite_test.go` covers transactions, migrations, and the lock.
- `backend/internal/adapters/sqlite/repo/repositories_test.go` covers each repository, and that they share a transaction.
- `backend/tests/api/chat_test.go` covers the lock and a restart with the real API.
- Not covered: a full disk.
