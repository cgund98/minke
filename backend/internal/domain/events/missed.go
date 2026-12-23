package events

// TypeMissed is the type of an event that carries MissedPayload.
const TypeMissed = "minke.events.v1.missed"

// MissedPayload tells one subscriber that events were dropped, because it read too
// slowly. It is never published on a Bus.
type MissedPayload struct{}

// NewMissed returns the event for a subscriber that has missed others.
func NewMissed() Event {
	return New(NewParams{Source: "minke/events", Type: TypeMissed, Subject: "stream", Data: MissedPayload{}})
}
