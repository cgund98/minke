package repo

import (
	"context"
	"database/sql"
	"errors"
	"time"

	driver "modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/cgund98/minke/backend/internal/adapters/sqlite"
	"github.com/cgund98/minke/backend/internal/domain/session"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

// SessionRepository is the session.Repository.
type SessionRepository struct{ database *sqlite.Database }

// NewSessionRepository returns a repository in database.
func NewSessionRepository(database *sqlite.Database) SessionRepository {
	return SessionRepository{database: database}
}

var _ session.Repository = SessionRepository{}

const selectSessions = "SELECT sessions.id, project_id, name, archived, deletion_phase, worktree_removal, sessions.created_at, " +
	worktreeColumns + " FROM sessions JOIN projects ON projects.id = project_id"

func scanSession(row *sql.Rows) (s session.Session, err error) {
	var created int64
	var r worktreeRow
	err = row.Scan(append([]any{&s.ID, &s.ProjectID, &s.Name, &s.Archived, &s.DeletionPhase, &s.Removal, &created}, r.targets()...)...)
	s.CreatedAt, s.ProjectFolder, s.Worktree = time.UnixMilli(created).UTC(), r.projectFolder, r.worktree(s.ID)
	return s, err
}

// List returns all sessions.
func (r SessionRepository) List(ctx context.Context) ([]session.Session, error) {
	return query(ctx, r.database, scanSession, selectSessions+" ORDER BY sessions.created_at, sessions.id")
}

// GetByID returns one session, or session.ErrNotFound.
func (r SessionRepository) GetByID(ctx context.Context, id string) (session.Session, error) {
	return queryOne(ctx, r.database, scanSession, session.ErrNotFound, selectSessions+" WHERE sessions.id = ?", id)
}

// Create stores a session unless its ID is taken, and returns what is stored.
func (r SessionRepository) Create(ctx context.Context, s session.Session) (session.Session, error) {
	var state, folder, branch, baseBranch, baseCommit any // NULL without a worktree.
	if w := s.Worktree; w != nil {
		state, folder, branch, baseBranch, baseCommit = string(w.State), w.Folder, w.Branch, w.BaseBranch, w.BaseCommit
	}
	_, err := r.database.Connection(ctx).ExecContext(ctx, `
		INSERT INTO sessions (id, project_id, name, archived, created_at, worktree_state, worktree_folder, branch, base_branch, base_commit)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (id) DO NOTHING`,
		s.ID, s.ProjectID, s.Name, s.Archived, s.CreatedAt.UnixMilli(),
		state, folder, branch, baseBranch, baseCommit)
	if err != nil {
		return session.Session{}, nameTaken(err)
	}
	return r.GetByID(ctx, s.ID)
}

// Update changes the given parts of a session.
func (r SessionRepository) Update(ctx context.Context, id string, changes session.Changes) (session.Session, error) {
	_, err := r.database.Connection(ctx).ExecContext(ctx,
		"UPDATE sessions SET name = coalesce(?, name), archived = coalesce(?, archived) WHERE id = ?",
		changes.Name, changes.Archived, id)
	if err != nil {
		return session.Session{}, nameTaken(err)
	}
	return r.GetByID(ctx, id)
}

// nameTaken recognizes the constraints that are unique apart from the ID: the name, and
// the branch, which has the name that a session was created with.
func nameTaken(err error) error {
	var refused *driver.Error
	if errors.As(err, &refused) && refused.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE {
		return session.ErrNameTaken
	}
	return err
}

// StartDeletion stores that an ordinary session is being deleted, and what becomes of its
// worktree.
func (r SessionRepository) StartDeletion(ctx context.Context, id string, phase session.DeletionPhase, removal worktree.Removal) (bool, error) {
	return r.changed(ctx, "UPDATE sessions SET deletion_phase = ?, worktree_removal = ? WHERE id = ? AND deletion_phase = ''", phase, removal, id)
}

// StartRemoving stores that parts of a session may be gone from now on.
func (r SessionRepository) StartRemoving(ctx context.Context, id string, removal worktree.Removal) (bool, error) {
	return r.changed(ctx, "UPDATE sessions SET deletion_phase = 'removing', worktree_removal = ? WHERE id = ? AND deletion_phase <> ''", removal, id)
}

// CancelDeletion makes it an ordinary session, if nothing is deleted yet.
func (r SessionRepository) CancelDeletion(ctx context.Context, id string) (bool, error) {
	return r.changed(ctx, "UPDATE sessions SET deletion_phase = '', worktree_removal = '' WHERE id = ? AND deletion_phase = 'stopping'", id)
}

func (r SessionRepository) changed(ctx context.Context, statement string, args ...any) (bool, error) {
	result, err := r.database.Connection(ctx).ExecContext(ctx, statement, args...)
	if err != nil {
		return false, err
	}
	rows, err := result.RowsAffected()
	return rows > 0, err
}

// Delete deletes a session and what belongs to it.
func (r SessionRepository) Delete(ctx context.Context, id string) error {
	_, err := r.database.Connection(ctx).ExecContext(ctx, "DELETE FROM sessions WHERE id = ?", id)
	return err
}
