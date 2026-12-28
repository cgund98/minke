# Problems

What the API answers when a request fails. Every error is a problem as [RFC 9457](https://www.rfc-editor.org/rfc/rfc9457) defines it, sent as `application/problem+json`.

```json
{
  "type": "https://github.com/cgund98/minke/blob/main/docs/reference/api/problems.md#folder-unusable",
  "title": "Folder cannot be used",
  "status": 422,
  "detail": "/work/notes.txt is not a folder.",
  "instance": "urn:uuid:5f0c1d9e-6a53-4f0e-9a0b-5b1f1d3f7a11"
}
```

## Members

| Member | Holds |
| --- | --- |
| `type` | One of the [types](#types) below. Without it the problem is `about:blank`, and the status says it all |
| `title` | The same for every problem of a type. For `about:blank`, the name of the status |
| `status` | The same as the response's |
| `detail` | What went wrong this time. For people: clients decide by `type` and `status` |
| `instance` | The request. The UUID is its `request_id` in the log |
| `errors` | An extension: what is wrong with which part of the request, in `message`, `location`, and `value` |

`about:blank` covers a wrong token or origin, an unknown path, a wrong method, a request that does not fit the schema, and everything unforeseen. An unforeseen error has status 500, and only the log says more.

Three things are not problems:

- A sandbox command that failed. The request itself worked, and the sandbox's state says what went wrong.
- An agent's own errors, which are part of the [chat](../agents/agent-runner.md#problems-and-holds).
- What is not HTTP at all, such as a malformed request line. Go's server refuses it before Minke's code runs.

## Types

A type is an identifier. It does not change, also when this page moves.

### session-not-found

404. No session has this ID.

### row-not-found

404. The chat has no row with this key.

### issue-not-found

404. No such issue is open. It may have solved itself.

### project-not-found

404. No project has this ID.

### session-project-differs

409. The session exists in another project. A session stays in its project.

### session-name-taken

409. Another session in the project has this name, perhaps with other capitals, or had it when it was created.

### session-name-unusable

422. `detail` says what is wrong with the name.

### branch-exists

409. A new session's name is that of a branch, whatever the capitals, or a branch such as `<name>/x` is in its way. `detail` names it.

### base-branch-missing

422. The source branch of a new session is not a local branch with a commit.

### worktree-has-changes

409. Deleting the session would lose something. In `errors`, `files` counts what is not committed, and `commits` what no branch holds.

### session-deleting

409. The session is being [deleted](../projects/projects.md#deletion), so nothing else can be done with it.

### deletion-not-cancelable

409. The session is not being deleted, a step of its deletion runs, or something of it may be gone already.

### session-has-no-worktree

409. The session works [in the project folder](../projects/projects.md#in-the-project-folder), so it has no branch or code review, and no worktree to restore. Do not ask again: a session never gets one later.

### runtime-needs-worktree

422. Containers and VMs work only in a worktree, and the session has none, or is to have none. Nothing was stopped.

### worktree-not-ready

409. The [worktree](../projects/worktrees.md#conditions) was deleted, replaced, or not created yet, or the project folder is gone. `detail` says which.

### worktree-in-use

409. The agent or a Git step still works in the worktree. Try again when it is done.

### branch-changed

409. The branch or origin is not as `expected` says. Nothing was done. Get the branch again.

### branch-step-impossible

409. The step does not fit the [branch](../projects/branches.md), such as a squash of somebody else's commits. `detail` says why. Nothing was done.

### code-review-changed

409. The [code review](../projects/code-reviews.md) is not as it was shown: an item of feedback is gone or was sent already, or there is no open one. Nothing was sent. Get it again.

### review-host-refused

409. The review host refused. `detail` holds its words.

### review-host-unavailable

503. The review host cannot be asked: its CLI is missing or not signed in, or it did not answer. `detail` says what to do. Only actions get this. Reading a code review says it in [`availability`](../projects/code-reviews.md#availability).

### commit-not-found

404. The branch has no such commit, or was never pushed.

### git-refused

409. Git could not read or change the repository. `detail` holds what it said.

### folder-unusable

422. There is no folder at the path, or it cannot be a [project](../projects/projects.md) or hold a [worktree](../projects/worktrees.md#where-they-are). `detail` says why.

### repository-elsewhere

422. The folder is inside a repository, or is one of its worktrees. `errors[0].value` holds the folder to open instead.

### message-not-waiting

409. The agent already has the message, so it cannot be taken back.

### message-too-large

413. Send less text, or name a file instead.

### attachment-not-found

404. A message names an attachment that was never copied, or was removed. `detail` holds its ID. Copy the file again.

### skill-not-found

404. The session offers no [skill](../agents/skills.md) with this name, for its file or for a message. A skill that people cannot start, or whose folder was removed, is not offered.

### picture-not-found

404. A path in the worktree has no picture that Minke can [show](../projects/files.md#pictures).

### attachment-too-large

413. The file has more than 100 MB. Nothing was kept.

### outbox-full

429. Too many messages wait in this session.

### request-already-answered

409. The first answer counts. `errors[0].value` holds its decision.

### request-gone

410. The agent no longer waits for this answer: its turn ended, or it withdrew the request.

### agent-gave-no-answer

502. The agent did not write what was asked for, such as a commit message. `detail` says why: it is not installed, not signed in, at a usage limit, or took more than a minute.

### chat-branch-changed

409. The conversation went on from an earlier point, so the cursor leads nowhere. Get the newest page.

### sandbox-deleting

409. The sandbox is being deleted. Try again when it is gone.

### sandbox-command-replaced

409. A later command, such as a stop during a start, took the place of this one.

### sandbox-unavailable

503. What runs the sandboxes does not answer.

### sandbox-not-changed

502. The new sandbox could not be made ready, so the session keeps the one it has. `detail` says why.

### sandbox-not-running

409. A terminal needs a sandbox that runs. Opening one does not start it.

### too-many-terminals

409. The session has 10 terminals already.

### input-not-read

409. The program in the terminal does not read, and there is no more room for what is typed. The rest was dropped.

### earlier-input-not-read

409. This input was typed, but some of what came before was not read, and was dropped. Only a VM answers so, because it finds out later.

### shell-not-found

404. The shell has ended, or another one runs in this terminal now. Nothing was typed.

### sandbox-config-invalid

422. The project's [sandbox settings](../sandboxes/sandbox-config.md), or the user's defaults, cannot be used. `detail` names the file, and the line or the value. When the [path of Claude Code](../sandboxes/sandbox-config.md#the-path-of-claude-code) in a request is refused, `errors[0]` says why, with the `location` `body.settings.hostClaudePath`. The same goes for a [skill path](../sandboxes/sandbox-config.md#skills) that is refused, with the `location` `body.settings.skills[<index>]`.

### sandbox-config-not-approved

409. The project's `.minke/sandbox.toml` is new, or somebody edited it. Show what it runs, and [approve](../sandboxes/sandbox-config.md#approval) it.

### sandbox-config-changed

409. The file does not have the revision that the request names. Get it again.

### minke-stopping

503. The API is shutting down.

## Add a type

Add one only when a client has to act differently on it. Otherwise the status is enough.

1. Name it in `backend/api/v1/problems/schemas.go`.
2. Map the domain's error to it in `backend/internal/presentation/httpapi/problems/problems.go`.
3. Explain it above, under a heading with its name.

## Verification

- `backend/internal/presentation/httpapi/problems/problems_test.go` covers the mapping, that unforeseen errors stay private, and that every type has its heading here.
- `backend/tests/api/access_test.go` covers errors from outside the routes and the ID in the log. `chat_test.go` beside it covers most types against the real API.
- Not covered against the real API: `outbox-full`, `chat-branch-changed`, `minke-stopping`, `sandbox-deleting`, and `sandbox-command-replaced`.
