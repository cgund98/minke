package chat

import (
	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/events"
)

// TypeChanged is the type of the event that carries ChangedPayload.
const TypeChanged = "minke.chat.v1.changed"

// ChangedPayload says that rows of a chat have changed.
type ChangedPayload struct {
	SessionID string
	Change    agent.ListChange[agent.ChatRow]
}

// NewChanged returns the event for a change of a chat.
func NewChanged(sessionID string, change agent.ListChange[agent.ChatRow]) events.Event {
	return events.New(events.NewParams{
		Source: "minke/chat", Type: TypeChanged, Subject: sessionID,
		Data: ChangedPayload{SessionID: sessionID, Change: change},
	})
}

// EventPublisher puts the changes of every session's chat on the bus, whether or
// not a window shows it. It is the agent.ChatPublisher.
type EventPublisher struct{ bus *events.Bus }

var _ agent.ChatPublisher = EventPublisher{}

// NewEventPublisher returns an EventPublisher.
func NewEventPublisher(bus *events.Bus) EventPublisher { return EventPublisher{bus: bus} }

// PublishChatChange never waits.
func (p EventPublisher) PublishChatChange(sessionID string, change agent.ListChange[agent.ChatRow]) {
	p.bus.Publish(NewChanged(sessionID, change))
}
