package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

// A link can lead to the right folder now, and elsewhere later.
func TestGitFileMayNotLeadThroughALink(t *testing.T) {
	t.Parallel()
	for name, target := range map[string]func(w worktree.Worktree, link string) string{
		"absolute":          func(_ worktree.Worktree, link string) string { return link },
		"relative":          func(worktree.Worktree, string) string { return "link" },
		"above the link":    func(w worktree.Worktree, _ string) string { return "link/../" + filepath.Base(w.Registration) },
		"not as Git writes": func(w worktree.Worktree, _ string) string { return w.Registration + "/." },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newBranch(t)
			link := filepath.Join(w.Folder, "link")
			require.NoError(t, os.Symlink(w.Registration, link))
			require.NoError(t, os.Remove(filepath.Join(w.Folder, ".git")))
			require.NoError(t, writeGitFile(w.Folder, target(w, link)))
			assert.False(t, inspect(t, w).Connected)
			_, err := runIn(t.Context(), w, "status")
			assert.Error(t, err)
		})
	}
}

func TestGitFilesThatGitWritesAreAccepted(t *testing.T) {
	t.Parallel()
	for name, prepare := range map[string]func(t *testing.T, repository string) string{
		"relative": func(t *testing.T, repository string) string {
			t.Helper()
			git(t, repository, "config", "worktree.useRelativePaths", "true")
			return repository
		},
		"a project behind a link": func(t *testing.T, repository string) string {
			t.Helper()
			link := filepath.Join(t.TempDir(), "link")
			require.NoError(t, os.Symlink(repository, link))
			return link
		},
		"relative, behind a link": func(t *testing.T, repository string) string {
			t.Helper()
			git(t, repository, "config", "worktree.useRelativePaths", "true")
			link := filepath.Join(t.TempDir(), "link")
			require.NoError(t, os.Symlink(repository, link))
			return link
		},
		".git elsewhere": func(t *testing.T, repository string) string {
			t.Helper()
			elsewhere := filepath.Join(t.TempDir(), "git")
			require.NoError(t, os.Rename(filepath.Join(repository, ".git"), elsewhere))
			require.NoError(t, os.Symlink(elsewhere, filepath.Join(repository, ".git")))
			return repository
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := created(t, prepare(t, newRepository(t)), "one")
			assert.True(t, inspect(t, w).Connected)
			// As Restore writes it.
			require.NoError(t, os.Remove(filepath.Join(w.Folder, ".git")))
			require.NoError(t, g.WriteGitFile(w))
			assert.True(t, inspect(t, w).Connected)
			require.NoError(t, g.Remove(t.Context(), w, false))
			assert.NoDirExists(t, w.Folder)
		})
	}
}

// Git looks for changes itself when it removes a worktree without force. It would read the
// file for that, which can have changed since Minke has looked at it.
func TestRemoveDoesNotLetGitLookForChanges(t *testing.T) { //nolint:paralleltest // It changes PATH.
	w := newBranch(t)
	folder := t.TempDir()
	calls := filepath.Join(folder, "calls")
	program, err := exec.LookPath("git")
	require.NoError(t, err)
	script := "#!/bin/sh\necho \"${GIT_DIR:-none} $*\" >> '" + calls + "'\nexec '" + program + "' \"$@\"\n"
	require.NoError(t, os.WriteFile(filepath.Join(folder, "git"), []byte(script), 0o700)) //nolint:gosec // It has to run.
	t.Setenv("PATH", folder+":"+os.Getenv("PATH"))

	write(t, w.Folder, "new.txt", "x\n")
	require.Error(t, g.Remove(t.Context(), w, false), "it has a new file")
	assert.FileExists(t, filepath.Join(w.Folder, "new.txt"))
	require.NoError(t, os.Remove(filepath.Join(w.Folder, "new.txt")))
	require.NoError(t, g.Remove(t.Context(), w, false))

	assert.NoDirExists(t, w.Folder)
	all := read(t, folder, "calls")
	assert.Contains(t, all, "worktree remove --force")
	assert.NotContains(t, all, "worktree remove "+w.Folder, "without force, Git looks for changes")
}
