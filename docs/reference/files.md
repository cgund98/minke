# Files

How Minke shows the files of a session's worktree, and which texts in a chat open one. The windows are described in [Design language](design-language.md#the-sidebar), the routes in `openapi/openapi.json`. [Security](../concepts/security.md#what-a-path-can-reach) says what a path can reach.

## Reading a file

`GET /api/v1/sessions/{sessionId}/files/content` returns what is at a path now. Everything found there is an answer, not a problem:

| `kind` | When |
| --- | --- |
| `text` | A file of up to 256 KiB. Bytes that are not UTF-8 are replaced |
| `binary` | One of the first 8000 bytes is zero, as in Git |
| `too_large` | More than 256 KiB. A file of that size takes the window almost half a second to show |
| `missing` | Nothing is there |
| `unreadable` | A folder, a pipe, no permission, or a path that leads out of the worktree. `reason` says which |

- **`version` changes only when the answer does.** A client sends it back as `unless`, and gets a 204 without a body while nothing is new. A file that was touched, or saved without changes, keeps its version.
- Reading waits for nobody. A file that is being written can show half of its text for a moment.
- Files that Git ignores can be read too.
- When the [worktree](worktrees.md#conditions) cannot be used, the answer is [worktree-not-ready](problems.md#worktree-not-ready).
- Paths are in the query, because the log leaves queries out. A GET answered with 204 is not logged at all.

## Following a file

A file is read again 2 seconds after each answer, as long as its tab is in front and the page is visible. The keyboard may be elsewhere, such as in the message box, and so may the focus of the system. With a split sidebar, that is up to two files.

- A file has to be missing twice in a row before the window says so. Some programs save by deleting and writing again.
- When a request fails, the text stays, and the next one is tried.

## Listing a folder

`GET /api/v1/sessions/{sessionId}/files` lists one folder, without what Git ignores: up to 5,000 entries, folders first. A folder that is gone is empty.

The tree reads a folder when it is opened. When Files comes to the front, and whenever the branch is read again, it reads all open folders again. A link to a folder is listed as a file. In a submodule, ignored files show too.

## Links

In what Claude writes, these open a file:

| Text | Examples |
| --- | --- |
| A Markdown link to a path | `docs/roadmap.md`, `src/a.ts:12`, `src/a.ts#L12` |
| Code in a sentence that has a slash and a file extension | `src/a.ts`, `src/a.ts:12` |

- Paths start at the top of the worktree. Full paths count if they are in the worktree of the session.
- With a line, the file is read again, and then the window scrolls there.
- A path that leads out of the worktree is no link, and neither is a web address.
- Nobody checks whether the file exists. If it does not, its window says so, and shows it once it is written.

In a Markdown file, links start in the folder of that file, or at the top with a leading slash. Code there is only code.

## Markdown

Files that end in `.md` or `.markdown` are rendered, with a switch to their source. Files and chats use the same parser, for Markdown as GitHub writes it. HTML shows as text, comments are left out, and a picture is a link to its file. In a link, everything belongs to that link.

Markdown that would freeze or crash the window shows as plain text: more than about 30 lists in each other, or thousands of `*`, `_`, and `[` in one paragraph.

## Verification

- `backend/internal/domain/worktreefiles/` has tests for versions, folders, and worktrees that are gone.
- `backend/internal/adapters/folders/worktree_files_test.go` covers every kind on a real disk, and paths and links that lead outside. `backend/internal/adapters/git/ignored_test.go` covers ignore rules with a real Git.
- `backend/tests/api/files_test.go` covers the real API and its log.
- `frontend/src/state/file-links.test.ts` covers which text leads where, `frontend/src/state/live-file.test.ts` the polling, and `frontend/src/features/sidebar/markdown.test.ts` the parser.
- `frontend/e2e/files.spec.ts` covers the screens with files that change.
- Not covered: whether the real window reports itself hidden when it is minimized or covered. If it does not, the reading goes on.
