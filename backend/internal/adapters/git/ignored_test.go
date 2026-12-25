package git

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/worktreefiles"
)

func TestIgnored(t *testing.T) {
	w := created(t, newRepository(t), "one")
	write(t, w.Folder, "tracked.log", "x")
	git(t, w.Folder, "add", "-A")
	write(t, w.Folder, ".gitignore", "*.log\nbuild/\n")
	require.NoError(t, os.Mkdir(filepath.Join(w.Folder, "build"), 0o700))
	write(t, w.Folder, "new.txt", "x")
	write(t, w.Folder, "a b\n.log", "x")
	write(t, w.Folder, ":x.log", "x")
	write(t, w.Folder, ":x.txt", "x")

	ignored, err := IgnoreChecker{}.Ignored(t.Context(), worktreefiles.Place{Folder: w.Folder, Worktree: &w}, []string{"tracked.log", "build", "new.txt", "a b\n.log", ":x.log", ":x.txt"})
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{"build": true, "a b\n.log": true, ":x.log": true}, ignored)

	ignored, err = IgnoreChecker{}.Ignored(t.Context(), worktreefiles.Place{Folder: w.Folder, Worktree: &w}, []string{"new.txt"})
	require.NoError(t, err)
	assert.Empty(t, ignored)
}

func TestIsTracked(t *testing.T) {
	project := newRepository(t)
	write(t, project, "Image.tar", "x")
	write(t, project, "[a]*.tar", "x")
	git(t, project, "add", "-A")
	write(t, project, "new.tar", "x")
	elsewhere := filepath.Join(t.TempDir(), "Image.tar")
	require.NoError(t, os.WriteFile(elsewhere, nil, 0o600))
	for path, want := range map[string]bool{
		filepath.Join(project, "Image.tar"): true,
		filepath.Join(project, "image.tar"): true, // The same file on a Mac.
		filepath.Join(project, "[a]*.tar"):  true,
		filepath.Join(project, "new.tar"):   false,
		filepath.Join(project, "*.tar"):     false,
		elsewhere:                           false,
	} {
		got, err := IsTracked(t.Context(), project, path)
		require.NoError(t, err, path)
		assert.Equal(t, want, got, path)
	}
}

func TestNothingInASubmoduleIsIgnored(t *testing.T) {
	library := newRepository(t)
	write(t, library, "a.log", "x")
	git(t, library, "add", "-A")
	git(t, library, "commit", "-q", "-m", "library")
	w := created(t, newRepository(t), "one")
	git(t, w.Folder, "-c", "protocol.file.allow=always", "submodule", "--quiet", "add", library, "lib")
	write(t, w.Folder, ".gitignore", "*.log\n")

	ignored, err := IgnoreChecker{}.Ignored(t.Context(), worktreefiles.Place{Folder: w.Folder, Worktree: &w}, []string{"lib/a.log"})
	require.NoError(t, err)
	assert.Empty(t, ignored)
}

func TestLookingForIgnoredFilesRunsNothingOfAPlantedRepository(t *testing.T) {
	trap := newTrap(t)
	w := withSubmodule(t, true)
	require.NoError(t, os.Mkdir(filepath.Join(w.Folder, "planted"), 0o700))
	trap.plant(t, filepath.Join(w.Folder, "planted"), "")
	trap.plant(t, filepath.Join(w.Folder, "library"), "")
	require.NoError(t, os.RemoveAll(trap.mark)) // Planting may have run it.

	for _, path := range []string{"planted", "planted/inside.txt", "library", "library/inside.txt"} {
		_, err := IgnoreChecker{}.Ignored(t.Context(), worktreefiles.Place{Folder: w.Folder, Worktree: &w}, []string{path})
		require.NoError(t, err)
		trap.requireNotRun(t, path)
	}
}

func TestIgnoredInTheProjectFolder(t *testing.T) {
	project := newRepository(t)
	write(t, project, ".gitignore", "*.log\n")
	ignored, err := IgnoreChecker{}.Ignored(t.Context(), worktreefiles.Place{Folder: project}, []string{"a.log", "a.txt"})
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{"a.log": true}, ignored)
}
