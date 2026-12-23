# Introduction

Minke is a desktop workbench around agent CLIs. It creates a git worktree and an isolated environment, runs a CLI such as Claude Code inside it, and takes the result through git to a merged pull request. It has no agent loop of its own.

This book is for the people and agents who build Minke.

| Module | Read it to | Start with |
| --- | --- | --- |
| Concepts | Understand how Minke works, and why | [Architecture](concepts/architecture.md) |
| Tutorials | Learn by building something small | [Your first change](tutorials/first-change.md) |
| Guides | Get a task done | [Run Minke](guides/development.md), [Test a change](guides/testing.md) |
| Reference | Look up exact details | [Repository](reference/repository.md) |

The [roadmap](roadmap.md) says what exists, what is next, and what is undecided.

What the product should do and look like is in a separate repository, `minke-design`: start with its `product/` folder. When this book and that one disagree about the product, ask.
