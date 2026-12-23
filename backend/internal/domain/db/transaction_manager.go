// Package db is what the areas of the domain may ask of the database, beside their
// own repositories.
package db

import "context"

// TransactionManager makes several calls of repositories one change. The
// transaction travels in the context that fn gets, which fn has to pass on. fn
// calls nothing but repositories.
type TransactionManager interface {
	// WithTransaction commits when fn returns nil. Otherwise nothing has changed.
	WithTransaction(ctx context.Context, fn func(ctx context.Context) error) error
}
