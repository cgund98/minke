# Agent runner

How Minke runs an agent CLI for each session, and what it does with messages, approvals, and failures. [Architecture](../../concepts/architecture.md#agents) explains why. The routes and types are in `openapi/openapi.json`, under Chat.

The only CLI so far is Claude Code. The chat in the UI is built on this.

## Services

| Service in `backend/internal/domain/` | Does |
| --- | --- |
| `chat.Service` | What a person does in a chat: read it, search, send, withdraw, release, stop, answer, choose a model |
| `agent.SupervisorService` | Runs the agents: finds or starts a session's `Supervisor`, adds and removes sessions, and stops every agent when Minke closes |
| `agent.OverviewService` | What concerns all sessions: the list of them, and problems of the whole app |

`chat.Service` stores what people ask for, then tells the session's `Supervisor` through `SupervisorService.Do`. `agent` knows nothing of `chat`. The Supervisors report to `OverviewService`, and each change of a chat to a `ChatPublisher`: `chat.EventPublisher` makes the event of it. The services only say what happens in which order. The rules are functions that get what they need as arguments: `messages.go` and `conversation_reading.go` in `chat/`, and `outbox.go`, `requests.go`, `conversation_reading.go`, `chat_items.go`, `chat_rows.go`, `stored_session.go`, and `decide.go` in `agent/`.

The sessions themselves, each with its [project](../projects/projects.md) and sandbox, belong to `backend/internal/domain/session/`.

## One loop per session

`SupervisorService` has a `Supervisor` for each session that is in use. Its loop holds what people asked for and what is known to be true, and after every change `DecideNextAction` compares the two and names one action. That function has no side effects, so the order of the rules is tested as a table.

A session's agent starts with its first message, not before. The Supervisor starts the [sandbox](../sandboxes/sandbox.md), then the CLI, then sends. An agent with nothing to do for 10 minutes is stopped, and the next message resumes its conversation.

## Messages

| Step | What happens |
| --- | --- |
| Accepted | The message is in the database before the route answers 202. The client makes the ID, a UUID, so sending again changes nothing |
| Sent | It goes to the CLI, one at a time. When a turn runs, it is interrupted first |
| Delivered | It appears in the CLI's transcript, with our ID. Only then does it leave the database |

After a crash the transcript decides whether a message was delivered, so it is neither lost nor sent twice.

A message that does not appear within 10 seconds, while no turn runs, may still be in the CLI's input. So the agent is stopped first, and the transcript is read again. Only if the message is not there either is it marked as failed.

| Limit | Value |
| --- | --- |
| Message size | 1 MiB |
| Waiting messages in a session | 50 |

A message can also have [attachments](attachments.md), whose content does not count, and one [skill](skills.md), which goes first as `/name` and the words after it. A message may hold nothing but a skill.

## Models

`GET /api/v1/models` lists what a session can choose, before any agent has run. The list is written down in `backend/internal/adapters/claude/models.go`, so a new model needs a change there. Each entry names one version. An alias such as `opus` would be another model in a sandbox with an older Claude Code.

The newest model of each kind comes first. Those marked `older` are under **More models** in the menu. They are listed as long as Anthropic calls them [active](https://platform.claude.com/docs/en/about-claude/model-deprecations), so one with a retirement date has to go. Models that only some customers have are left out.

Not every model knows every effort. When a person changes to one that does not know the chosen effort, the effort goes back to **Default**, which is the model's own. People can also choose that.

"Default model" sends no model, and leaves it to Claude Code's own settings.

## Context usage

The head of a chat has `contextUsage`: how many tokens the model has room for, and what uses them. The UI shows it as a ring beside the model.

- The Supervisor asks the running agent after each turn, and during a turn at most every 5 seconds. Claude Code answers in the middle of a turn too, and it does not become part of the conversation.
- It asks for a summary, which Claude Code estimates by itself. The full answer would have the API count every category. Once the model has answered, the total is the same, and a single category can differ by about a tenth. Before that, such as right after an agent has resumed a conversation, the messages can be well off for a few seconds.
- A change of model reaches the agent just before the next message, and it is asked again then. Until that, the ring shows the limit of the model before.
- The last answer is in the database. So it is there while no agent runs, and no agent starts for it. Until a session's first turn, there is none. A new conversation forgets it, and one that cannot be read counts as not known.
- When an agent does not answer within 5 seconds, it is asked again 5 seconds later, and after three failures in a row not before the next turn. Nothing waits for it, and the last answer stays.
- `backend/internal/adapters/claude/context_usage.go` joins Claude Code's categories: "Tools" are its own, those of MCP servers, and the instructions of those servers. A category that Minke does not know, such as "Skills", keeps its name, and is left out while it is empty. Tools that Claude Code has not loaded do not count.
- What is free includes what Claude Code reserves for shortening the conversation, which begins before the ring is full.

## Problems and holds

A hold keeps waiting messages from being sent. Sending a message, or `POST .../messages/release`, ends it.

| Hold | Set when |
| --- | --- |
| `stopped` | The person stopped the turn |
| `turn_failed` | A turn failed or was cut off |
| `start_failed` | The sandbox runs, but the agent did not start in it. Often the CLI [was not found](#claude-code) |
| `sandbox_stopped` | The sandbox stopped, whoever stopped it. It also ends when a person starts the sandbox and no message waits |
| `setup_failed` | The sandbox did not come up |
| `minke_quit` | Minke ended while a turn ran or a message waited. No agent starts unasked at the next start |
| `open_elsewhere` | Another program writes to the same conversation |

A usage limit, a missing sign-in, and a lost connection concern every session. They are one issue in the overview, which holds all messages until it is solved or someone asks to go on. `POST /api/v1/issues/{issueId}/retry` also continues the turns that the issue has cut. A usage limit ends by itself at its reset time, and then only messages that wait go out.

After a cut turn, `POST .../turn/continue` asks the agent to go on.

## Approvals

In a [container](../sandboxes/sandbox.md), an agent uses its tools without asking: the container is what [protects the computer](../../concepts/security.md#what-an-agent-can-do). Only its questions to the person still wait for an answer, and what the CLI itself always asks about.

On this computer, the CLI asks Minke before a tool runs, unless its own rules or the user's settings allow it. The first answer counts, whichever window it came from.

**Every shell command is asked about there,** whatever else allows it. Minke starts the CLI with `--settings`, which hold an `ask` rule for `Bash`, `Monitor`, and `PowerShell`, and turn `sandbox.autoAllowBashIfSandboxed` off. Claude Code looks at rules to deny first, then to ask, then to allow. So neither the user's or the project's `allow` rules, nor a hook that answers "allow", nor Claude's list of harmless commands skips the question.

- That also goes for subagents. Rules that deny still count.
- **A skill that runs commands inside its text,** as ``!`git status` ``, fails on this computer, with an error that names the command. There is no moment at which Claude Code could ask.
- Not asked about: hooks and MCP servers of the user or the project, a program that their settings name for signing in (`apiKeyHelper`), what an approved command starts, and edits that the user's own rules allow.

`allow_session` allows the same call again in this session: the same tool with exactly the same input. A command with one more space is another call. Only the description and the timeout of a shell command may differ, because Claude words them anew each time. It is kept in the database until the session is deleted.

## The chat

The CLI's transcript is the record of a conversation; Minke stores no copy. The chat joins two sources: the entries of the transcript, and what the running agent has said since.

- `GET .../chat` without `before` returns the newest page and a head, which holds the status, the open requests, and what waits. With `before`, it returns an older page.
- `GET /api/v1/overview` returns the state of all sessions.
- [Events](../api/events.md#keep-a-list-up-to-date) tell what changes in either.

### Tool calls

A row of the chat has the facts of a call that fit on a line, and only the start of a long output. The rest is read from the transcript when someone looks at the call:

| Route under `/api/v1/sessions/{sessionId}` | Returns |
| --- | --- |
| `GET /chat/{key}` | The row with its whole input and output, and the patch, the lines, or the picture that the call was about. `inside` is the key of the subagent's call, for a call that a subagent made |
| `GET /chat/{key}/calls` | What the subagent of that call has done so far, and what it has said since |
| `GET /calls?text=` | The keys of all calls whose whole input or output has that text, whatever its case |

- A row is sent as soon as the CLI says what happened, which can be before the CLI has saved it. The UI asks again for a few seconds, and until then shows what the row has.
- The CLI does not send the output of a command that still runs. It shows when the command ends.
- The CLI gives the exit code only of a command that failed.
- No events tell what a subagent does. The UI asks every 2 seconds while Activity shows and a subagent works.
- The call of a subagent in the background ends as soon as it has started, and its result says only that. Nothing says when the subagent ends, so the UI asks as long as Claude works or waits for an answer. Its answer is what it has said last.
- The calls of a subagent that another subagent started are not read.

## Claude Code

`backend/internal/adapters/claude/` runs `claude -p` with stream-JSON in both directions, and reads its transcripts. Permission mode is `bypassPermissions` in a container, and `manual` on this computer. A question outside every chat, such as for a [commit message](../projects/branches.md#messages-by-claude), gets a CLI of its own that ends with the answer.

- On this computer, the command is the user's [path of Claude Code](../sandboxes/sandbox-config.md#the-path-of-claude-code), or else what `--claude-command` or `MINKE_CLAUDE_COMMAND` names, or else `claude` on the `PATH`. In a container or VM, it is the one in the image.
- It uses the user's own configuration folder and sign-in.
- It starts with `CLAUDE_CODE_DISABLE_BACKGROUND_TASKS=1`, so Claude runs nothing on after a turn. A turn that begins without a message, when a background task ends, would reach a conversation that is also open elsewhere.
- It keeps the transcript of a subagent beside the conversation's, in `<conversation>/subagents/`, with a file that names the call that started it.
- It was tried with version 2.1.357.
- `--append-system-prompt` tells Claude that it is not in a terminal, and how to [show a picture](../projects/files.md#pictures). In the [project folder](../projects/projects.md#in-the-project-folder), it says instead that this is the user's own checkout, and to leave no files there unasked. It is the only thing that Minke adds to the CLI's own instructions.

## Shutdown

The window [asks first](../api/local-api.md#quitting). Stopping the API stops its agents: it interrupts each one, closes its input, waits up to 1.5 seconds, then ends the process and everything it started. Whatever else Minke was waiting for from the agent is given up. The agents get 3 of the 5 seconds that the API takes to stop, and their sandboxes the rest. After `kill -9`, the next start ends what is left before it opens the session.

## Verification

- `backend/internal/domain/agent/decide_test.go` covers the rules. `outbox_test.go`, `conversation_reading_test.go`, `chat_items_test.go`, and `chat_rows_test.go` beside it cover the other functions.
- `supervisor_service_test.go`, `context_usage_test.go`, and `overview_service_test.go` there, and `backend/internal/domain/chat/service_test.go`, cover whole flows, among them the agent's death at every step. They share the scripted agent in `backend/internal/domain/agent/agenttest/`.
- `backend/internal/adapters/claude/` has tests for the protocol, the transcripts, and the end of the process, with a scripted CLI.
- `backend/tests/api/chat_test.go` covers the real API with a scripted CLI: chat, approval, stop, a crash of the CLI, shutdown, a restart, and `kill -9`.
- `frontend/e2e/` covers the chat on screen, with a fake agent in place of the Claude adapter.
- `frontend/src/state/calls.test.ts` and `activity.svelte.test.ts` cover the words for calls, stepping, finding, and following a subagent. `frontend/e2e/activity.spec.ts` covers them with the real API.
- `running_test.go` in the Claude adapter covers that the rule about commands is passed on. **That Claude Code obeys it is a check by hand,** done with version 2.1.332. Repeat it with each version that Minke is tried with.
- Not automated: the real CLI, and the UI together with the Claude adapter. Not verified at all: the counts of files and lines that a search found, which no transcript at hand had, what it sends at a real usage limit, and so the time at which one ends.
