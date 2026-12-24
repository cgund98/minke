# Introduction

Minke is a desktop workbench around agent CLIs. It creates a git worktree and an isolated environment, runs a CLI such as Claude Code inside it, and takes the result through git to a code review. It has no agent loop of its own.

![A session in Minke. On the left are the sessions of each project, in the middle the conversation with Claude, and on the right the branch, ready to commit, above a terminal in the container](images/session-dark.png)

The pictures in this book show sample data.

## Why Minke exists

Harnesses and models such as Claude are extremely powerful, and a pleasure to use. Running them directly on your own computer is less comfortable, and so is letting them manage your Git flow. Minke has three goals:

1. **Don't reinvent the wheel.** People bring their own subscriptions and the tools they already trust, such as Claude Code.
2. **Automate the sandbox.** Minke sets up a safe place for each agent and tears it down again. Inside it, the agent has free rein. [Security](concepts/security.md) says what that protects, and what it does not.
3. **Streamline Git.** The flow is opinionated and built around [code reviews](reference/projects/code-reviews.md), such as pull requests. The person decides what is committed and pushed.

The idea of wrapping harnesses that people already know was influenced by [Orca](https://github.com/stablyai/orca). The name is a nod to it: a minke is a whale too.

## Where to start

**To use Minke,** [build the desktop app](guides/build-desktop-app.md), then [run Claude in a container](tutorials/claude-in-a-container.md). When a project needs other tools, use your own image [in containers](guides/own-container-image.md) or [in VMs](guides/own-vm-image.md).

The rest of this book is for the people and agents who build Minke.

| Module | Read it to | Start with |
| --- | --- | --- |
| Concepts | Understand how Minke works, and why | [Architecture](concepts/architecture.md) |
| Tutorials | Learn by doing | [Run Claude in a container](tutorials/claude-in-a-container.md), [Your first change](tutorials/first-change.md) |
| Guides | Get a task done | [Run Minke](guides/development.md), [Test a change](guides/testing.md) |
| Reference | Look up exact details | [Repository](reference/codebase/repository.md) |

The reference is in five groups:

| Group | Start with |
| --- | --- |
| Codebase | [Repository](reference/codebase/repository.md) |
| API and storage | [Local API](reference/api/local-api.md) |
| Projects and branches | [Projects and sessions](reference/projects/projects.md) |
| Agents | [Agent runner](reference/agents/agent-runner.md) |
| Sandboxes | [Sandbox](reference/sandboxes/sandbox.md) |

What the product should do and look like is in a separate repository, `minke-design`: start with its `product/` folder. When this book and that one disagree about the product, ask.
