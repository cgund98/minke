package codereview

import "github.com/cgund98/minke/backend/internal/domain/events"

// TypeChanged is the type of an event that carries ChangedPayload.
const TypeChanged = "minke.code_review.v1.changed"

// ChangedPayload says that a session's code review is not what it was.
type ChangedPayload struct {
	Summary *Summary // Nil when there is none.
}

// NewChanged returns the event for a session.
func NewChanged(sessionID string, summary *Summary) events.Event {
	return events.New(events.NewParams{
		Source: "minke/codereview", Type: TypeChanged, Subject: sessionID, Data: ChangedPayload{Summary: summary},
	})
}
