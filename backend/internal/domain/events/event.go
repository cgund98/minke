// Package events tells the rest of the app that something happened. The events
// follow CloudEvents 1.0, and travel on an in-process Bus. Each domain defines its
// own events; this package knows none of them.
package events

import (
	"crypto/rand"
	"time"
)

// Event is one thing that happened. Subscribers share it, so nobody may change
// it after it is published.
type Event struct {
	// ID is unique to this event.
	ID string
	// Source is the part of Minke that published it, such as "minke/health".
	Source string
	// Type says what happened, and which Go type Data has.
	Type string
	// Subject is what it happened to.
	Subject string
	// Time is when it happened, in UTC.
	Time time.Time
	// Data holds the details, as a value and not a pointer.
	Data any
}

// NewParams is what the publisher decides about an event. The fields mean the
// same as in Event.
type NewParams struct {
	Source  string
	Type    string
	Subject string
	Data    any
}

// New returns an event that happens now, with an ID of its own. Each domain wraps
// it in a constructor per event.
func New(params NewParams) Event {
	return Event{
		ID:      rand.Text(),
		Source:  params.Source,
		Type:    params.Type,
		Subject: params.Subject,
		Time:    time.Now().UTC(),
		Data:    params.Data,
	}
}
