# Events

How the API tells its clients that something happened. [Architecture](../concepts/architecture.md#events) explains why it works this way. The route and the shape of each event are in `openapi/openapi.json`.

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
- A quiet stream sends a comment every 15 seconds.
- The stream ends when the API stops.

The browser's `EventSource` cannot send the [token](local-api.md#who-may-call-it). A page has to read the stream with `fetch`, except in [development mode](local-api.md#development-mode).

## Event types

| Type | Source | Subject | Published |
| --- | --- | --- | --- |
| `minke.health.v1.checked` | `minke/health` | `api` | At every `GET /api/v1/health` |

The UI does not listen to the stream yet.

## The bus

`events.Bus`, in `backend/internal/domain/events/`, connects publishers to streams inside the process. Each subscriber has a queue of 1024 events. When it is full, that subscriber loses its oldest event; publishers and other subscribers do not wait or notice.

## Add an event

1. In its own domain, such as `backend/internal/domain/health/events.go`, add its type name, its data, and a constructor around `events.New`. The `events` package holds no specific event.
2. In `backend/api/v1/events/`, add the public form of the data, in a file per area such as `health.go`.
3. In `backend/internal/presentation/httpapi/events/controller.go`, add it to `eventTypes` and `toMessage`. An event missing from `toMessage` is logged as an error and not sent.
4. Publish it on the bus that `backend/internal/bootstrap/bootstrap.go` creates.
5. Add it to the table above, and run `make generate`.

## Verification

- `backend/internal/domain/health/events_test.go` covers what the health event says.
- `backend/internal/domain/events/bus_test.go` covers delivery, full queues, and closing.
- `backend/internal/presentation/httpapi/events/controller_test.go` covers the envelope and the comments.
- `backend/tests/api/events_test.go` covers the real stream: two clients, the token, and stopping while one is open.
- Not covered: a client that stays connected but stops reading.
