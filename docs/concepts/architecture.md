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

Rules sit in the middle, and the outside world at the edges. The domain says what it needs as an interface; an adapter provides it. So a rule can be tested without the real thing, and replacing an adapter does not touch the rules. Only the HTTP edge has code so far. The folders are in [Repository](../reference/repository.md).

## Rejected alternatives

- **SvelteKit.** Minke has three screens and no server to render them. Plain Vite is less to learn and configure.
- **Business logic in Rust,** as robi does. The Go API can run, and be tested, without a window.
- **Tauri commands and events for product data.** A browser and the tests could not use the same path.
