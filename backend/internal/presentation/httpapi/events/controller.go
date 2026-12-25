// Package events serves the event stream.
package events

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/sse"

	chatv1 "github.com/cgund98/minke/backend/api/v1/chat"
	apiv1 "github.com/cgund98/minke/backend/api/v1/events"
	"github.com/cgund98/minke/backend/internal/domain/agent"
	domainchat "github.com/cgund98/minke/backend/internal/domain/chat"
	"github.com/cgund98/minke/backend/internal/domain/codereview"
	"github.com/cgund98/minke/backend/internal/domain/events"
	"github.com/cgund98/minke/backend/internal/domain/health"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
	"github.com/cgund98/minke/backend/internal/domain/session"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
	"github.com/cgund98/minke/backend/internal/observability"
	"github.com/cgund98/minke/backend/internal/presentation/httpapi/chat"
	"github.com/cgund98/minke/backend/internal/presentation/httpapi/sessions"
)

// keepAliveInterval is how often a quiet stream sends a comment. Writing is also
// how the API notices a client that stopped reading.
const keepAliveInterval = 15 * time.Second

// eventTypes maps the name of each server-sent event to what it carries. A new
// event needs an entry here and a case in toMessage.
var eventTypes = map[string]any{
	health.TypeChecked:          apiv1.Envelope[apiv1.HealthCheckedPayload]{},
	domainchat.TypeChanged:      apiv1.Envelope[chatv1.ChatChangedPayload]{},
	agent.TypeOverviewChanged:   apiv1.Envelope[chatv1.OverviewChangedPayload]{},
	worktree.TypeChanged:        apiv1.Envelope[apiv1.WorktreeChangedPayload]{},
	sandbox.TypeChanged:         apiv1.Envelope[apiv1.SandboxChangedPayload]{},
	codereview.TypeChanged:      apiv1.Envelope[apiv1.CodeReviewChangedPayload]{},
	session.TypeDeletionChanged: apiv1.Envelope[apiv1.DeletionChangedPayload]{},
	events.TypeMissed:           apiv1.Envelope[apiv1.EventsMissedPayload]{},
}

type subscriptionKey struct{}

// Controller streams what is published on a bus.
type Controller struct {
	bus *events.Bus
}

// NewController returns a Controller that streams from bus.
func NewController(bus *events.Bus) *Controller {
	return &Controller{bus: bus}
}

// RegisterRoutes registers the event stream.
func (c *Controller) RegisterRoutes(api huma.API) {
	sse.Register(api, huma.Operation{
		OperationID: "stream-events",
		Method:      http.MethodGet,
		Path:        "/api/v1/events/stream",
		Summary:     "Follow everything that happens, as server-sent events",
		Tags:        []string{"Events"},
		Middlewares: huma.Middlewares{c.subscribe},
	}, eventTypes, c.Stream)
}

// subscribe runs before the handler because sse sends the response headers
// first. A client that has seen them must not miss an event.
func (c *Controller) subscribe(ctx huma.Context, next func(huma.Context)) {
	subscription := c.bus.Subscribe()
	defer subscription.Close()
	ctx.SetHeader("Cache-Control", "no-cache")
	next(huma.WithValue(ctx, subscriptionKey{}, subscription))
}

// Stream handles GET /api/v1/events/stream. It ends when the client leaves or
// the API stops.
func (c *Controller) Stream(ctx context.Context, _ *struct{}, send sse.Sender) {
	subscription := ctx.Value(subscriptionKey{}).(*events.Subscription)
	// A proxy, such as Vite's, may keep the headers back until there is a body.
	if send.Comment("open") != nil {
		return
	}
	keepAlive := time.NewTicker(keepAliveInterval)
	defer keepAlive.Stop()
	for {
		var err error
		select {
		case <-ctx.Done():
			return
		case event := <-subscription.Events():
			if subscription.Missed() {
				if message, _ := toMessage(events.NewMissed()); send(message) != nil {
					return
				}
			}
			message, ok := toMessage(event)
			if !ok {
				observability.LoggerFromContext(ctx).ErrorContext(ctx, "event has no public type", "type", event.Type)
				continue
			}
			err = send(message)
		case <-keepAlive.C:
			err = send.Comment("keep-alive")
		}
		if err != nil {
			return // The client is gone.
		}
	}
}

// toMessage returns the public form of an event, or false when it has none.
func toMessage(event events.Event) (sse.Message, bool) {
	switch data := event.Data.(type) {
	case health.CheckedPayload:
		return envelope(event, apiv1.HealthCheckedPayload{Version: data.Version}), true
	case domainchat.ChangedPayload:
		return envelope(event, chat.ToChatChangedPayload(data)), true
	case agent.OverviewChangedPayload:
		return envelope(event, chat.ToOverviewChangedPayload(data)), true
	case worktree.ChangedPayload:
		return envelope(event, apiv1.WorktreeChangedPayload(sessions.ToWorktreeStatus(data.Overview))), true
	case sandbox.ChangedPayload:
		return envelope(event, apiv1.SandboxChangedPayload(sessions.ToSandboxState(data.Status))), true
	case codereview.ChangedPayload:
		return envelope(event, apiv1.CodeReviewChangedPayload{CodeReview: sessions.ToCodeReviewSummary(data.Summary)}), true
	case session.DeletionChangedPayload:
		return envelope(event, apiv1.DeletionChangedPayload{Deletion: sessions.ToDeletion(data.Deletion)}), true
	case events.MissedPayload:
		return envelope(event, apiv1.EventsMissedPayload{}), true
	default:
		return sse.Message{}, false
	}
}

func envelope[T any](event events.Event, data T) sse.Message {
	return sse.Message{IDString: event.ID, Data: apiv1.Envelope[T]{
		SpecVersion: "1.0",
		ID:          event.ID,
		Source:      event.Source,
		Type:        event.Type,
		Subject:     event.Subject,
		Time:        event.Time,
		Data:        data,
	}}
}
