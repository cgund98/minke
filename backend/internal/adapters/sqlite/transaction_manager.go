package sqlite

import (
	"context"
	"database/sql"
	"errors"

	"github.com/cgund98/minke/backend/internal/domain/db"
)

// transactionKey is where a context holds its transaction.
type transactionKey struct{}

// Connection is the database, or a transaction in it.
type Connection interface {
	ExecContext(ctx context.Context, statement string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, statement string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, statement string, args ...any) *sql.Row
}

// Connection returns the transaction that ctx holds. Without one, each statement
// is a transaction of its own.
func (d *Database) Connection(ctx context.Context) Connection {
	if tx, ok := ctx.Value(transactionKey{}).(*sql.Tx); ok {
		return tx
	}
	return d.db
}

// TransactionManager runs functions of the domain in transactions, which travel in
// the context. Every repository finds them there.
type TransactionManager struct{ *Database }

var _ db.TransactionManager = TransactionManager{}

// WithTransaction commits what the repositories do in fn, or nothing when fn fails.
//
// fn has to pass on the context that it gets: there is one connection, so a
// statement with another context would wait for this transaction to end, forever.
// For the same reason, a transaction inside another one joins it.
func (m TransactionManager) WithTransaction(ctx context.Context, fn func(ctx context.Context) error) (err error) {
	if _, ok := ctx.Value(transactionKey{}).(*sql.Tx); ok {
		return fn(ctx)
	}
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		// Does nothing after a commit. Deferred, so that a panic in fn does not keep
		// the only connection.
		if rollbackErr := tx.Rollback(); !errors.Is(rollbackErr, sql.ErrTxDone) {
			err = errors.Join(err, rollbackErr)
		}
	}()
	if err := fn(context.WithValue(ctx, transactionKey{}, tx)); err != nil {
		return err
	}
	return tx.Commit()
}
