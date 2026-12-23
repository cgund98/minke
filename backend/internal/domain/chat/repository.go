package chat

import (
	"context"
	"time"

	"github.com/cgund98/minke/backend/internal/domain/agent"
)

// Repository keeps what people asked for in the chats.
type Repository interface {
	// ListSessionIDs returns every session's ID, oldest session first.
	ListSessionIDs(ctx context.Context) ([]string, error)
	// GetBySessionID returns agent.ErrNoSession when there is no such session.
	GetBySessionID(ctx context.Context, sessionID string) (agent.StoredSession, error)

	UpdateLastActiveAt(ctx context.Context, sessionID string, at time.Time) error
	UpdateHoldReason(ctx context.Context, sessionID string, r agent.HoldReason) error
	UpdateModelAndEffort(ctx context.Context, sessionID string, m agent.ModelAndEffort) error

	// AddToOutbox changes nothing when it has the message.
	AddToOutbox(ctx context.Context, sessionID string, m agent.Message) error
	RemoveFromOutbox(ctx context.Context, id agent.MessageID) error
	// ClearMessageFailures lets a session's failed messages be sent again.
	ClearMessageFailures(ctx context.Context, sessionID string) error
}
