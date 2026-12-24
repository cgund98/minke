package git

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/branch"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

func newLocked(t *testing.T) worktree.Worktree {
	t.Helper()
	w := newBranch(t)
	t.Cleanup(func() { // Or the temporary folder could not be deleted.
		_, err := g.UnlockGitFile(w)
		assert.NoError(t, err)
	})
	require.NoError(t, g.LockGitFile(w))
	return w
}

func TestLockedGitFileCannotBeChanged(t *testing.T) {
	t.Parallel()
	w := newLocked(t)
	file := filepath.Join(w.Folder, ".git")
	other := filepath.Join(w.Folder, "other")
	write(t, w.Folder, "other", "gitdir: /elsewhere\n")
	before := read(t, w.Folder, ".git")

	require.ErrorIs(t, os.WriteFile(file, []byte("x"), 0o600), os.ErrPermission)
	require.ErrorIs(t, os.Chmod(file, 0o600), os.ErrPermission)
	require.ErrorIs(t, os.Rename(file, file+"-away"), os.ErrPermission)
	require.ErrorIs(t, os.Rename(other, file), os.ErrPermission)
	require.ErrorIs(t, os.Link(file, file+"-link"), os.ErrPermission)
	require.ErrorIs(t, os.Remove(file), os.ErrPermission)
	assert.Equal(t, before, read(t, w.Folder, ".git"))
	require.NoError(t, g.LockGitFile(w), "again")
}

func TestLockedWorktreeWorksAndCanBeRemoved(t *testing.T) {
	t.Parallel()
	w := newLocked(t)
	write(t, w.Folder, "a.txt", "changed\n")
	require.NoError(t, b.CommitAll(t.Context(), w, branch.Message{Subject: "x"}, true))
	git(t, w.Folder, "checkout", "-q", "-b", "another")
	git(t, w.Folder, "checkout", "-q", w.Branch)
	assert.True(t, inspect(t, w).Connected)

	write(t, w.Folder, "new.txt", "x\n")
	require.Error(t, g.Remove(t.Context(), w, false), "it has a new file")
	require.ErrorIs(t, os.Remove(filepath.Join(w.Folder, ".git")), os.ErrPermission, "still locked")

	require.NoError(t, g.Remove(t.Context(), w, true))
	assert.NoDirExists(t, w.Folder)
}

func TestOnlyTheRightGitFileIsLocked(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		replace   func(t *testing.T, w worktree.Worktree, file string)
		condition worktree.Condition
	}{
		"missing": {func(*testing.T, worktree.Worktree, string) {}, worktree.ConditionDisconnected},
		"of another folder": {func(t *testing.T, w worktree.Worktree, _ string) {
			t.Helper()
			require.NoError(t, writeGitFile(w.Folder, t.TempDir()))
		}, worktree.ConditionUnrecognized},
		"a link to the right one": {func(t *testing.T, w worktree.Worktree, file string) {
			t.Helper()
			other := t.TempDir()
			require.NoError(t, writeGitFile(other, w.Registration))
			require.NoError(t, os.Symlink(filepath.Join(other, ".git"), file))
		}, worktree.ConditionUnrecognized},
		"a folder": {func(t *testing.T, _ worktree.Worktree, file string) {
			t.Helper()
			require.NoError(t, os.Mkdir(file, 0o700))
		}, worktree.ConditionUnrecognized},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newBranch(t)
			file := filepath.Join(w.Folder, ".git")
			require.NoError(t, os.Remove(file))
			test.replace(t, w, file)

			var condition *worktree.ConditionError
			require.ErrorAs(t, g.LockGitFile(w), &condition)
			assert.Equal(t, test.condition, condition.Status.Condition)
			// Nothing stays locked. The folder may be deleted at the end.
			require.NoError(t, os.RemoveAll(file))
		})
	}
}

// macOS looks at the lock when a file is opened, and not when it is written.
func TestAFileOpenedBeforeTheLockIsAnother(t *testing.T) {
	t.Parallel()
	w := newBranch(t)
	t.Cleanup(func() { _, _ = g.UnlockGitFile(w) })
	before := read(t, w.Folder, ".git")
	open, err := os.OpenFile(filepath.Join(w.Folder, ".git"), os.O_RDWR, 0)
	require.NoError(t, err)
	defer func() { _ = open.Close() }()

	require.NoError(t, g.LockGitFile(w))
	_, err = open.WriteAt([]byte("gitdir: /elsewhere\n"), 0)
	require.NoError(t, err)

	assert.Equal(t, before, read(t, w.Folder, ".git"))
	left, err := filepath.Glob(filepath.Join(filepath.Dir(w.Folder), "..*"))
	require.NoError(t, err)
	assert.Empty(t, left)
}

func TestUnlockSaysWhenItCannotLook(t *testing.T) {
	t.Parallel()
	w := newBranch(t)
	file := filepath.Join(w.Folder, ".git")
	require.NoError(t, os.Chmod(file, 0))
	_, err := g.UnlockGitFile(w)
	require.ErrorIs(t, err, os.ErrPermission)

	require.NoError(t, os.Remove(file))
	_, err = g.UnlockGitFile(w)
	require.NoError(t, err, "there is none")
	require.NoError(t, os.Symlink("elsewhere", file))
	_, err = g.UnlockGitFile(w)
	require.NoError(t, err, "a link is never locked")
	require.NoError(t, os.RemoveAll(w.Folder))
	_, err = g.UnlockGitFile(w)
	require.NoError(t, err, "there is no folder")
}
