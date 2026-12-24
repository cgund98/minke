package worktree

import "github.com/cgund98/minke/backend/internal/domain/events"

// TypeChanged is the type of an event that carries ChangedPayload.
const TypeChanged = "minke.worktree.v1.changed"

// ChangedPayload is what is now true about a session's worktree.
type ChangedPayload struct{ Overview Overview }

// Overview is all that a list of sessions shows about a worktree.
type Overview struct {
	Status
	// Summary is nil until the branch was read for the first time.
	Summary *Summary
}

// Summary is the state of a branch in a few numbers.
type Summary struct {
	Files, Added, Removed int // Not committed.
	ToPush                int // Commits that origin does not have.
	Replaced              int // Commits on origin that the next push replaces.
	Problem               bool
	Pushed                bool // Origin has exactly what is here.
	Paused                bool // A rebase waits for a person.
	Rebased               bool // And not pushed since.
	Behind                int  // New commits of the source branch.
}

// NewChanged returns the event for a session whose worktree is now as described.
func NewChanged(sessionID string, overview Overview) events.Event {
	return events.New(events.NewParams{
		Source: "minke/worktree", Type: TypeChanged, Subject: sessionID,
		Data: ChangedPayload{Overview: overview},
	})
}
