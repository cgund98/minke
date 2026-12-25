package session

import "github.com/cgund98/minke/backend/internal/domain/events"

// TypeDeletionChanged is the type of an event that carries DeletionChangedPayload.
const TypeDeletionChanged = "minke.deletion.v1.changed"

// DeletionChangedPayload says that a session's deletion is not what it was.
type DeletionChangedPayload struct {
	Deletion *Deletion // Nil once it was canceled.
}

// NewDeletionChanged returns the event for a session.
func NewDeletionChanged(sessionID string, deletion *Deletion) events.Event {
	return events.New(events.NewParams{
		Source: "minke/session", Type: TypeDeletionChanged, Subject: sessionID, Data: DeletionChangedPayload{Deletion: deletion},
	})
}
