package git

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

	ignored, err := IgnoreChecker{}.Ignored(t.Context(), w, []string{"tracked.log", "build", "new.txt", "a b\n.log", ":x.log", ":x.txt"})
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{"build": true, "a b\n.log": true, ":x.log": true}, ignored)

	ignored, err = IgnoreChecker{}.Ignored(t.Context(), w, []string{"new.txt"})
	require.NoError(t, err)
	assert.Empty(t, ignored)
}

func TestNothingInASubmoduleIsIgnored(t *testing.T) {
	library := newRepository(t)
	write(t, library, "a.log", "x")
	git(t, library, "add", "-A")
	git(t, library, "commit", "-q", "-m", "library")
	w := created(t, newRepository(t), "one")
	git(t, w.Folder, "-c", "protocol.file.allow=always", "submodule", "--quiet", "add", library, "lib")
	write(t, w.Folder, ".gitignore", "*.log\n")

	ignored, err := IgnoreChecker{}.Ignored(t.Context(), w, []string{"lib/a.log"})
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
		_, err := IgnoreChecker{}.Ignored(t.Context(), w, []string{path})
		require.NoError(t, err)
		trap.requireNotRun(t, path)
	}
}
