// Package health holds what the API says about its own health.
package health

import "github.com/cgund98/minke/backend/internal/domain/events"

// TypeChecked is the type of an event that carries CheckedPayload.
const TypeChecked = "minke.health.v1.checked"

// CheckedPayload says that someone asked the API whether it is running.
type CheckedPayload struct {
	Version string
}

// NewChecked returns the event for a health check answered by version.
func NewChecked(version string) events.Event {
	return events.New(events.NewParams{
		Source:  "minke/health",
		Type:    TypeChecked,
		Subject: "api",
		Data:    CheckedPayload{Version: version},
	})
}
