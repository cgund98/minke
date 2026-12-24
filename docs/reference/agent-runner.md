# Agent runner

How Minke runs an agent CLI for each session, and what it does with messages, approvals, and failures. [Architecture](../concepts/architecture.md#agents) explains why. The routes and types are in `openapi/openapi.json`, under Chat.

The only CLI so far is Claude Code. The chat in the UI is built on this.

## Services

| Service in `backend/internal/domain/` | Does |
| --- | --- |
| `chat.Service` | What a person does in a chat: read it, search, send, withdraw, release, stop, answer, choose a model |
| `agent.SupervisorService` | Runs the agents: finds or starts a session's `Supervisor`, adds and removes sessions, and stops every agent when Minke closes |
| `agent.OverviewService` | What concerns all sessions: the list of them, and problems of the whole app |

`chat.Service` stores what people ask for, then tells the session's `Supervisor` through `SupervisorService.Do`. `agent` knows nothing of `chat`. The Supervisors report to `OverviewService`, and each change of a chat to a `ChatPublisher`: `chat.EventPublisher` makes the event of it. The services only say what happens in which order. The rules are functions that get what they need as arguments: `messages.go` and `conversation_reading.go` in `chat/`, and `outbox.go`, `requests.go`, `conversation_reading.go`, `chat_items.go`, `chat_rows.go`, `stored_session.go`, and `decide.go` in `agent/`.

The sessions themselves, each with its [project](projects.md) and sandbox, belong to `backend/internal/domain/session/`.

## One loop per session

`SupervisorService` has a `Supervisor` for each session that is in use. Its loop holds what people asked for and what is known to be true, and after every change `DecideNextAction` compares the two and names one action. That function has no side effects, so the order of the rules is tested as a table.

A session's agent starts with its first message, not before. The Supervisor starts the [sandbox](sandbox.md), then the CLI, then sends. An agent with nothing to do for 10 minutes is stopped, and the next message resumes its conversation.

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

## Problems and holds

A hold keeps waiting messages from being sent. Sending a message, or `POST .../messages/release`, ends it.

| Hold | Set when |
| --- | --- |
| `stopped` | The person stopped the turn |
| `turn_failed` | A turn failed or was cut off |
| `start_failed` | The sandbox runs, but the agent did not start in it. Often the CLI [was not found](#claude-code) |
| `sandbox_stopped` | The sandbox stopped, whoever stopped it |
| `setup_failed` | The sandbox did not come up |
| `minke_quit` | Minke ended while a turn ran or a message waited. No agent starts unasked at the next start |
| `open_elsewhere` | Another program writes to the same conversation |

A usage limit, a missing sign-in, and a lost connection concern every session. They are one issue in the overview, which holds all messages until it is solved or someone asks to go on. `POST /api/v1/issues/{issueId}/retry` also continues the turns that the issue has cut. A usage limit ends by itself at its reset time, and then only messages that wait go out.

After a cut turn, `POST .../turn/continue` asks the agent to go on.

## Approvals

In a [container](sandbox.md), an agent uses its tools without asking: the container is what [protects the computer](../concepts/security.md#what-an-agent-can-do). Only its questions to the person still wait for an answer, and what the CLI itself always asks about.

On this computer, the CLI asks Minke before a tool runs. The first answer counts, whichever window it came from.

`allow_session` allows the same call again in this session: the same tool with exactly the same input. A command with one more space is another call. Only the description and the timeout of a shell command may differ, because Claude words them anew each time. It is kept in the database until the session is deleted.

## The chat

The CLI's transcript is the record of a conversation; Minke stores no copy. The chat joins two sources: the entries of the transcript, and what the running agent has said since.

- `GET .../chat` without `before` returns the newest page and a head, which holds the status, the open requests, and what waits. With `before`, it returns an older page.
- `GET /api/v1/overview` returns the state of all sessions.
- [Events](events.md#keep-a-list-up-to-date) tell what changes in either.

## Claude Code

`backend/internal/adapters/claude/` runs `claude -p` with stream-JSON in both directions, and reads its transcripts. Permission mode is `bypassPermissions` in a container, and `manual` on this computer. A question outside every chat, such as for a [commit message](branches.md#messages-by-claude), gets a CLI of its own that ends with the answer.

- The command is `claude` on the `PATH`, unless `--claude-command` or `MINKE_CLAUDE_COMMAND` names another. A packaged app started from Finder has a short `PATH`, and may not find it.
- It uses the user's own configuration folder and sign-in.
- It was tried with version 2.1.355.

## Shutdown

Stopping the API stops its agents: it interrupts each one, closes its input, waits up to 1.5 seconds, then ends the process and everything it started. Whatever else Minke was waiting for from the agent is given up. The agents get 3 of the 5 seconds that the API takes to stop, and their sandboxes the rest. After `kill -9`, the next start ends what is left before it opens the session.

## Verification

- `backend/internal/domain/agent/decide_test.go` covers the rules. `outbox_test.go`, `conversation_reading_test.go`, `chat_items_test.go`, and `chat_rows_test.go` beside it cover the other functions.
- `supervisor_service_test.go` and `overview_service_test.go` there, and `backend/internal/domain/chat/service_test.go`, cover whole flows, among them the agent's death at every step. They share the scripted agent in `backend/internal/domain/agent/agenttest/`.
- `backend/internal/adapters/claude/` has tests for the protocol, the transcripts, and the end of the process, with a scripted CLI.
- `backend/tests/api/chat_test.go` covers the real API with a scripted CLI: chat, approval, stop, a crash of the CLI, shutdown, a restart, and `kill -9`.
- `frontend/e2e/` covers the chat on screen, with a fake agent in place of the Claude adapter.
- Not automated: the real CLI, and the UI together with the Claude adapter. Not verified at all: what it sends at a real usage limit, and so the time at which one ends.
