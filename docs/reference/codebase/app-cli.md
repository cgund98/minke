# App CLI

`scripts/app` runs a copy of Minke for one worktree, uses its page, calls its API, and records it. It is a tool for developing Minke, made for coding agents, and not a part of the app. When to use it: [See it work](../../guides/testing.md#see-it-work).

`scripts/app help` lists the commands with their options. This page has what the help does not say.

## The copy

| | `app up` | `app up --attach` |
| --- | --- | --- |
| Runs | An API and a UI of its own, on free ports | Only a browser, on the copy of `make up` |
| Agent | The [fake one](../../guides/testing.md#end-to-end-tests). It does what the first word of a message says | The real one, which costs tokens |
| GitHub, Docker, VMs | A fake `gh` with nobody signed in, no Docker, no VMs | Yours |
| Starts as the packaged app does | Yes: with the [handshake](../api/local-api.md#starting-and-stopping), a token, and a stand-in for the Tauri shell | No, as in a browser |
| Data | New at every `up`, deleted by `down` | That of `make up` |

- **The fake agent works on this computer,** without a sandbox, and a terminal in the copy is a real shell.
- The UI reloads by itself. After a Go change, `app restart` builds the API again and keeps the data. If the build fails, the old API goes on.
- The page is WebKit, 1280 × 820. It does not run under the packaged app's content security policy. The end-to-end tests do.
- After 30 minutes without a command, the copy stops by itself.

## Output

The result goes to stdout. Before it, stderr gets what went wrong since the last command, also if the command worked:

| Line | Source |
| --- | --- |
| `page error: …` | An exception that nobody caught |
| `console error: …` | `console.error`, and the browser's own line about each refused request |
| `500 GET /api/v1/…` | An answer of the API to the page with status 500 or more |
| `api log: …` | A line of the API's log at level `ERROR`. Not with `--attach` |

A command on the page waits for these until nothing has come for 250 ms, at most 2 seconds.

The exit code is 0, or 1 when the command failed, or 2 when it was typed wrongly. Those lines alone do not make a command fail.

## Refs

`app snapshot` prints the page as text. Each element has a ref, as in `button "Settings" [ref=f1e16]`, which `click`, `fill`, `hover`, and `screenshot --ref` take.

- A ref belongs to the element. When the element has gone, or is behind a dialog, the command fails at once.
- **After a reload, the numbers start again,** so the same ref can be another element. Only refs of the last snapshot count, and each command prints the name of what it used. Vite reloads the page after some edits.
- An element has 5 seconds to become usable.

`app wait` looks for text that is visible, or for a label that was set with `aria-label`.

## The API

`app api` without a path lists the routes, and `app api <word>` those with the word. `app api <method> <path> [body]` calls one. It adds the token, which no command prints. The body goes to stdout and the status to stderr, so `jq` can read the result. A status of 400 or more exits with 1. Only paths under `/api/v1/` are allowed, because anything else would get the token too.

`app events` prints [events](../api/events.md) as JSON, one per line. With `--count`, it exits with 1 when fewer come in time. Nothing is replayed, so start it first: it prints `listening` to stderr when it is ready.

## The shell

In the copy, a stand-in answers what the page asks of the Tauri shell.

- `app choose-folder` answers the next folder picker. Do it before the click that opens one, which is canceled otherwise. `app repository` makes a folder to choose.
- Nothing is opened in other apps. `app shell-calls` prints what would have been, and whether the app has quit.
- After `app crash-api`, the page's "Try again" or `app restart` brings the API back.

With `--attach` there is no stand-in, and these commands fail.

## Scripts

`app run <file>` calls the function that a TypeScript file exports by default, with the page as it is:

```ts
import type { App } from '../frontend/app-cli/script.ts'

export default async function ({ page, shell, chapter, repository, expect }: App) {
  await page.goto('/')
  shell.foldersToChoose.push(await repository('demo'))
  await chapter('Open a project')
  await page.getByRole('button', { name: /^Project:/ }).click()
  await page.getByRole('option', { name: 'Open Folder…' }).click()
  await expect(page.getByRole('button', { name: 'Project: demo' })).toBeVisible()
}
```

- `page` and `expect` are Playwright's, `api` is the UI's typed client, and `shell` is the stand-in. `frontend/app-cli/script.ts` describes each.
- What it returns is printed as JSON. When it throws, the line in the script is printed, and a screenshot is saved.
- Node runs it without compiling, so it cannot use what only TypeScript has, such as `enum`. The file is read again on every run, but files that it imports are not.
- After 5 minutes, it fails and its page is closed.

Keep scripts in `scratch/`. One worth keeping is an end-to-end test. The exception is `frontend/app-cli/screenshots.ts`, which takes the [pictures of the book](../../guides/documentation.md#pictures).

## Recordings

`app run <file> --record <video.webm>` records a script. `app record start` and `stop` record the commands in between, and also the time that passes between them, so a script gives the better video.

- A pointer moves to each target, and a corner says what is done. Screenshots leave both out.
- `chapter`, as a command or in a script, shows a title for 2 seconds. In a script that is not recorded it does nothing.
- `app frames <video>` saves pictures from it, for those who cannot watch a video. It works without a copy.
- The format is WebM. There is no sound.

## Processes and files

One process per worktree holds the copy, with Vite inside of it, and the browser. Each command is a request to it. Commands on the page wait for each other. `api`, `events`, `log`, `status`, and `down` do not wait.

| What | Where |
| --- | --- |
| The API's log | `.stack/app/data/api.log`, or `app log` |
| The process's own log | `.stack/app/background.log` |
| Screenshots and recordings without a name. `down` keeps them | `.stack/app/screenshots/`, `.stack/app/recordings/` |
| The process ID, and the path of the socket | `.stack/app/process.json` |
| The socket | `$TMPDIR/minke-app-<user>/`, which only you can open. `~/.minke/run/` without `TMPDIR` |

- The socket has a place of its own because the system allows about 100 characters, and paths of worktrees are often longer.
- **Whoever can open the socket can run code as you,** with `app run`. There is no port for it.
- `app down` ends the process by force after 15 seconds. The API and the browser stop when the process has gone, whatever ended it.

## Verification

- `frontend/app-cli/` has unit tests beside the code: the command line, refs, waiting for problems, the order of commands, idling, and which addresses are allowed.
- `frontend/e2e/app-cli.spec.ts` runs the real commands: a session from start to end, old refs, a restart, a recorded script, and that no process is left after `down` or `kill -9`.
- Not automated: `frontend/app-cli/screenshots.ts`, `--attach`, `--headed`, ending by force, the limit of 5 minutes, and how a recording looks.
