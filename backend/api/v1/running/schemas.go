// Package running holds the public types of what quitting would cut off.
package running

// Running is what ends when Minke quits.
type Running struct {
	Agents    []string           `json:"agents" nullable:"false" doc:"The sessions whose agent works, waits for an answer, or has a background task"`
	Sandboxes []string           `json:"sandboxes" nullable:"false" doc:"The other sessions whose sandbox is being started or set up"`
	Terminals []SessionTerminals `json:"terminals" nullable:"false" doc:"The sessions with commands that run in their terminals"`
}

// SessionTerminals counts the terminals of a session that are busy.
type SessionTerminals struct {
	SessionID string `json:"sessionId"`
	Commands  int    `json:"commands" doc:"How many terminals run a command. One that does not answer counts"`
}

// Output is the response of GET /api/v1/running.
type Output struct {
	Body Running
}
