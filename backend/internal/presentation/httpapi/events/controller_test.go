package events

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielgtaylor/huma/v2/sse"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apiv1 "github.com/cgund98/minke/backend/api/v1/events"
	"github.com/cgund98/minke/backend/internal/domain/events"
	"github.com/cgund98/minke/backend/internal/domain/health"
)

func TestStreamSendsEventsAndKeepsQuietStreamsOpen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		bus := events.NewBus()
		subscription := bus.Subscribe()
		defer subscription.Close()
		ctx, cancel := context.WithCancel(context.WithValue(t.Context(), subscriptionKey{}, subscription))
		sent := make(chan sse.Message, 10)
		ended := make(chan struct{})
		go func() {
			defer close(ended)
			NewController(bus).Stream(ctx, nil, func(message sse.Message) error {
				sent <- message
				return nil
			})
		}()

		event := health.NewChecked("1.2.3")
		bus.Publish(events.Event{Type: "without a public type"})
		bus.Publish(event)
		require.Equal(t, sse.Message{IDString: event.ID, Data: apiv1.Envelope[apiv1.HealthChecked]{
			SpecVersion: "1.0",
			ID:          event.ID,
			Source:      "minke/health",
			Type:        health.TypeChecked,
			Subject:     "api",
			Time:        event.Time,
			Data:        apiv1.HealthChecked{Version: "1.2.3"},
		}}, <-sent)

		// The clock is the test's own, so waiting for the comment takes no time.
		start := time.Now()
		assert.Equal(t, sse.Message{Comment: "keep-alive"}, <-sent)
		assert.Equal(t, keepAliveInterval, time.Since(start))

		cancel()
		<-ended
	})
}
