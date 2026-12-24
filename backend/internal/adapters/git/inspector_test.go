package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/project"
)

func git(t *testing.T, folder string, args ...string) {
	t.Helper()
	command := exec.CommandContext(t.Context(), "git", append([]string{
		"-C", folder, "-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false",
	}, args...)...)
	out, err := command.CombinedOutput()
	require.NoError(t, err, string(out))
}

func TestInspectRepository(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir()) // As Git spells it.
	require.NoError(t, err)
	at := func(name string) string { return filepath.Join(base, name) }
	for _, folder := range []string{"plain", "app/src", "empty"} {
		require.NoError(t, os.MkdirAll(at(folder), 0o700))
	}
	git(t, at("app"), "init", "-q")
	git(t, at("app"), "commit", "-q", "--allow-empty", "-m", "first")
	git(t, at("app"), "worktree", "add", "-q", at("tree"))
	git(t, at("empty"), "init", "-q")
	git(t, base, "clone", "-q", "--bare", at("app"), at("bare"))
	git(t, at("bare"), "worktree", "add", "-q", at("bare-tree"))
	require.NoError(t, os.Symlink(at("app"), at("link")))
	// Must not lead the inspector elsewhere. The commands above are done.
	t.Setenv("GIT_DIR", at("empty/.git"))

	app := project.RepositoryInspection{WorktreeFolder: at("app"), IsWorktreeFolder: true, MainFolder: at("app"), HasCommits: true}
	inside := app
	inside.IsWorktreeFolder = false
	for folder, want := range map[string]project.RepositoryInspection{
		"plain":   {},
		"app":     app,
		"link":    app,
		"app/src": inside,
		"tree":    {WorktreeFolder: at("tree"), IsWorktreeFolder: true, IsLinked: true, MainFolder: at("app"), HasCommits: true},
		"empty":   {WorktreeFolder: at("empty"), IsWorktreeFolder: true, MainFolder: at("empty")},
		"bare-tree": {
			WorktreeFolder: at("bare-tree"), IsWorktreeFolder: true, IsLinked: true, HasCommits: true,
		},
	} {
		got, err := Inspector{}.InspectRepository(t.Context(), at(folder))
		require.NoError(t, err, folder)
		assert.Equal(t, want, got, folder)
	}

	_, err = Inspector{}.InspectRepository(t.Context(), at("bare"))
	require.ErrorIs(t, err, project.ErrFolder)
}

const (
	waitFor = 10 * time.Second
	tick    = 10 * time.Millisecond
)
