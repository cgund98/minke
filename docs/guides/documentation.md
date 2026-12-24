# Write documentation

The book is the project's memory. An agent starts each task knowing only the code and what is written here, so a decision that is not written down gets made again, differently.

## Pick the module

Ask what the reader is doing when they open the page.

| Module | The reader wants to | Holds | Does not hold |
| --- | --- | --- | --- |
| `docs/concepts/` | Understand | How it fits together, why this way, what was rejected | Steps, exact values |
| `docs/tutorials/` | Learn by doing | One path from start to finish that always works | Options, or every detail |
| `docs/guides/` | Get a task done | Steps toward one goal, for someone who knows the basics | Background, full tables |
| `docs/reference/` | Look something up | Exact and complete facts: protocols, limits, layouts | Persuasion, steps |

When a page wants to be two of these, split it and link the halves. A new area usually starts with a reference page, and gets a concept page when there is a "why" that spans several of them.

These live elsewhere:

- `AGENTS.md`: what every agent must know before it changes anything. Rules only, short. Rules for one area go in `backend/AGENTS.md` or `frontend/AGENTS.md`, never in both places. Where a `CLAUDE.md` sits beside one, it only imports it.
- `docs/roadmap.md`: what exists, what is next, and what is undecided. It is not on the site, so pages cannot link to it.
- A code comment: why this line is not what you would expect.
- `scratch/`, which git ignores: specs for work in progress, and notes nobody else needs.

## Add a page

1. Create it in its module's folder. Only the reference has subfolders, one for each [group](#the-groups-of-the-reference).
2. Add it to `nav` in `zensical.toml`.
3. Start it in the shape below.
4. Run `make lint-docs`, and look at it with `make docs-serve`.

**Concept:** a title, a sentence on what it explains, the explanation, and `## Rejected alternatives` when there are any.

**Tutorial:** what the reader will have at the end, what they need, numbered steps that each show the expected result, and how to undo it. Follow it yourself, from a clean checkout, before you commit it and whenever you change it.

**Guide:** named after the goal, as a verb. One section per task.

**Reference:**

```markdown
# <Area>

<What this page covers. Link to the concept that explains why.>

## <Facts, in sections someone would search for>

## Verification
```

- **Verification** names the tests that hold the page to its word, and what they do not cover.

## The groups of the reference

Pick the group by what the page is about, not by which code it describes.

| Folder in `docs/reference/` | About |
| --- | --- |
| `codebase/` | Working on Minke itself: where code goes, how the UI looks, ports and logs |
| `api/` | What all areas share: how the API is started and called, its events, its errors, what it stores |
| `projects/` | Projects and their sessions, and what is in the repository: worktrees, branches, files, code reviews |
| `agents/` | Running an agent, and what people send it |
| `sandboxes/` | Where agents and shells run, and the settings for it |

Add a group only when at least two pages need it. Groups have no groups inside.

## Pictures

Pictures of the app are in `docs/images/`. One script takes them all, from the sample data:

```bash
scripts/app up
scripts/app run frontend/app-cli/screenshots.ts
scripts/app down
```

- Take them again when a screen that they show has changed, and look at each before you commit it.
- Add a picture to the script, not by hand, so that the next person can take it again.
- **Show only what the real app does.** The sample data also has screens that are ahead of the API, or differ from it. The Environment window is one.
- Never show real projects, paths, or names. The site is public.
- Describe the picture in its alt text. Agents read that, and not the picture, so the page has to be complete without it.

## From spec to page

The book describes what is built. A spec for work in progress goes in `scratch/specs/`, and is never committed.

1. Write a spec before the code when a change adds an area, a protocol, or a security boundary.
2. Build it. The spec may be wrong by the end, and that is fine.
3. In the same commit as the code, write the pages from what was built: the facts in reference, the reasons and rejected alternatives in concepts.
4. Delete the spec.

`scratch/` exists only in your own worktree and disappears with it. Nobody else can read a spec there, so do not link to one from the book or the code.

## Keep it true

1. **Docs are part of the change.** A change to behavior, a default, a limit, or an interface updates its page in the same commit.
2. **One owner per fact.** Write it once and link to it. The API's routes and types are owned by the Go code and `openapi/openapi.json`; do not copy them into a page.
3. **Say what is true now.** Describe the code as it is, not how it changed. History is in git.
4. **When a page and the code disagree,** find out which is right, fix the other, and say so.
5. **Record what was rejected,** with the reason. It is what stops the next agent from proposing it again.
6. **Delete a page** with the feature it describes.

Do not write in the first person, as in "I" or "my". Say what Minke does, or address the reader as "you".

Keep pages readable as plain Markdown, because agents read the files and not the site.

## Publish

`.github/workflows/docs.yml` builds the site after each push to `main` and publishes it to [GitHub Pages](https://cgund98.github.io/minke/). It publishes nothing when `make lint-docs` fails. The repository's settings have to name **GitHub Actions** as the source, under **Pages**.

## Fix a failing check

`make lint-docs` runs in `make lint` and CI. It builds the site with [Zensical](https://zensical.org) and fails when:

- a link names a page or heading that does not exist, or a picture that does not
- a page is outside the four modules, or missing from `nav`. The roadmap may be both
- a reference page is not directly in a [group](#the-groups-of-the-reference)
- a reference page has no Verification section
- a page outside the roadmap marks something as *planned* in brackets, or has a planned status
- a page names a `make` target that does not exist
- a page names a repository path that does not exist

It cannot tell whether a sentence is true, and it does not run the tutorials. Those are on whoever changes the code.
