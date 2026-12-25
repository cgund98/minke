# Architecture

The parts Minke is made of, and why the work is divided this way.

## Three parts

```text
Minke.app
├── UI (Svelte 5, in a webview) ── HTTP ──► minke-api
└── Shell (Tauri, Rust) ── starts and stops ──► minke-api (Go)
```

- **The UI** shows state and sends requests. It holds no business rules and starts no processes.
- **The shell** owns the window, the operating system's features, and the API's lifetime. It holds no product rules.
- **The API** does everything else, and does not need the shell to be there.

That last point shapes the project. Because the API runs alone, a browser, a test, or an agent can use the same product the window does. It is also why the UI talks to it over HTTP and not through Tauri's own commands, which exist only inside the window.

## Inside the API

Rules sit in the middle, and the outside world at the edges. The domain says what it needs as an interface; an adapter provides it. So a rule can be tested without the real thing, and replacing an adapter does not touch the rules. The folders are in [Repository](../reference/codebase/repository.md).

## Agents

Minke has no agent loop. It runs the CLI that the user already has, and its work is everything around that: starting it, passing messages and approvals, and knowing what is true after something broke.

Two parts share this, and neither knows the other. The [sandbox engine](../reference/sandboxes/sandbox.md) keeps a place to run programs. The [agent runner](../reference/agents/agent-runner.md) keeps a conversation. A thin adapter joins them, so another kind of sandbox or another CLI replaces one side only.

Both work the same way. Something may crash between any two steps, so neither remembers which step comes next. Each compares what was asked for with what it can observe, does one thing, and looks again. Recovery after a crash is then the ordinary path, not a special one.

The CLI's transcript is the only record of a conversation. A copy of our own would be a second truth, and wrong whenever the user continues a session in a terminal.

## Worktrees

A session works in a Git worktree and on a branch of its own, unless the user chooses otherwise. So two agents never change the same files, and the branch is what is left when a session is deleted.

**The exception is a session in the project's own folder,** for a small task that is not worth a branch. It gives up what a worktree is for: the agent edits beside the user's own uncommitted work, which Minke cannot undo, and two such sessions can edit the same files. So three things follow:

- It runs on this computer only. A sandbox around the user's own checkout would protect little, and the agent [asks before each command](../reference/agents/agent-runner.md#approvals) there.
- The branch is the user's. Minke neither shows it nor changes it, and the API refuses to, whoever asks.
- The folder is the user's. For such a session, Minke deletes, restores, and adds nothing in it.

What such a session has is in [Projects and sessions](../reference/projects/projects.md#in-the-project-folder). The rest of this section is about worktrees.

A worktree is an ordinary folder, and people delete folders. So Minke does not trust its own record of one: it looks, stops the agent when the worktree is gone, and says what is lost. It brings nothing back by itself. The person may want the Trash first, and Claude remembers edits that no longer exist. What happens in each case is in [Worktrees](../reference/projects/worktrees.md#conditions).

Git is also the only record of a branch. Minke reads it each time and stores no copy, so a commit from a terminal is as good as one from a button. Every step says what it expects to find, and does nothing if that has changed. The person decides on each one: nothing is committed or pushed without a button that says so. [Branches](../reference/projects/branches.md) has the details.

## Changing history

An agent's commits are rarely what a reviewer should read, so Minke lets the person reorder, join, and drop them, and move the branch. All of that can go wrong in the middle. So the new commits are made first, without touching a file, and a conflict is known before anything has changed. Only then does the branch move.

A conflict needs somebody to edit files. For that Minke starts an ordinary `git rebase`, which the agent and any terminal understand, and which outlives a restart. The branch itself does not move until it is finished, so canceling is always possible.

## Code reviews

A code review belongs to the host, and people act on it there. Minke creates it, brings its feedback to the agent, and says what has become of it. Merging stays on the host, where the project's rules for it are.

A host cannot call a desktop app, so Minke asks again and again, and only while a window is open. The domain knows a host only as an interface. [Code reviews](../reference/projects/code-reviews.md) has the details.

## Events

Some things happen without the client asking, so the API needs a way to speak first. Code that changes something publishes an event on a bus in memory, and one HTTP stream carries all of them to each client. The publisher does not know who listens, and never waits for them: a stuck window must not hold up an agent.

The price is that an event can be lost, in a full queue or between two connections. So an event is never the only record of a change. A client that has missed one, or reconnects, reads the state again.

Each client hears of every session, not only of the one it shows. The list of sessions has to show that another one needs an answer, and one connection has to be enough for that. The details are in [Events](../reference/api/events.md).

**A terminal on screen is the exception, with a stream of its own.** Its output is a lot, concerns one window, and has to wait for that window instead of being dropped. At most two are on screen, so the browser's few connections suffice. The details are in [Terminal](../reference/sandboxes/terminal.md).

## Rejected alternatives

- **Worktrees in a folder of Minke's own,** such as `~/minke`. Inside the project they are where people look for them, on the same disk, and go away with it. The price is that Git must be told to ignore them.
- **A made-up worktree for a session in the project folder.** Code that deletes or commits would then have to remember that it is not a real one. Without any, it has nothing to work on.
- **One session at a time in the project folder.** The user works there too, so a lock between sessions would promise more than it holds.
- **Restoring a deleted worktree without asking.** See above.
- **Resetting a branch and committing again to squash.** A crash in between would leave the branch without its commits. Minke makes the new commit first, and then moves the branch.
- **`git rebase --autostash` to pause.** It leaves new files in the worktree, where they end up in the resolved commit.
- **A ref under `refs/worktree/` for what is set aside.** `git gc` deletes what only that holds.
- **Fetching all branches on a timer.** It can make an SSH agent ask the person when nobody is there.
- **Merging from Minke.** It would have to know each host's rules, and the person has the page open anyway.
- **SvelteKit.** Minke has three screens and no server to render them. Plain Vite is less to learn and configure.
- **Business logic in Rust,** as robi does. The Go API can run, and be tested, without a window.
- **Tauri commands and events for product data.** A browser and the tests could not use the same path.
- **A stream per feature.** Browsers allow only a few connections to one server at a time.
- **WebSockets for the terminals.** They need a library, and their own rules for the token, for errors, and for the end of the API. A key takes 1 to 2 ms through a request, which nobody notices.
- **A stream for the chat that is open.** It would send less, but take a second connection, and a third path for the state of the other sessions.
- **Watching the disk for open files.** It needs a watcher for each worktree, with limits that differ between systems. Reading at most two small files every 2 seconds is cheaper to get right.
- **`ETag` for unchanged files.** The window calls from another origin, so it would take exceptions for two headers, and the browser's cache would have a say. A version in the query does the same.
- **Listing the whole worktree at once.** Even a fast answer is megabytes for a large project, again at every refresh.
- **Asking which paths in a chat exist.** The answer is wrong as soon as the agent writes the file.
- **Agents that go on without Minke.** They would need a supervisor of their own, and could act with nobody there to see it.
- **A queue without a limit for each client.** One that stops reading would use more and more memory.
