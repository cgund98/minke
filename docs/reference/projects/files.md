# Files

How Minke shows the files of a session's worktree, and which texts in a chat open one. For a session [in the project folder](projects.md#in-the-project-folder), that folder takes the place of the worktree. The windows are described in [Design language](../codebase/design-language.md#the-sidebar), the routes in `openapi/openapi.json`. [Security](../../concepts/security.md#what-a-path-can-reach) says what a path can reach.

## Reading a file

`GET /api/v1/sessions/{sessionId}/files/content` returns what is at a path now. Everything found there is an answer, not a problem:

| `kind` | When |
| --- | --- |
| `text` | A file of up to 256 KiB. Bytes that are not UTF-8 are replaced |
| `image` | A PNG, JPEG, GIF, or WebP, by the same [rules](../agents/attachments.md#images) as an attached one. It comes with its size in pixels |
| `binary` | One of the first 8000 bytes is zero, as in Git |
| `too_large` | More than 256 KiB. A file of that size takes the window almost half a second to show, and a quarter more for its [colors](#colors-in-code) |
| `missing` | Nothing is there |
| `unreadable` | A folder, a pipe, no permission, or a path that leads out of the worktree. `reason` says which |

- **`version` changes only when the answer does.** A client sends it back as `unless`, and gets a 204 without a body while nothing is new. A file that was touched, or saved without changes, keeps its version. For an image, the version comes from the size and time of the file, so that following it does not read all of it.
- Reading waits for nobody. A file that is being written can show half of its text for a moment.
- Files that Git ignores can be read too.
- When the [worktree](worktrees.md#conditions) cannot be used, the answer is [worktree-not-ready](../api/problems.md#worktree-not-ready).
- Paths are in the query, because the log leaves queries out. A GET answered with 204 is not logged at all.

## Pictures

`GET /api/v1/sessions/{sessionId}/files/picture` returns the bytes of an image. For everything else the answer is [picture-not-found](../api/problems.md#picture-not-found).

**In a chat, a Markdown image whose path is in the worktree is drawn where Claude writes it.** Those that follow each other stand in pairs.

- Claude knows this from a [few sentences](../agents/agent-runner.md#claude-code) that Minke adds to its system prompt. Otherwise it takes Minke for a terminal, and offers links.
- The picture shows what the file is now: when a turn ends, it is fetched again. Claude is asked for a new name for each version, so that both can be seen.
- It is fetched when it is nearly in sight. One that is missing is looked for again when the turn ends, and then "No longer there" stands in its place. One that could not be loaded, such as while the API restarts, is tried again every 3 seconds.
- **Minke never loads a picture from the web.** Its address could carry something out of the worktree. Such an image is a link, as are those outside the worktree and those of another type, such as SVG.
- In a Markdown file, every picture is a link to its file.

A picture opens in a window, fit to it or in full size. The arrows there go through all pictures of the messages that are loaded, those that were attached too, and keep the tab.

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

## Actions

The menu of a file's window copies its path. In the desktop app it also shows the file in Finder, and opens a file of the worktree [in an editor](worktrees.md#open-in-another-app), unless it is `missing` or `unreadable`. Minke never opens a file in the app that the system has for it: an agent may have made the file, and opening could run it.

## Markdown

Files that end in `.md` or `.markdown` are rendered, with a switch to their source. Files and chats use the same parser, for Markdown as GitHub writes it. HTML shows as text, comments are left out, and a picture is a link to its file, except for those that a chat [draws](#pictures). In a link, everything belongs to that link.

A fenced block marked `mermaid` is drawn as a diagram, in files and in chats. Hover shows two buttons: the source of the diagram, and a copy of it. The diagram is an image that Mermaid made from the text, with plain SVG text, on the background of a code block, and with the colors of the [palette](../codebase/design-language.md#color): the `--ansi-*` hues for the nodes, and the text and lines of the window. In a flowchart, a node's color follows its shape: yellow for a decision, green for a start or end, cyan for rounded corners, magenta for other shapes, and blue for a plain box. A node that the diagram colors itself keeps its color. A diagram is drawn again when the palette changes. Text that Mermaid cannot read stays a code block, with the error below it once Claude has stopped writing. Mermaid is loaded when the first diagram comes into view. Limits: 20,000 characters, 300 edges, and 5 seconds. A diagram is not a [picture](#pictures): it has no window, and a wide one is scaled down to the page.

Markdown that would freeze or crash the window shows as plain text: more than about 30 lists in each other, or thousands of `*`, `_`, and `[` in one paragraph.

## Colors in code

The source of a file, a file that Claude has read, and code blocks in Markdown and chats have colors. Diffs have none yet. The [looks](../codebase/design-language.md#color) are few on purpose.

Text shows at once, and its colors follow. [Shiki](https://shiki.style) finds them in a web worker, with the grammars that VS Code uses. `frontend/src/features/sidebar/syntax.ts` lists the 29 languages, and which files and code blocks are in them. Everything else is plain. Grammars come with the app and are loaded when a language is first used, which can take half a second.

- **Lines that stay keep their colors** while a file changes, or while Claude writes a code block. New ones get theirs with the next answer, and a line that grows keeps those of its start. A text that changes is asked for at most every 200 ms.
- In the source of a Markdown file, code blocks are plain.
- A line of more than 1,000 characters is plain.
- When a text takes longer than 10 seconds, it stays plain, and the worker is replaced. When the worker does not start, all code is plain. The browser's console says why, and nothing else does.
- **Shiki's engine for JavaScript has to have the target `ES2018`.** Its other engine needs WebAssembly, which the content security policy forbids, and with a newer target WebKit takes about 2 seconds for the first file in TypeScript or Svelte.
- **No grammar may import `coloring-worker.ts`.** In the packaged app, that runs the worker twice, and TypeScript and Svelte have no colors. The build fails if one does.

## Verification

- `backend/internal/domain/worktreefiles/` has tests for versions, folders, and worktrees that are gone.
- `backend/internal/adapters/folders/worktree_files_test.go` covers every kind on a real disk, and paths and links that lead outside. `backend/internal/adapters/git/ignored_test.go` covers ignore rules with a real Git.
- `backend/tests/api/files_test.go` covers the real API and its log.
- `frontend/src/state/file-links.test.ts` covers which text leads where, `frontend/src/state/live-file.test.ts` the polling, and `markdown.test.ts` and `pictures.test.ts` in `frontend/src/features/sidebar/` the parser and which pictures are drawn, and `diagram-draw.test.ts` and `Diagram.svelte.test.ts` there the diagrams. `frontend/src/components/ui/LazyPicture.test.ts` covers when one is fetched.
- In the same folder, `tokenize.test.ts` covers what gets which look and that every grammar loads, `colorer.test.ts` the worker's queue and its failures, and `coloring.svelte.test.ts` lines that change.
- `frontend/e2e/files.spec.ts` covers the screens with files that change, and `frontend/e2e/attachments.spec.ts` pictures and their windows.
- Not covered: colors in the packaged app. Look at a TypeScript file there after a change to the worker.
- Not covered: whether the real window reports itself hidden when it is minimized or covered. If it does not, the reading goes on.
