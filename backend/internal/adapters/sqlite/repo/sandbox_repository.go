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

const selectSandboxes = "SELECT id, session_id, runtime, record FROM sandboxes"

func scanSandbox(row *sql.Rows) (record sandbox.Record, err error) {
	var id, sessionID, runtime string
	var raw []byte
	if err := row.Scan(&id, &sessionID, &runtime, &raw); err != nil {
		return record, err
	}
	err = json.Unmarshal(raw, &record)
	record.ID, record.SessionID, record.Runtime = id, sessionID, sandbox.RuntimeName(runtime)
	return record, err
}

// List returns the rows of all sandboxes.
func (r SandboxRepository) List(ctx context.Context) ([]sandbox.Record, error) {
	return query(ctx, r.database, scanSandbox, selectSandboxes+" ORDER BY id")
}

// GetBySessionID returns sandbox.ErrNoRecord when the session has none.
func (r SandboxRepository) GetBySessionID(ctx context.Context, sessionID string) (sandbox.Record, error) {
	found, err := query(ctx, r.database, scanSandbox, selectSandboxes+" WHERE session_id = ?", sessionID)
	if err == nil && len(found) == 0 {
		err = sandbox.ErrNoRecord
	}
	if err != nil {
		return sandbox.Record{}, err
	}
	return found[0], nil
}

// Create stores a new row. It fails when the session has one, or does not exist.
func (r SandboxRepository) Create(ctx context.Context, record sandbox.Record) error {
	raw, err := json.Marshal(record)
	if err != nil {
		return err
	}
	_, err = r.database.Connection(ctx).ExecContext(ctx, "INSERT INTO sandboxes (id, session_id, runtime, record) VALUES (?, ?, ?, ?)",
		record.ID, record.SessionID, record.Runtime, string(raw))
	return err
}

// Update replaces the row of the session.
func (r SandboxRepository) Update(ctx context.Context, record sandbox.Record) error {
	raw, err := json.Marshal(record)
	if err != nil {
		return err
	}
	result, err := r.database.Connection(ctx).ExecContext(ctx, "UPDATE sandboxes SET id = ?, runtime = ?, record = ? WHERE session_id = ?",
		record.ID, record.Runtime, string(raw), record.SessionID)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n == 1 {
		return err
	}
	return errors.New("no such sandbox")
}

// DeleteBySessionID deletes the row of the session, if it is there.
func (r SandboxRepository) DeleteBySessionID(ctx context.Context, sessionID string) error {
	_, err := r.database.Connection(ctx).ExecContext(ctx, "DELETE FROM sandboxes WHERE session_id = ?", sessionID)
	return err
}
