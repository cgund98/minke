package docker

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestThePromptIsTheFolderInTheWorktree(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	worktree, home := filepath.Join(root, "work tree"), filepath.Join(root, "home")
	require.NoError(t, os.MkdirAll(filepath.Join(worktree, "src", "$(id)"), 0o700))
	require.NoError(t, os.MkdirAll(filepath.Join(home, "notes"), 0o700))
	require.NoError(t, os.MkdirAll(worktree+"-other", 0o700))

	for folder, want := range map[string]string{
		worktree:                                "",
		filepath.Join(worktree, "src"):          "src ",
		filepath.Join(worktree, "src", "$(id)"): "src/$(id) ",
		worktree + "-other":                     worktree + "-other ",
		home:                                    "~ ",
		filepath.Join(home, "notes"):            "~/notes ",
	} {
		cmd := exec.CommandContext(t.Context(), "bash", "--norc", "-c", `. "$0"; cd "$1"; minke_folder; [ -z "$MINKE_WORKTREE" ]`, settingsPath(t), folder)
		cmd.Env = append(os.Environ(), "HOME="+home, "MINKE_WORKTREE="+worktree)
		out, err := cmd.Output()
		require.NoError(t, err)
		assert.Equal(t, want, string(out))
	}
}

func settingsPath(t *testing.T) string {
	t.Helper()
	path, err := filepath.Abs("shell.bashrc")
	require.NoError(t, err)
	return path
}
