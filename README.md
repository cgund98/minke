# Minke

A desktop workbench for agent CLIs. Minke prepares an isolated place for an agent such as Claude Code to work, runs it there, and takes the result through git to a merged pull request.

Early days: the app opens, starts its local API, and connects to it.

## Run it

You need Go, Rust, Node.js 24, and pnpm.

```bash
make setup
make dev
```

`make help` lists the other commands. [Development](docs/guides/development.md) explains them.

## Documentation

The book is in [docs](docs/index.md). Start with the [roadmap](docs/roadmap.md). Agents start with [AGENTS.md](AGENTS.md).
