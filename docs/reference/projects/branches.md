# Branches

How Minke reads a session's branch, and what it does with it: commit, push, change the commits, rebase, undo. The windows are described in [Design language](../codebase/design-language.md), the routes in `openapi/openapi.json`. What comes after a push is in [Code reviews](code-reviews.md).

## Reading

`GET /api/v1/sessions/{sessionId}/branch` asks Git each time, so a commit made in a terminal counts as much as one made in Minke. `GET .../changes` returns the diffs.

- Uncommitted changes include new files. The person's index is not touched.
- Commits are those that the source branch does not have, neither here nor on origin.
- **The branch's reflog tells ours from theirs.** A commit on origin that the branch no longer has is one we replaced if the reflog knows it, and otherwise somebody else's. When the reflog has expired, it counts as somebody else's.
- A replaced commit with the author, author date, and subject of one of ours is an **older version** of it, such as after a rebase. The UI counts those, and strikes through only the others.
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

- **`expected` holds the commits that were on the screen.** If the branch or origin is elsewhere by now, the answer is [branch-changed](../api/problems.md#branch-changed), and nothing was done.
- Fold and squash are impossible with a merge or somebody else's commit.
- A step goes on when the client leaves. It gets 10 minutes, hooks included.
- What a hook adds to a message is kept. Commit hooks do not run for a squash when there are no changes to commit.
- Messages are suggested by simple rules: a ticket name such as `HAR-142` comes first, and a squash lists the subjects of the other commits. Claude can [write one instead](#messages-by-claude).

## Changing commits

`POST .../branch/edit` changes a commit that is there already. Only the copy here changes: origin follows with the next push.

| `action` | Does |
| --- | --- |
| `reword` | Gives any commit a new message |
| `squash_into` | Puts `commit` into `target`, which keeps its place and message. The other's subject becomes a line in it |
| `fold_into` | Puts all uncommitted changes into `commit` |
| `move` | Puts `commit` at `position`, where 0 is the newest |
| `uncommit` | Takes the newest commit apart. Its changes are uncommitted again |
| `drop` | Removes the commit and its changes. Not for the only one |

- Impossible with a merge or somebody else's commit on the branch, after the code review was merged, and with a Git older than 2.40. `fixed` says why.
- Folding commits the changes first, with hooks. Of the rest, only a new message for the newest commit runs hooks.

**New commits are made in memory.** `git merge-tree` and `git commit-tree` touch no file, index, or branch, so a conflict is known before anything has changed. Then the branch moves at once, with its lease on the old commit. Commits before the first change keep their hash; the others keep their author and date, and are signed if Git is set to.

**What happens to files:** dropping and rebasing change them, all else leaves them alone. Uncommitted changes go on top of the new files. Minke stops, and changes nothing, when they conflict, when an ignored file is in the way, or when a file was edited meanwhile.

## The source branch

`behind` holds what is new on it. Its newest state is the local branch or the one on origin, whichever contains the other. If they went apart, the local one counts.

`POST .../branch/rebase` puts the session's own commits onto it, or onto another local branch with `base`, which is the source from then on. Origin is asked first. Otherwise it is asked for the source branch only when Branch opens, at most every 10 minutes, and when the [review host](code-reviews.md#following) says that it has moved: a fetch can make an SSH agent ask the person.

## When commits conflict

Minke starts a real `git rebase -i` in the worktree and pauses, because an agent and a person in a terminal both understand that. **Until it is finished, the branch stays where it was.**

- Uncommitted changes are set aside first, in a commit at `refs/minke/set-aside/<session>/<commit>`, and come back at the end. As long as that ref exists, deleting the session counts them as a loss.
- `paused.files` names the files that still have a conflict: those with markers, and those that one side deleted, until they were changed or the agent had a turn. The diff scope `conflict` shows them.
- **Ask Claude to resolve** sends the names of the files. Claude only edits them, and leaves the rebase alone.
- `POST .../branch/rebase/continue` commits the result, and may pause again at the next commit. `POST .../branch/rebase/cancel` gives everything back. New files that appeared in the meantime are kept.
- Nothing else on the branch is possible until then. The chat is.

If the changes that were set aside conflict at the end, the rebase stays done, and the problem is `put_back`. Its message says what became of each file:

- Text comes back with conflict markers.
- A file that cannot have markers, such as a binary one, comes back as the person had it. The other version is in the last commit.
- A file that somebody has edited in the meantime stays as it is. The earlier change to it stays at the ref, which the message names, until the session is deleted.

**Continue** stages the files as they are, with two exceptions. New files stay out if a `.gitignore` that was set aside ignores them, even when the one in force does not. A submodule changes only if it had a conflict.

Somebody may end the rebase in a terminal. If the branch still has its old commits, the rebase was canceled. If Git's reflog says that the rebase was finished, it is done. In both cases Minke puts the changes back, but never over a file that was edited since. Otherwise it touches nothing, and `pauseLost` and `blocked` say where the changes are.

## Undo

`POST .../branch/undo` takes back the last change: a fold, squash, new message, move, uncommit, drop, or rebase. It is possible until the next change or push, while the branch and origin are where the change left them. Undoing a drop or a rebase changes files back, and is refused for the same reasons as doing it.

`undoable` names the commit that was changed, or a neighbor of one that is gone.

## Messages by Claude

**Write with Claude**, under a commit's message, calls `POST .../branch/message` for a `commit`, `squash`, `reword`, or `code_review`. It only fills in the text. The person can change it, or put the old one back.

Each press is one call to Claude, with the model that the CLI uses by default. It is separate from the session's chat: it has no tools, saves no transcript, and loads none of the person's hooks, plugins, or `CLAUDE.md` files. It runs in the session's [sandbox](../sandboxes/sandbox.md), and starts that if it is stopped.

- Claude gets the changes that the commit will hold, the messages that the new one replaces, and the subjects of up to 15 commits from before the branch, whose style it follows. For a code review, it also gets the repository's [template](code-reviews.md#creating). It sees up to 16 KB of each file and about 100 KB of everything, and is told where something is left out.
- The fields are locked meanwhile. **Stop writing**, a Git step, a turn of the agent, or leaving the form ends the call, and the text stays as it was.
- When Claude is not installed, not signed in, at a limit, or silent for a minute, the answer is [agent-gave-no-answer](../api/problems.md#agent-gave-no-answer).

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
| `fetch` | Origin could not be asked before a rebase |
| `carry` | Uncommitted or ignored files are in the way of a rebase or drop. Nothing was done |
| `put_back` | A rebase is over, but not all changes that were set aside could simply be put back. `files` names those with conflict markers |

When somebody else has pushed, Minke fetches and shows their commits. `POST .../branch/bring-in` takes them: it rebases ours onto them, or, if ours replaced what was on origin, picks theirs on top. Changes have to be committed first. Nothing offers to overwrite them.

Minke does nothing to a branch while another one is checked out, or a merge, rebase, or cherry-pick is under way that it did not begin. `blocked` says so.

## Submodules

A commit takes in which commit a submodule is at, and not what has changed in it.

Git usually starts itself inside of each submodule to look for changes. Minke's Git never does, because [an agent may have made what is there](../../concepts/security.md#what-an-agent-can-do), and its settings can name programs. Instead, it takes the submodules out of the index and adds them again, for which Git only reads the commit. `backend/internal/adapters/git/nested.go` does this. A new call of Git has to be safe in the same way: add it to `TestNothingOfAPlantedRepositoryRuns`.

- `fetch` and `push` leave submodules alone, whatever the user's settings say.
- With submodules, bringing in commits by cherry-pick needs Git 2.45 or newer.

## Taking turns

The agent and Git steps never work in a worktree at the same time, or a commit could catch half an edit. A message waits for the step to end. A step during the agent's turn, or while its background tasks run, is refused with [worktree-in-use](../api/problems.md#worktree-in-use), and so are deleting and restoring during a step. The person's editor is not covered.

Deleting and restoring keep new turns from beginning until they are done.

Each step is noted in the database before it begins, with its time and commit. If Minke dies during one, the next start ends what is left of Git. The person may have gone on in a terminal since, so little is done:

- A rebase or cherry-pick is taken back, if the step was bringing in and it began at the noted commit.
- A rebase or drop that had begun to change files is finished: a file that is as it was gets its new content, and one that was edited since is left alone. `refs/minke/carry/<session>` keeps what this needs.
- A rebase that had paused stays paused. One that was about to is canceled.
- Lock files from the step's own 10 minutes are removed.

## Verification

- `backend/internal/domain/branch/` has tests for what is possible, the steps, their problems, and undo.
- `backend/internal/adapters/git/branches_test.go` covers the commands with a real Git and a bare repository as origin. `rewrite_test.go` beside it covers changed commits, every kind of uncommitted file, and a crash between any two steps. `pause_test.go` covers conflicts, and `git gc` while one waits.
- `backend/tests/api/branches_test.go` and `rewriting_test.go` cover the real API. `frontend/e2e/worktrees.spec.ts` and `commits.spec.ts` cover the windows.
- `frontend/src/state/live-branch.test.ts` covers what the UI sends, and `frontend/src/mock/git.test.ts` which button it offers when.
- `backend/internal/adapters/git/nested_test.go` plants repositories that run a program, and calls everything next to them.
- Not covered: restoring a deleted worktree while a rebase is paused, Git before 2.45, a server that asks for a sign-in, protected branches of a real host, and signed commits.
