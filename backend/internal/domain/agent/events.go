package agent

import "github.com/cgund98/minke/backend/internal/domain/events"

// TypeOverviewChanged is the type of the event that carries OverviewChangedPayload.
const TypeOverviewChanged = "minke.overview.v1.changed"

// OverviewChangedPayload says that rows of the list of all sessions have changed.
type OverviewChangedPayload struct{ Change ListChange[OverviewRow] }

// NewOverviewChanged returns the event for a change of the overview.
func NewOverviewChanged(change ListChange[OverviewRow]) events.Event {
	return events.New(events.NewParams{
		Source: "minke/agent", Type: TypeOverviewChanged, Subject: "sessions", Data: OverviewChangedPayload{Change: change},
	})
}
