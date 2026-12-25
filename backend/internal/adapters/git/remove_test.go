package git

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

func requireRemoved(t *testing.T, w worktree.Worktree) {
	t.Helper()
	assert.NoDirExists(t, w.Folder)
	assert.NoDirExists(t, w.AsideFolder())
	assert.NoDirExists(t, w.Registration)
	assert.Empty(t, ask(t, w.Repository, "for-each-ref", "refs/minke/"))
	assert.Equal(t, w.BaseCommit, ask(t, w.Repository, "rev-parse", w.Branch))
}

func TestRemoveGoesOnWithWhatWasCutOff(t *testing.T) {
	t.Parallel()
	moved := func(t *testing.T, w worktree.Worktree) {
		t.Helper()
		require.NoError(t, os.Rename(w.Folder, w.AsideFolder()))
	}
	for name, cut := range map[string]func(t *testing.T, w worktree.Worktree){
		"unlocked": func(t *testing.T, w worktree.Worktree) {
			t.Helper()
			git(t, w.Repository, "worktree", "unlock", w.Folder)
		},
		"moved": moved,
		"unregistered": func(t *testing.T, w worktree.Worktree) {
			t.Helper()
			moved(t, w)
			git(t, w.Repository, "worktree", "remove", "-f", "-f", w.Folder)
		},
		"half deleted": func(t *testing.T, w worktree.Worktree) {
			t.Helper()
			moved(t, w)
			git(t, w.Repository, "worktree", "remove", "-f", "-f", w.Folder)
			require.NoError(t, os.Remove(filepath.Join(w.AsideFolder(), ".git")))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := created(t, newRepository(t), "one")
			git(t, w.Repository, "update-ref", carryRefs+w.SessionID, w.BaseCommit)
			cut(t, w)
			require.NoError(t, g.Remove(t.Context(), w, true))
			requireRemoved(t, w)
			require.NoError(t, g.Remove(t.Context(), w, true), "again changes nothing")
		})
	}
}

func TestRemoveDeletesReadOnlyFoldersAndFollowsNoLink(t *testing.T) {
	t.Parallel()
	w := created(t, newRepository(t), "one")
	outside := t.TempDir()
	write(t, outside, "mine.txt", "mine")
	write(t, w.Folder, "cache/deep/file", "x")
	require.NoError(t, os.Symlink(outside, filepath.Join(w.Folder, "cache", "link")))
	require.NoError(t, os.Chmod(filepath.Join(w.Folder, "cache", "deep"), 0o500)) //nolint:gosec // As caches do.
	require.NoError(t, os.Chmod(filepath.Join(w.Folder, "cache"), 0o500))         //nolint:gosec // As caches do.

	require.NoError(t, g.Remove(t.Context(), w, true))

	requireRemoved(t, w)
	assert.Equal(t, "mine", read(t, outside, "mine.txt"))
}

func TestRemoveLeavesAnotherFolderInItsPlace(t *testing.T) {
	t.Parallel()
	w := created(t, newRepository(t), "one")
	require.NoError(t, os.RemoveAll(w.Folder))
	write(t, w.Folder, "mine.txt", "mine")
	require.ErrorAs(t, g.Remove(t.Context(), w, true), new(*worktree.RefusedError))
	assert.Equal(t, "mine", read(t, w.Folder, "mine.txt"))
}

func TestLeaveAside(t *testing.T) {
	t.Parallel()
	w := created(t, newRepository(t), "one")
	require.NoError(t, g.LeaveAside(t.Context(), w))
	assert.True(t, inspect(t, w).Connected, "it was not moved, so nothing changes")

	require.NoError(t, os.Rename(w.Folder, w.AsideFolder()))
	require.NoError(t, g.LeaveAside(t.Context(), w))
	assert.FileExists(t, filepath.Join(w.AsideFolder(), "a.txt"))
	assert.NoDirExists(t, w.Registration)
}

// They are in the repository, also when the worktree is gone.
func TestWhatWasSetAsideIsCountedWithoutTheWorktree(t *testing.T) {
	t.Parallel()
	w, commits, onto := conflicted(t)
	paused(t, w, onto, picks(commits))
	none, err := g.CountSetAside(t.Context(), worktree.Worktree{SessionID: "other", Repository: w.Repository})
	require.NoError(t, err)
	assert.Zero(t, none)

	git(t, w.Repository, "worktree", "move", "-f", "-f", w.Folder, w.Folder+"-elsewhere")
	losses, err := g.CountSetAside(t.Context(), w)
	require.NoError(t, err)
	assert.Equal(t, worktree.Losses{Files: 2}, losses)
}

func TestRemoveNamesTheFolderThatIsLeft(t *testing.T) {
	t.Parallel()
	w := created(t, newRepository(t), "one")
	require.NoError(t, os.Rename(w.Folder, w.AsideFolder()))
	ctx, cancel := context.WithDeadline(t.Context(), time.Now())
	defer cancel()
	err := g.Remove(ctx, w, true)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	var leftover *worktree.LeftoverError
	require.ErrorAs(t, err, &leftover)
	assert.Equal(t, w.AsideFolder(), leftover.Folder)
}

// cutAfter is a context that ends after it was asked a few times.
type cutAfter struct {
	context.Context
	left int
}

func (c *cutAfter) Err() error {
	if c.left--; c.left < 0 {
		return context.Canceled
	}
	return nil
}

func TestRemoveTreeEndsWithItsContext(t *testing.T) {
	t.Parallel()
	folder := filepath.Join(t.TempDir(), "many")
	for i := range 50 {
		write(t, folder, fmt.Sprintf("%d/file", i), "x")
	}
	require.ErrorIs(t, removeTree(&cutAfter{t.Context(), 20}, folder), context.Canceled)
	left, err := os.ReadDir(folder)
	require.NoError(t, err)
	assert.Greater(t, len(left), 30)

	require.NoError(t, removeTree(t.Context(), folder))
	assert.NoDirExists(t, folder)
}
