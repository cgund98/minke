package project

import "context"

// Repository keeps the projects.
type Repository interface {
	// List returns all projects, the most recently used first.
	List(ctx context.Context) ([]Project, error)
	// GetByID returns ErrNotFound when there is none.
	GetByID(ctx context.Context, id string) (Project, error)
	// CreateOrTouch stores a project. When its folder is one already, that one is
	// marked as used and returned.
	CreateOrTouch(ctx context.Context, p Project) (Project, error)
}
