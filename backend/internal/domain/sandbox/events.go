package sandbox

import (
	"context"

	"github.com/cgund98/minke/backend/internal/domain/events"
)

// TypeChanged is the type of an event that carries ChangedPayload.
const TypeChanged = "minke.sandbox.v1.changed"

// ChangedPayload is what is now true about a session's sandbox.
type ChangedPayload struct{ Status Status }

// NewChanged returns the event for a sandbox whose status is now this.
func NewChanged(status Status) events.Event {
	return events.New(events.NewParams{
		Source: "minke/sandbox", Type: TypeChanged, Subject: status.SessionID,
		Data: ChangedPayload{Status: status},
	})
}

// publish tells the bus what has changed, until ctx ends. Several changes at once become
// one event, with the last state.
func (s *Service) publish(ctx context.Context, changes *ChangeSubscription) {
	defer changes.Close()
	for {
		select {
		case <-ctx.Done():
			return
		case <-changes.Wake():
			for _, id := range changes.Take() {
				if status, err := s.Status(id); err == nil { // Or it was deleted.
					s.bus.Publish(NewChanged(status))
				}
			}
		}
	}
}
