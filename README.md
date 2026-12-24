# Minke

A desktop workbench for agent CLIs. Minke prepares an isolated place for an agent such as Claude Code to work, runs it there, and takes the result through git to a code review.

<picture>
  <source media="(prefers-color-scheme: light)" srcset="docs/images/session-light.png">
  <img src="docs/images/session-dark.png" alt="A session in Minke. On the left are the sessions of each project, in the middle the conversation with Claude, and on the right the branch, ready to commit, above a terminal in the container">
</picture>

The pictures here and in the docs show sample data.

## Why

Harnesses and models such as Claude are extremely powerful, and a pleasure to use. Running them directly on your own computer is less comfortable, and so is letting them manage your Git flow. Minke has three goals:

1. **Don't reinvent the wheel.** Bring your own subscription and the tools you already trust, such as Claude Code.
2. **Automate the sandbox.** Minke sets up a safe place for each agent and tears it down again. Inside it, the agent has free rein.
3. **Streamline Git.** Minke has an opinionated flow built around code reviews, such as pull requests, and you decide what is committed and pushed.

The idea of wrapping harnesses that people already know was influenced by [Orca](https://github.com/stablyai/orca). The name is a nod to it: a minke is a whale too.

Minke is pre-alpha. The [roadmap](docs/roadmap.md) says what works and what is missing, and [Security](docs/concepts/security.md) what a sandbox does and does not protect.

## Use it

There is no download yet. [Build the desktop app](docs/guides/build-desktop-app.md), then [run Claude in a container](docs/tutorials/claude-in-a-container.md).

## Work on it

You need Go, Rust, Node.js 24, and pnpm.

```bash
make setup
make dev
```

`make help` lists the other commands. [Development](docs/guides/development.md) explains them.

## Documentation

Read the book at [cgund98.github.io/minke](https://cgund98.github.io/minke/). Its pages are in [docs](docs/index.md). Start with the [roadmap](docs/roadmap.md). Agents start with [AGENTS.md](AGENTS.md).
