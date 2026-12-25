# Events

How the API tells its clients that something happened. [Architecture](../../concepts/architecture.md#events) explains why it works this way. The route and the shape of each event are in `openapi/openapi.json`.

## The stream

`GET /api/v1/events/stream` sends every event to every client, as server-sent events. One frame looks like this:

```text
id: <the event's id>
event: <the event's type>
data: <the whole event as JSON>
```

- The JSON is a [CloudEvents 1.0](https://cloudevents.io) envelope. Its `id` and `type` repeat the lines above it, and `data` depends on the type.
- Once a client has the response headers, it gets everything published from then on.
- Nothing is replayed. After a reconnect, `Last-Event-ID` has no effect, and a client has to read the current state again.
- The stream begins with a comment, because a proxy may hold back the headers until something follows. A quiet stream sends another every 15 seconds.
- The stream ends when the API stops.

The browser's `EventSource` cannot send the [token](local-api.md#who-may-call-it). A page has to read the stream with `fetch`, except in [development mode](local-api.md#development-mode).

## Event types

| Type | Source | Subject | Published |
| --- | --- | --- | --- |
| `minke.health.v1.checked` | `minke/health` | `api` | At every `GET /api/v1/health` |
| `minke.overview.v1.changed` | `minke/agent` | `sessions` | When the state of any session changes, or an issue of the whole app |
| `minke.chat.v1.changed` | `minke/chat` | The session's ID | When a session's [chat](../agents/agent-runner.md#the-chat) changes, whether or not a window shows it |
| `minke.worktree.v1.changed` | `minke/worktree` | The session's ID | When the [condition](../projects/worktrees.md#conditions) of a worktree or the summary of its [branch](../projects/branches.md) changes |
| `minke.sandbox.v1.changed` | `minke/sandbox` | The session's ID | When the state of a session's [sandbox](../sandboxes/sandbox.md) changes. Several changes in quick succession become one, with the last state |
| `minke.code_review.v1.changed` | `minke/codereview` | The session's ID | When the summary of its [code review](../projects/code-reviews.md) changes, or there is none any more |
| `minke.deletion.v1.changed` | `minke/session` | The session's ID | When the state of a session's [deletion](../projects/projects.md#deletion) changes. Without `deletion` after a cancel. When the session is gone, the overview says so |
| `minke.events.v1.missed` | `minke/events` | `stream` | To one client that read too slowly, before the events that are left |

The UI reads the stream in `frontend/src/state/live-workspace.svelte.ts`, on one connection for all sessions.

## Keep a list up to date

The chat and the overview are lists with a `listId` and a `revision`. Their events carry only the rows that changed, with the `previousRevision` they build on.

1. Open the stream first, then get the list. The other way around, a change in between is lost.
2. Ignore an event whose `revision` is not newer than yours.
3. When `previousRevision` is yours, apply the event: replace or add its `rows`, and delete the keys in `removed`.
4. Otherwise, or when `listId` is another, get the list again. A list gets a new ID when the API restarts, or when a chat was not used for a while.
5. After `minke.events.v1.missed` or a reconnect, get everything again that is on the screen.

## The bus

`events.Bus`, in `backend/internal/domain/events/`, connects publishers to streams inside the process. Each subscriber has a queue of 1024 events. When it is full, that subscriber loses its oldest event and is told so; publishers and other subscribers do not wait or notice.

## Add an event

1. In its own domain, such as `backend/internal/domain/health/events.go`, add its type name, its data, and a constructor around `events.New`. The data's type ends in `Payload`, here and in its public form, such as `CheckedPayload` and `HealthCheckedPayload`. The `events` package holds no specific event.
2. In `backend/api/v1/events/`, add the public form of the data, in a file per area such as `health.go`. Types that a route also returns stay with that route's area, such as `backend/api/v1/chat/`.
3. In `backend/internal/presentation/httpapi/events/controller.go`, add it to `eventTypes` and `toMessage`. An event missing from `toMessage` is logged as an error and not sent.
4. Publish it on the bus that `backend/internal/bootstrap/app.go` creates.
5. Add it to the table above, and run `make generate`.

## Verification

- `backend/internal/domain/health/events_test.go` covers what the health event says.
- `backend/internal/domain/events/bus_test.go` covers delivery, full queues, and closing.
- `backend/internal/presentation/httpapi/events/controller_test.go` covers the envelope, the comments, and a client that has missed events.
- `backend/internal/domain/agent/overview_service_test.go` covers that each change follows the one before, for every session.
- `backend/tests/api/chat_test.go` keeps a chat up to date as described above. `live-list.test.ts` and `live-workspace.test.ts` in `frontend/src/state/` cover the same in the UI, with changes that come during a load, are missed, or follow a lost connection.
- `backend/internal/domain/sandbox/details_test.go` covers that a change of a sandbox is published.
- `backend/tests/api/events_test.go` covers the real stream: two clients, the token, and stopping while one is open.
- Not covered: a client that stays connected but stops reading.
