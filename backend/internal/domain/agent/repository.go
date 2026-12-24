package agent

import "context"

// Repository keeps what Minke has to remember about the agents of the sessions.
// The conversations are in the CLI's own files. What people ask for in a chat is
// stored by the chat package.
type Repository interface {
	// ListSessionIDs returns every session's ID, oldest session first.
	ListSessionIDs(ctx context.Context) ([]string, error)
	// GetBySessionID returns ErrNoSession when there is no such session.
	GetBySessionID(ctx context.Context, sessionID string) (StoredSession, error)

	// UpdateConversationID also forgets the ContextUsage of another conversation.
	UpdateConversationID(ctx context.Context, sessionID string, id ConversationID) error
	UpdateRunID(ctx context.Context, sessionID, runID string) error
	UpdateHoldReason(ctx context.Context, sessionID string, r HoldReason) error
	UpdateContextUsage(ctx context.Context, sessionID string, usage ContextUsage) error
	// AddAllowedCall changes nothing when the call is allowed already.
	AddAllowedCall(ctx context.Context, sessionID, callHash string) error

	RemoveFromOutbox(ctx context.Context, id MessageID) error
	MarkMessageFailed(ctx context.Context, id MessageID, reason string) error
}
