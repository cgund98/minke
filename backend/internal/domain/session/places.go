package session

import (
	"context"

	"github.com/cgund98/minke/backend/internal/domain/worktree"
	"github.com/cgund98/minke/backend/internal/domain/worktreefiles"
)

// PlaceWorktrees is the worktree.Service.
type PlaceWorktrees interface {
	Check(ctx context.Context, sessionID string) (worktree.Worktree, worktree.Status, error)
	LastKnown(ctx context.Context, sessionID string) (worktree.Worktree, worktree.Status, error)
	CheckProjectFolder(f worktree.ProjectFolder) worktree.Status
	ProjectFolderOverview(sessionID string) worktree.Overview
}

// Places knows the folders that sessions work in: worktrees, and those of projects.
type Places struct {
	repository Repository
	worktrees  PlaceWorktrees
}

var _ worktreefiles.Places = Places{}

// NewPlaces returns Places.
func NewPlaces(repository Repository, worktrees PlaceWorktrees) Places {
	return Places{repository: repository, worktrees: worktrees}
}

// Check looks at the folder.
func (p Places) Check(ctx context.Context, id string) (worktreefiles.Place, worktree.Status, error) {
	session, err := p.repository.GetByID(ctx, id)
	if err != nil {
		return worktreefiles.Place{}, worktree.Status{}, err
	}
	if session.Deleting() {
		return worktreefiles.Place{}, worktree.Status{}, ErrDeleting
	}
	if session.Worktree == nil {
		return worktreefiles.Place{Folder: session.Folder()}, p.worktrees.CheckProjectFolder(projectFolderOf(session)), nil
	}
	return placeOf(p.worktrees.Check(ctx, id))
}

// LastKnown returns what was last found out about the folder.
func (p Places) LastKnown(ctx context.Context, id string) (worktreefiles.Place, worktree.Status, error) {
	session, err := p.repository.GetByID(ctx, id)
	if err != nil {
		return worktreefiles.Place{}, worktree.Status{}, err
	}
	if session.Worktree == nil {
		return worktreefiles.Place{Folder: session.Folder()}, p.worktrees.ProjectFolderOverview(id).Status, nil
	}
	return placeOf(p.worktrees.LastKnown(ctx, id))
}

func placeOf(w worktree.Worktree, status worktree.Status, err error) (worktreefiles.Place, worktree.Status, error) {
	return worktreefiles.Place{Folder: w.Folder, Worktree: &w}, status, err
}
