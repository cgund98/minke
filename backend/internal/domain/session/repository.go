package session

import (
	"context"

	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

// Repository keeps the sessions.
type Repository interface {
	// List returns all sessions, oldest first.
	List(ctx context.Context) ([]Session, error)
	// GetByID returns ErrNotFound when there is none.
	GetByID(ctx context.Context, id string) (Session, error)
	// Create returns the stored session when the ID is taken, and ErrNameTaken when
	// only the name is, or was when that session was created.
	Create(ctx context.Context, s Session) (Session, error)
	// Update returns the session as it is then, ErrNotFound, or ErrNameTaken.
	Update(ctx context.Context, id string, changes Changes) (Session, error)
	// StartDeletion returns false when there is no ordinary session with this ID.
	StartDeletion(ctx context.Context, id string, phase DeletionPhase, removal worktree.Removal) (bool, error)
	// StartRemoving is called before anything of a session in deletion is deleted. It returns
	// false when it is not in deletion.
	StartRemoving(ctx context.Context, id string, removal worktree.Removal) (bool, error)
	// CancelDeletion returns false unless the phase is DeletionStopping.
	CancelDeletion(ctx context.Context, id string) (bool, error)
	// Delete also deletes what is stored about the session's agent.
	Delete(ctx context.Context, id string) error
}
