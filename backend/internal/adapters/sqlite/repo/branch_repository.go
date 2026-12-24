package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/cgund98/minke/backend/internal/adapters/sqlite"
	"github.com/cgund98/minke/backend/internal/domain/branch"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

// BranchRepository is the branch.Repository. What it keeps is part of the session's row.
type BranchRepository struct{ database *sqlite.Database }

// NewBranchRepository returns a repository in database.
func NewBranchRepository(database *sqlite.Database) BranchRepository {
	return BranchRepository{database: database}
}

var _ branch.Repository = BranchRepository{}

// storedUndo and storedStep are the JSON of the columns undo and git_step.
type storedUndo struct {
	What   string `json:"what"`
	Before string `json:"before"`
	After  string `json:"after"`
}

type storedStep struct {
	Kind  string    `json:"kind"`
	Head  string    `json:"head"`
	Began time.Time `json:"began"`
}

func scanStored(row *sql.Rows) (stored branch.Stored, err error) {
	var undo, step string
	if err := row.Scan(&stored.BroughtIn, &undo, &step); err != nil {
		return stored, err
	}
	if undo != "" {
		var u storedUndo
		if err := json.Unmarshal([]byte(undo), &u); err != nil {
			return stored, fmt.Errorf("read undo: %w", err)
		}
		stored.Undo = branch.Undo(u)
	}
	if step != "" {
		var s storedStep
		if err := json.Unmarshal([]byte(step), &s); err != nil {
			return stored, fmt.Errorf("read git_step: %w", err)
		}
		stored.Step = branch.UnfinishedStep(s)
	}
	return stored, nil
}

// GetByID returns what is stored about a session's branch, or worktree.ErrNotFound.
func (r BranchRepository) GetByID(ctx context.Context, sessionID string) (branch.Stored, error) {
	return queryOne(ctx, r.database, scanStored, worktree.ErrNotFound,
		"SELECT brought_in_commit, undo, git_step FROM sessions WHERE id = ?", sessionID)
}

// UpdateBroughtIn notes the commit that was copied.
func (r BranchRepository) UpdateBroughtIn(ctx context.Context, sessionID, commit string) error {
	return r.set(ctx, "UPDATE sessions SET brought_in_commit = ? WHERE id = ?", commit, sessionID)
}

// UpdateUndo notes what can be taken back. An empty one is nothing.
func (r BranchRepository) UpdateUndo(ctx context.Context, sessionID string, undo branch.Undo) error {
	if undo == (branch.Undo{}) {
		return r.set(ctx, "UPDATE sessions SET undo = ? WHERE id = ?", "", sessionID)
	}
	value, err := json.Marshal(storedUndo(undo))
	if err != nil {
		return err
	}
	return r.set(ctx, "UPDATE sessions SET undo = ? WHERE id = ?", string(value), sessionID)
}

// UpdateStep notes the step under way. An empty one is none.
func (r BranchRepository) UpdateStep(ctx context.Context, sessionID string, step branch.UnfinishedStep) error {
	if step == (branch.UnfinishedStep{}) {
		return r.set(ctx, "UPDATE sessions SET git_step = ? WHERE id = ?", "", sessionID)
	}
	value, err := json.Marshal(storedStep(step))
	if err != nil {
		return err
	}
	return r.set(ctx, "UPDATE sessions SET git_step = ? WHERE id = ?", string(value), sessionID)
}

func (r BranchRepository) set(ctx context.Context, statement, value, sessionID string) error {
	_, err := r.database.Connection(ctx).ExecContext(ctx, statement, value, sessionID)
	return err
}

// ListUnfinished returns the sessions with a step.
func (r BranchRepository) ListUnfinished(ctx context.Context) ([]string, error) {
	return query(ctx, r.database, func(row *sql.Rows) (id string, err error) {
		err = row.Scan(&id)
		return id, err
	}, "SELECT id FROM sessions WHERE git_step <> '' AND NOT deleting ORDER BY created_at, id")
}
