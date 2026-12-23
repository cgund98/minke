package agent

// restoreRequested returns what people had asked for when Minke last ran.
func restoreRequested(stored StoredSession) RequestedState {
	requested := RequestedState{Hold: stored.HoldReason, Outbox: stored.Outbox, Model: stored.ModelAndEffort}
	if len(stored.Outbox) > 0 && stored.HoldReason == HoldNone {
		// They were written before Minke ended. No agent starts unasked.
		requested.Hold = HoldMinkeQuit
	}
	return requested
}

// restoreObserved returns what is known before anything was looked at.
func restoreObserved(stored StoredSession) ObservedState {
	return ObservedState{
		StoredHold: stored.HoldReason, RunIDStored: stored.RunID != "", LeftoversPossible: stored.RunID != "",
		AgentsDied: map[MessageID]int{}, Released: map[MessageID]bool{},
	}
}

// summarizeStored says what a Supervisor would, without starting one for every
// session.
func summarizeStored(id string, stored StoredSession) SessionSummary {
	requested := restoreRequested(stored)
	return SessionSummary{
		ID: id, Hold: requested.Hold, WaitingMessages: len(requested.Outbox), Since: stored.LastActiveAt,
		Status: ComputeSessionStatus(requested, ObservedState{}, LiveActivity{}, ""),
	}
}
