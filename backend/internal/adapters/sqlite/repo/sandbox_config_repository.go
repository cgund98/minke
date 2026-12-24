package repo

import (
	"context"

	"github.com/cgund98/minke/backend/internal/adapters/sqlite"
	sandboxconfig "github.com/cgund98/minke/backend/internal/domain/sandbox/config"
)

// SandboxConfigRepository is the sandboxconfig.Repository.
type SandboxConfigRepository struct{ database *sqlite.Database }

var _ sandboxconfig.Repository = SandboxConfigRepository{}

// NewSandboxConfigRepository returns a repository in database.
func NewSandboxConfigRepository(database *sqlite.Database) SandboxConfigRepository {
	return SandboxConfigRepository{database: database}
}

// IsApproved says whether the user has agreed to this content.
func (r SandboxConfigRepository) IsApproved(ctx context.Context, projectID, revision string) (bool, error) {
	found, err := query(ctx, r.database, scanText,
		"SELECT revision FROM sandbox_config_approvals WHERE project_id = ? AND revision = ?", projectID, revision)
	return len(found) > 0, err
}

// Approve stores that the user has agreed. Repeating it changes nothing.
func (r SandboxConfigRepository) Approve(ctx context.Context, projectID, revision string) error {
	_, err := r.database.Connection(ctx).ExecContext(ctx,
		"INSERT INTO sandbox_config_approvals (project_id, revision) VALUES (?, ?) ON CONFLICT DO NOTHING", projectID, revision)
	return err
}
