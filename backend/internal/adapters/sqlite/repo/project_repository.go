package repo

import (
	"context"
	"database/sql"
	"time"

	"github.com/cgund98/minke/backend/internal/adapters/sqlite"
	"github.com/cgund98/minke/backend/internal/domain/project"
)

// ProjectRepository is the project.Repository.
type ProjectRepository struct{ database *sqlite.Database }

// NewProjectRepository returns a repository in database.
func NewProjectRepository(database *sqlite.Database) ProjectRepository {
	return ProjectRepository{database: database}
}

var _ project.Repository = ProjectRepository{}

const selectProjects = `
	SELECT id, folder, created_at, max(opened_at, coalesce(
		(SELECT max(sessions.created_at) FROM sessions WHERE project_id = projects.id), 0)) AS last_used_at
	FROM projects`

func scanProject(row *sql.Rows) (p project.Project, err error) {
	var created, used int64
	err = row.Scan(&p.ID, &p.Folder, &created, &used)
	p.CreatedAt, p.LastUsedAt = time.UnixMilli(created).UTC(), time.UnixMilli(used).UTC()
	return p, err
}

// List returns all projects, the most recently used first.
func (r ProjectRepository) List(ctx context.Context) ([]project.Project, error) {
	return query(ctx, r.database, scanProject, selectProjects+" ORDER BY last_used_at DESC, id")
}

// GetByID returns one project, or project.ErrNotFound.
func (r ProjectRepository) GetByID(ctx context.Context, id string) (project.Project, error) {
	return queryOne(ctx, r.database, scanProject, project.ErrNotFound, selectProjects+" WHERE id = ?", id)
}

// CreateOrTouch stores a project, or marks the one with its folder as used.
func (r ProjectRepository) CreateOrTouch(ctx context.Context, p project.Project) (project.Project, error) {
	_, err := r.database.Connection(ctx).ExecContext(ctx, `
		INSERT INTO projects (id, folder, created_at, opened_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (folder) DO UPDATE SET opened_at = excluded.opened_at`,
		p.ID, p.Folder, p.CreatedAt.UnixMilli(), p.LastUsedAt.UnixMilli())
	if err != nil {
		return project.Project{}, err
	}
	return queryOne(ctx, r.database, scanProject, project.ErrNotFound, selectProjects+" WHERE folder = ?", p.Folder)
}
