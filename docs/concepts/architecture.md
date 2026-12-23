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

Rules sit in the middle, and the outside world at the edges. The domain says what it needs as an interface; an adapter provides it. So a rule can be tested without the real thing, and replacing an adapter does not touch the rules. The HTTP edge and the event bus have code so far. The folders are in [Repository](../reference/repository.md).

## Events

Some things happen without the client asking, so the API needs a way to speak first. Code that changes something publishes an event on a bus in memory, and one HTTP stream carries all of them to each client. The publisher does not know who listens, and never waits for them: a stuck window must not hold up an agent.

The price is that an event can be lost, in a full queue or between two connections. So an event is a hint that something changed, never the only record of it. A client that reconnects reads the state again. The details are in [Events](../reference/events.md).

## Rejected alternatives

- **SvelteKit.** Minke has three screens and no server to render them. Plain Vite is less to learn and configure.
- **Business logic in Rust,** as robi does. The Go API can run, and be tested, without a window.
- **Tauri commands and events for product data.** A browser and the tests could not use the same path.
- **A stream per feature.** Browsers allow only a few connections to one server at a time.
- **A queue without a limit for each client.** One that stops reading would use more and more memory.
