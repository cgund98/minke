# Test a change

A change is finished when a test would fail without it, and you have seen it work in a running copy. Compiling is not evidence, and neither is a test you have never seen fail.

## The layers

| Layer | Where | Runs | Use it for |
| --- | --- | --- | --- |
| Unit | Beside the code: `*_test.go`, `*.test.ts`, `mod tests` | One package or component, no processes | Rules, edge cases, parsing, component states |
| API | `backend/tests/api/` | The real `minke-api` binary over HTTP | Every route: success, refusals, and what is stored |
| End to end | `frontend/e2e/` | The built UI in WebKit, with a real `minke-api` per test | What a person does: one test per flow, plus the failures they can see |

Each layer has an agent of its own, and none talks to a model:

| Layer | Agent | What it shows |
| --- | --- | --- |
| Unit | `agenttest/` in `backend/internal/domain/agent/`, and a scripted CLI beside the Claude adapter | The rules, and the details of Claude's protocol |
| API | A [fake Claude CLI](#api-tests), as a real process | The Claude adapter, processes, shutdown, and recovery |
| End to end | A [fake agent](#end-to-end-tests) inside the API, which knows nothing of Claude's protocol | What a person sees and does |

Test at the lowest layer that can show the problem. A validation rule needs a unit test and one API test that shows it is wired in, not five browser tests.

| You changed | Add or update | Run while you work |
| --- | --- | --- |
| Go logic | A unit test | `cd backend && go test ./internal/...` |
| A route or its types | An API test, then `make generate` | `make test-api` |
| A component or store | A unit test | `make test-web` |
| Something a person does or sees | An end-to-end test | `make test-e2e ARGS="-g 'part of the name'"` |
| The Rust shell or the handshake | Tests on both ends, and the checks [below](#the-tauri-shell) | `make test-rust` |

Before you finish, run `make lint` and `make test`.

CI runs everything except the end-to-end tests, so a green pull request says nothing about them. Run them on your machine, or start them on GitHub for a branch you have pushed:

```bash
gh workflow run e2e.yml --ref <branch>
```

A failed run has the report and traces attached as `playwright`.

## See it work

1. `scripts/app up` starts a copy with a fake agent, and a browser for it.
2. Do what the user would do. `scripts/app snapshot` shows the page as text, and `click` and `fill` use what is on it. `scripts/app api` asks the API what it has stored.
3. Try it going wrong. Errors of the page and the API are printed before the result of the next command.
4. Take a screenshot with `scripts/app screenshot`, and look at it.
5. `scripts/app down`.

To show a change to others, [record a script](../reference/codebase/app-cli.md#recordings). All commands are in [App CLI](../reference/codebase/app-cli.md).

What only the real Claude, Docker, or a VM can show needs `make up`. Use it in a browser, or with `scripts/app up --attach`. Its log is `.stack/api.log`.

In your summary, say what you ran and what you saw, and what you did not check.

## Go tests

Use [testify](https://github.com/stretchr/testify) in every Go test, with the standard `testing` package around it. No suites.

- `require` stops the test, `assert` goes on. Use `require` by default, and `assert` when several independent facts are worth seeing together, or inside `t.Cleanup`.
- Only call `require` from the test's own goroutine.
- Write cases as a table when they differ only in their input.

Mock an interface with `testify/mock`. Mock what the code under test depends on, such as a repository or a sandbox, never the code itself. Put the mock in `mocks_test.go` beside the tests that use it:

```go
type mockRepository struct{ mock.Mock }

func newMockRepository(t *testing.T) *mockRepository {
	m := &mockRepository{}
	m.Test(t)
	t.Cleanup(func() { m.AssertExpectations(t) })
	return m
}

func (m *mockRepository) GetByID(ctx context.Context, id string) (Project, error) {
	args := m.Called(ctx, id)
	return args.Get(0).(Project), args.Error(1)
}
```

```go
repo := newMockRepository(t)
repo.On("GetByID", mock.Anything, "p1").Return(Project{}, domain.ErrNotFound).Once()
```

Mocks are for unit tests. API tests use the real thing. When a test needs many expectations to say something simple, test it one layer up.

## API tests

They test from the outside, so they may import `backend/api/v1` and nothing from `internal/`. One file per area, such as `health_test.go`.

```go
func TestHealth(t *testing.T) {
	t.Parallel()
	s := startServer(t)

	got := decode[health.Health](t, s.do(t, http.MethodGet, "/api/v1/health", nil, nil), http.StatusOK)
	// …
}
```

- `startServer` gives each test a process and files of its own. At the end the process must exit cleanly, and its log is printed if the test failed.
- `decode` refuses fields that the type in `api/v1` does not have.
- The binary is built with the race detector. A race makes it exit with an error, which fails the test.
- Claude is `backend/tests/api/fake_claude_test.go`, which does what the first word of a message says, such as `say`, `ask`, or `crash`. The test binary itself acts as the CLI. It writes a transcript as Claude's CLI does, and continues it when a conversation is resumed.
- GitHub is `fake_gh_test.go` beside it. It also is the test binary, and answers from a JSON file that the test changes.
- Go caches test results and cannot see that a test depends on a binary it built. `startServer` works around that, so always start the server through it.

## Tests with Docker

The tests with real containers are skipped, unless you name an image that you have and that has `git` in it:

```bash
make test-docker IMAGE=cgundlach13/minke-docker-agent:0.2.0
```

Run them when you change `backend/internal/adapters/docker/`, `backend/internal/adapters/runtimecontract/`, `backend/cmd/minke-guest/`, or the sandbox engine. They pull nothing, and remove the containers and images that they make.

A test of what `sandbox.Runtime` promises goes in `runtimecontract/`, so that every runtime that isolates has to pass it. A test of what only Docker does goes in `docker/`.

## Tests with VMs

They need a Mac with Apple silicon, and an image with `git` and Docker in it. `make microvm-image` makes one:

```bash
make test-microvm IMAGE=cgundlach13/minke-vm-agent:0.1.0
```

Run them when you change `backend/internal/adapters/microsandbox/`, or what the tests with Docker are for. They use the VMs' folder in your home, and remove the VMs, disks, and images that they make. All other tests are kept away from it.

## End-to-end tests

Import `test` and `expect` from `frontend/e2e/test.ts`, not from Playwright.

- Playwright cannot drive a Tauri window on macOS. `frontend/e2e/shell.ts` stands in for the Rust shell: it starts the real API with the real handshake and token, and answers the page's Tauri calls. The [app CLI](../reference/codebase/app-cli.md) uses it too, in plain Node, so it cannot use syntax that has to be compiled. When a Tauri command is added or changed, change it there too.
- The `shell` fixture can break things on purpose: `shell.crashApi()`, `shell.failToStart()`.
- The agent is `backend/internal/adapters/fakeagent/`, which does what the first word of a message says, such as `say`, `ask`, or a failure like `busy` or `crash`. The list is in its `runtime.go`. Add a word when a test needs it.
- The build tag `fakeagent` puts it into the API of these tests, in place of Claude. The app is built without the tag, so it cannot run the fake, and the tests cannot run the real one. `test.use({ agentInstalled: false })` starts without an agent.
- `gh` is always `frontend/e2e/fake-gh.mjs`, so no test uses the sign-in of whoever runs it. Without its file nobody is signed in. `frontend/e2e/github.ts` writes that file, and changes it as people on GitHub would.
- To see a state in between, use a word that stays there, such as `write` or `hang`.
- The helpers in `frontend/e2e/projects.ts` open a repository and start a session. Those in `branches.ts` beside it work with a session's branch.
- The browser logs every refused request as an error. A test that expects one says so with `test.use({ expectedErrors: /status of 422/ })`.
- Do not mock HTTP. If a state is hard to reach, prepare it through the API or the file system.
- Find elements by role and name, as a person would. Never wait for a fixed time.
- A test fails when the page logs an error. The page runs under the packaged app's content security policy.
- Nothing is retried. A test that sometimes fails has found a bug, in Minke or in the test.

After a failure, `frontend/test-results/` holds a screenshot, a trace, and `minke-api.log`. `error-context.md` there describes the page as text. Open a trace with `pnpm exec playwright show-trace <file>`.

## The Tauri shell

No automated test opens the real window. After changing `frontend/src-tauri/`:

1. Run `make dev`. The [log](../reference/codebase/environment.md#logs) must show `listening`, then `GET /api/v1/health` with status 200.
2. Quit the app. The log must end with `stopping` and `stopped`, and no `minke-api` may be left running.
3. Start it again, open a terminal, and run `sleep 100`. Cmd+Q, Quit in the menu, and closing the window must each ask. Choose Cancel, and try the next: it must ask again. Cmd+Q twice in a row must quit at once.
4. Start it again and kill only `minke-api`. The window must say that the local API stopped, and "Try again" must bring it back.
5. On the new-session screen, choose **Open Folder** in the project menu. The system's folder picker must open. Cancel it, open it again, and choose a repository.
6. In a session, **Open in** in the session menu must list the editors that you have, and open the worktree in each. In the menu of a file, it must open that file in the same window of the editor. In the Environment window, it must list the same. With a server running in a container, its link must open the browser.
7. Drop a file from the file manager on a chat, and on the new-session screen. It must wait under the message box. Dropped on the navbar, it must do nothing. Then drag a tab of the sidebar to another place.
8. Open a terminal in the sidebar. Copy with the mouse and Cmd+C, paste, and type with an input method such as Japanese and with the emoji picker. A link that a program marks, as `ls --hyperlink` does with files and `gh` with web pages, opens only if it is a web address.
9. Choose **Show in Finder** in the menu of a file's window. Finder selects the file and does not open it.
