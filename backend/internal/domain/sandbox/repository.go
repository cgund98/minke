package sandbox

import "context"

// Repository keeps the rows. This process is the only writer, and each row's
// supervisor is the only one that updates it.
type Repository interface {
	List(ctx context.Context) ([]Record, error)
	// GetBySessionID returns ErrNoRecord when there is none.
	GetBySessionID(ctx context.Context, sessionID string) (Record, error)
	// Create fails when the session has one already.
	Create(ctx context.Context, r Record) error
	// Update replaces the row of the session, also with that of another sandbox. It fails
	// when there is none.
	Update(ctx context.Context, r Record) error
	DeleteBySessionID(ctx context.Context, sessionID string) error
}
