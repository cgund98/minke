package sandbox

import "context"

// Repository keeps the rows. This process is the only writer, and each row's
// supervisor is the only one that updates it.
type Repository interface {
	List(ctx context.Context) ([]Record, error)
	// Create fails when the ID is taken.
	Create(ctx context.Context, r Record) error
	// Update fails when there is no such row.
	Update(ctx context.Context, r Record) error
	Delete(ctx context.Context, id string) error
}
