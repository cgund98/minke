//go:build !darwin

package git

import (
	"errors"

	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

// LockGitFile fails: on Linux, only root can make a file immutable.
func (Worktrees) LockGitFile(worktree.Worktree) error {
	return errors.New("the .git file of a worktree can only be locked on a Mac")
}

// UnlockGitFile does nothing, as nothing can be locked.
func (Worktrees) UnlockGitFile(worktree.Worktree) (wasLocked bool, err error) { return false, nil }
