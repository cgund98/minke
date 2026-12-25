package repo

import (
	"context"
	"database/sql"

	"github.com/cgund98/minke/backend/internal/adapters/sqlite"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

// WorktreeRepository is the worktree.Repository. A worktree is part of its session's row.
type WorktreeRepository struct{ database *sqlite.Database }

// NewWorktreeRepository returns a repository in database.
func NewWorktreeRepository(database *sqlite.Database) WorktreeRepository {
	return WorktreeRepository{database: database}
}

var _ worktree.Repository = WorktreeRepository{}

const worktreeColumns = `folder, worktree_folder, registration_folder, worktree_state, worktree_failure,
	worktree_restored, branch, base_branch, base_commit, deletion_phase <> ''`

const selectWorktrees = "SELECT sessions.id, " + worktreeColumns + " FROM sessions JOIN projects ON projects.id = project_id"

// worktreeTargets are where a row's worktreeColumns go.
func worktreeTargets(w *worktree.Worktree) []any {
	return []any{
		&w.Repository, &w.Folder, &w.Registration, &w.State, &w.Failure, &w.Restored, &w.Branch, &w.BaseBranch, &w.BaseCommit, &w.Deleting,
	}
}

func scanWorktree(row *sql.Rows) (w worktree.Worktree, err error) {
	err = row.Scan(append([]any{&w.SessionID}, worktreeTargets(&w)...)...)
	return w, err
}

// GetByID returns a session's worktree, or worktree.ErrNotFound.
func (r WorktreeRepository) GetByID(ctx context.Context, sessionID string) (worktree.Worktree, error) {
	return queryOne(ctx, r.database, scanWorktree, worktree.ErrNotFound, selectWorktrees+" WHERE sessions.id = ?", sessionID)
}

// List returns the worktrees to look after.
func (r WorktreeRepository) List(ctx context.Context) ([]worktree.Worktree, error) {
	return query(ctx, r.database, scanWorktree, selectWorktrees+`
		WHERE worktree_state <> 'none' AND NOT archived AND deletion_phase = '' ORDER BY sessions.created_at, sessions.id`)
}

// UpdateState stores what a job has done.
func (r WorktreeRepository) UpdateState(ctx context.Context, w worktree.Worktree) error {
	_, err := r.database.Connection(ctx).ExecContext(ctx, `
		UPDATE sessions SET worktree_state = ?, registration_folder = ?, worktree_failure = ?,
			worktree_restored = worktree_restored OR ? WHERE id = ?`,
		w.State, w.Registration, w.Failure, w.Restored, w.SessionID)
	return err
}

// ClearRestored notes that the agent was told.
func (r WorktreeRepository) ClearRestored(ctx context.Context, sessionID string) error {
	_, err := r.database.Connection(ctx).ExecContext(ctx, "UPDATE sessions SET worktree_restored = 0 WHERE id = ?", sessionID)
	return err
}
