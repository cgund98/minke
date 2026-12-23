package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/cgund98/minke/backend/internal/adapters/sqlite"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

// SandboxRepository is the sandbox.Repository.
type SandboxRepository struct{ database *sqlite.Database }

// NewSandboxRepository returns a repository in database.
func NewSandboxRepository(database *sqlite.Database) SandboxRepository {
	return SandboxRepository{database: database}
}

var _ sandbox.Repository = SandboxRepository{}

// List returns the rows of all sandboxes.
func (r SandboxRepository) List(ctx context.Context) ([]sandbox.Record, error) {
	return query(ctx, r.database, func(row *sql.Rows) (record sandbox.Record, err error) {
		var raw []byte
		if err := row.Scan(&raw); err != nil {
			return record, err
		}
		return record, json.Unmarshal(raw, &record)
	}, "SELECT record FROM sandboxes ORDER BY id")
}

// Create stores a new row. It fails when the ID is taken.
func (r SandboxRepository) Create(ctx context.Context, record sandbox.Record) error {
	raw, err := json.Marshal(record)
	if err != nil {
		return err
	}
	_, err = r.database.Connection(ctx).ExecContext(ctx, "INSERT INTO sandboxes (id, record) VALUES (?, ?)", record.ID, string(raw))
	return err
}

// Update replaces a row.
func (r SandboxRepository) Update(ctx context.Context, record sandbox.Record) error {
	raw, err := json.Marshal(record)
	if err != nil {
		return err
	}
	result, err := r.database.Connection(ctx).ExecContext(ctx, "UPDATE sandboxes SET record = ? WHERE id = ?", string(raw), record.ID)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n == 1 {
		return err
	}
	return errors.New("no such sandbox")
}

// Delete deletes a row, if it is there.
func (r SandboxRepository) Delete(ctx context.Context, id string) error {
	_, err := r.database.Connection(ctx).ExecContext(ctx, "DELETE FROM sandboxes WHERE id = ?", id)
	return err
}
