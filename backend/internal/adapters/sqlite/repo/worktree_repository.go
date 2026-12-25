package repo

import (
	"context"
	"database/sql"

	"github.com/cgund98/minke/backend/internal/adapters/sqlite"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

// WorktreeRepository is the worktree.Repository. A worktree is part of its session's row,
// whose columns are NULL for a session without one.
type WorktreeRepository struct{ database *sqlite.Database }

// NewWorktreeRepository returns a repository in database.
func NewWorktreeRepository(database *sqlite.Database) WorktreeRepository {
	return WorktreeRepository{database: database}
}

var _ worktree.Repository = WorktreeRepository{}

const worktreeColumns = `folder, worktree_folder, registration_folder, worktree_state, worktree_failure,
	worktree_restored, branch, base_branch, base_commit, deletion_phase <> ''`

const selectWorktrees = "SELECT sessions.id, " + worktreeColumns + " FROM sessions JOIN projects ON projects.id = project_id"

// worktreeRow has the worktreeColumns of a row.
type worktreeRow struct {
	projectFolder, registration, failure          string
	restored, deleting                            bool
	folder, state, branch, baseBranch, baseCommit sql.NullString
}

func (r *worktreeRow) targets() []any {
	return []any{
		&r.projectFolder, &r.folder, &r.registration, &r.state, &r.failure, &r.restored, &r.branch, &r.baseBranch, &r.baseCommit, &r.deleting,
	}
}

// worktree returns nil for a session that has none.
func (r *worktreeRow) worktree(sessionID string) *worktree.Worktree {
	if !r.state.Valid {
		return nil
	}
	return &worktree.Worktree{
		SessionID: sessionID, Repository: r.projectFolder, Folder: r.folder.String, Registration: r.registration,
		State: worktree.State(r.state.String), Failure: r.failure, Restored: r.restored, Deleting: r.deleting,
		Branch: r.branch.String, BaseBranch: r.baseBranch.String, BaseCommit: r.baseCommit.String,
	}
}

func scanWorktree(row *sql.Rows) (worktree.Worktree, error) {
	var id string
	var r worktreeRow
	if err := row.Scan(append([]any{&id}, r.targets()...)...); err != nil {
		return worktree.Worktree{}, err
	}
	if w := r.worktree(id); w != nil {
		return *w, nil
	}
	return worktree.Worktree{}, worktree.ErrNoWorktree
}

// GetByID returns a session's worktree, worktree.ErrNoWorktree, or worktree.ErrNotFound.
func (r WorktreeRepository) GetByID(ctx context.Context, sessionID string) (worktree.Worktree, error) {
	return queryOne(ctx, r.database, scanWorktree, worktree.ErrNotFound, selectWorktrees+" WHERE sessions.id = ?", sessionID)
}

// List returns the worktrees to look after.
func (r WorktreeRepository) List(ctx context.Context) ([]worktree.Worktree, error) {
	return query(ctx, r.database, scanWorktree, selectWorktrees+`
		WHERE worktree_state IS NOT NULL AND NOT archived AND deletion_phase = '' ORDER BY sessions.created_at, sessions.id`)
}

// ListProjectFolders returns the sessions that work in their project's folder.
func (r WorktreeRepository) ListProjectFolders(ctx context.Context) ([]worktree.ProjectFolder, error) {
	return query(ctx, r.database, func(row *sql.Rows) (f worktree.ProjectFolder, err error) {
		err = row.Scan(&f.SessionID, &f.Folder)
		return f, err
	}, `SELECT sessions.id, folder FROM sessions JOIN projects ON projects.id = project_id
		WHERE worktree_state IS NULL AND NOT archived AND deletion_phase = '' ORDER BY sessions.created_at, sessions.id`)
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
