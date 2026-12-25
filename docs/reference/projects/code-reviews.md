# Code reviews

How Minke opens a code review for a session's branch, follows it, and sends its feedback to the agent. "Code review" is a pull request, a merge request, or whatever the host calls it. [Architecture](../../concepts/architecture.md#code-reviews) says why it works this way. What happens to the commits is in [Branches](branches.md), the routes are in `openapi/openapi.json`.

**Minke does not merge.** It leads to the host's page, and notices what happened there.

![The Code review window beside a conversation, with the checks, two new comments that are ticked, and the button "Send 2 to Claude"](../../images/code-review.png)

## The host

GitHub is the only host. `backend/internal/adapters/github/` knows it; the domain, the API, and the UI only know "the host" and its name.

- Every call is `gh api`, on this computer, with the sign-in that the person's `gh` has. Minke stores no token and never asks for one.
- [`--gh-command`](../api/local-api.md#files-and-programs) names the program. If it is not on the `PATH`, Minke also looks in `/opt/homebrew/bin` and `/usr/local/bin`, as an app opened from the Finder gets a short `PATH`.
- The repository comes from the address of `origin`. An SSH alias is resolved with `ssh -G`.
- What people write goes over stdin, never in an argument.

## Availability

`availability` says why there may be nothing to show. It is a state, not a failed request. `host.hint` says what to do.

| Value | Means |
| --- | --- |
| `ready` | The host answered |
| `not_installed` | There is no `gh` |
| `signed_out` | `gh` is not signed in to this host |
| `unknown_host` | `origin` is not on a host that Minke knows |
| `fork` | `origin` is a fork. Open the code review in the browser |
| `unreachable` | The host did not answer. What is shown is from `checkedAt` |

Commit and push work in all of them.

## Which one counts

Minke asks by branch name, so a code review that was opened in a browser or by an agent appears by itself.

1. The newest open one whose head is this branch, in this repository.
2. Otherwise the one that was stored with the session.
3. Otherwise a merged or closed one, only if its head is a commit that the branch has held. An old one with a reused branch name does not count.

The session stores its number, and whether it was merged or closed. All else is asked for again after a start.

Checks, and the need for a rebase, are only shown when the host's head is the commit that origin has. Otherwise they are about an older push.

## Following

No host can call a desktop app, so Minke asks. One question covers all sessions of a repository. Comments and checks are read only when something has changed.

| When | Every |
| --- | --- |
| Checks run, or a push or a new code review is less than 2 minutes old | 15 seconds |
| Otherwise, for sessions with a branch on origin | 60 seconds |
| After an error, or with fewer than 500 calls left in the hour | 5 minutes |
| Merged or closed, or no window is open | Not at all |

It also asks when the window opens, after a push, and when Minke gets the focus, at most every 10 seconds. A change is sent as [`minke.code_review.v1.changed`](../api/events.md#event-types).

**Somebody else's push shows early.** When the host has a commit that the branch has never held, Minke fetches that one branch, once for each such commit. The commits then count as [somebody else's](branches.md#reading). This changes no file, and does not weaken the lease of a force push. The host's answer also says when the source branch has moved, and Minke fetches that too.

## Creating

`POST .../code-review` needs everything committed and pushed, no commits of somebody else that are not brought in, and a source branch that is on origin. If one exists already, that one is shown.

The title is suggested from the oldest commit. The description is the repository's `pull_request_template.md`, or else a list of the commits. **Write with Claude** works as for [commits](branches.md#messages-by-claude).

If the repository has a template, Claude gets it with its instructions, and fills it in: it keeps the headings, checklists, and fixed text, goes by the HTML comments but leaves them out, ticks only what the changes show, and leaves a section empty when they do not say what belongs there. The template is read from the session's worktree each time, not from the form, so what the person has typed there does not count.

Minke looks for `pull_request_template.md`, in upper or lower case, in `.github/`, the top folder, and `docs/`, in this order. It skips one that is longer than 64 KB, or a link that [leads out of the worktree](../../concepts/security.md#what-a-path-can-reach). It does not read a `PULL_REQUEST_TEMPLATE/` folder with several.

After a rebase onto another source branch, the next push points the code review at it. If there is nothing to push, that happens at once. If the host refuses, the code review stays where it was, `problem` says so, and `POST .../code-review/retarget` tries again.

## Feedback

| Source | Counts as new when |
| --- | --- |
| Comments on code | The thread is not resolved |
| A reviewer's summary | Always |
| General comments | Not written by a bot |
| Failed checks | They belong to the newest commit, and no newer run has replaced them |

- What was sent to the agent is not new any more. Which items those are is stored with the session.
- Comments of the person's own count when they begin a thread. Their replies do not.
- **Anyone can comment on a public repository, and the agent acts on what it is sent.** Items by people who are not an owner, a member, or a collaborator are marked "outside the project", and start unticked. Nothing is sent without the person's press.

`POST .../code-review/feedback` takes IDs. The API builds the message from what the host said, not from what the page holds. A failed check gets the end of its log: up to 200 lines and 16 KB, without escape sequences. Without a log, it gets the link.

Items are marked as sent after the message was accepted. A crash in between shows them as new again. Taking the message back does so too.

## Verification

- `backend/internal/domain/codereview/service_test.go` covers which one counts, what is new, how often to ask, and early fetches.
- `backend/internal/adapters/github/github_test.go` covers answers recorded from GitHub, exit codes, addresses, and logs.
- `backend/tests/api/code_reviews_test.go` covers the real API with a fake `gh`. `frontend/e2e/code-reviews.spec.ts` covers the windows with another.
- `frontend/src/state/live-code-review.test.ts` covers answers that come in the wrong order.
- Not covered: creating, retargeting, and following a code review on the real GitHub, GitHub Enterprise, and its limits.
