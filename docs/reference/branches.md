# Branches

How Minke reads a session's branch, and what it does with it: commit, fold, squash, undo, push. The windows are described in [Design language](design-language.md), the routes in `openapi/openapi.json`.

## Reading

`GET /api/v1/sessions/{sessionId}/branch` asks Git each time, so a commit made in a terminal counts as much as one made in Minke. `GET .../changes` returns the diffs.

- Uncommitted changes include new files. The person's index is not touched.
- Commits are those that the source branch does not have.
- **The branch's reflog tells ours from theirs.** A commit on origin that the branch no longer has is one we replaced if the reflog knows it, and otherwise somebody else's. When the reflog has expired, it counts as somebody else's.
- What Git cannot add, such as a repository without a commit, is left out. A commit then fails and names it; a push does not.
- A binary file, or one with more than 1 MiB of diff, is named without its lines.

What a session's row in the navbar needs comes with the session, and with the event `minke.worktree.v1.changed`. The UI reads the branch again when a window opens, when Minke gets the focus, and after that event. Edits in another program do not show before that.

## Steps

`POST .../branch/steps` changes the commits, then pushes. Either can be left out, and a problem with the first stops the second.

| `shape` | Does |
| --- | --- |
| `commit` | One new commit of all changes |
| `fold` | Puts all changes into the last commit, which keeps its message |
| `squash` | Makes everything one commit, with a new message |
| `reword` | Gives the last commit a new message, and leaves changes out |

- **`expected` holds the commits that were on the screen.** If the branch or origin is elsewhere by now, the answer is [branch-changed](problems.md#branch-changed), and nothing was done.
- Fold and squash are impossible with a merge or somebody else's commit.
- `POST .../branch/undo` takes back the last fold, squash, or new message until it is pushed. Files are not touched.
- A step goes on when the client leaves. It gets 10 minutes, hooks included.
- What a hook adds to a message is kept. Commit hooks do not run for a squash when there are no changes to commit.
- Messages are suggested by simple rules: a ticket name such as `HAR-142` comes first, and a squash lists the subjects of the other commits. Claude can [write one instead](#messages-by-claude).

## Messages by Claude

**Write with Claude**, under a commit's message, calls `POST .../branch/message` for a `commit`, `squash`, or `reword`. It only fills in the text. The person can change it, or put the old one back.

Each press is one call to Claude, with the model that the CLI uses by default. It is separate from the session's chat: it has no tools, saves no transcript, and loads none of the person's hooks, plugins, or `CLAUDE.md` files. It runs in the session's [sandbox](sandbox.md), and starts that if it is stopped.

- Claude gets the changes that the commit will hold, the messages that the new one replaces, and the subjects of up to 15 commits from before the branch, whose style it follows. It sees up to 16 KB of each file and about 100 KB of everything, and is told where something is left out.
- The fields are locked meanwhile. **Stop writing**, a Git step, a turn of the agent, or leaving the form ends the call, and the text stays as it was.
- When Claude is not installed, not signed in, at a limit, or silent for a minute, the answer is [agent-gave-no-answer](problems.md#agent-gave-no-answer).

## Push

| `push` | Origin |
| --- | --- |
| `normal` | Only gets commits added. Git refuses if somebody else has pushed |
| `force` | Is replaced only if it still has exactly the commit in `expected` |

A normal push never turns into a forced one. The lease always names its commit: the short form of `--force-with-lease` trusts what was last fetched, and any fetch in the background would make it overwrite a colleague's commit.

Git runs on this computer with the user's own sign-in, and cannot ask for a password. The only remote is `origin`.

## When a step is stopped

That is not a failed request. `problem` in the branch says why, until the branch or its files change, the agent has worked, or Minke restarts.

| `kind` | Means |
| --- | --- |
| `commit_hook`, `push_hook` | A hook refused. The UI offers to ask Claude, or to leave hooks out |
| `commit`, `push` | Git or the server refused |
| `conflict` | Bringing in failed. The branch is as before |

When somebody else has pushed, Minke fetches and shows their commits. `POST .../branch/bring-in` takes them: it rebases ours onto them, or, if ours replaced what was on origin, picks theirs on top. Changes have to be committed first. Nothing offers to overwrite them.

Minke does nothing to a branch while another one is checked out, or a merge, rebase, or cherry-pick is under way that it did not begin. `blocked` says so.

## Submodules

A commit takes in which commit a submodule is at, and not what has changed in it.

Git usually starts itself inside of each submodule to look for changes. Minke's Git never does, because [an agent may have made what is there](../concepts/security.md#what-an-agent-can-do), and its settings can name programs. Instead, it takes the submodules out of the index and adds them again, for which Git only reads the commit. `backend/internal/adapters/git/nested.go` does this. A new call of Git has to be safe in the same way: add it to `TestNothingOfAPlantedRepositoryRuns`.

- `fetch` and `push` leave submodules alone, whatever the user's settings say.
- With submodules, bringing in commits by cherry-pick needs Git 2.45 or newer.

## Taking turns

The agent and Git steps never work in a worktree at the same time, or a commit could catch half an edit. A message waits for the step to end. A step during the agent's turn, or while its background tasks run, is refused with [worktree-in-use](problems.md#worktree-in-use), and so are deleting and restoring during a step. The person's editor is not covered.

Deleting and restoring keep new turns from beginning until they are done.

Each step is noted in the database before it begins, with its time and commit. If Minke dies during one, the next start ends what is left of Git. The person may have gone on in a terminal since, so only two things are taken back: a rebase or cherry-pick, if the step was bringing in and it began at the noted commit, and lock files from the step's own 10 minutes.

## Verification

- `backend/internal/domain/branch/` has tests for what is possible, the steps, their problems, and undo.
- `backend/internal/adapters/git/branches_test.go` covers the commands with a real Git and a bare repository as origin.
- `backend/tests/api/branches_test.go` covers the real API. `frontend/e2e/worktrees.spec.ts` covers the windows.
- `frontend/src/state/live-branch.test.ts` covers what the UI sends, and `frontend/src/mock/git.test.ts` which button it offers when.
- `backend/internal/adapters/git/nested_test.go` plants repositories that run a program, and calls everything next to them.
- Not covered: Git before 2.45, a server that asks for a sign-in, protected branches of a real host, and signed commits.
