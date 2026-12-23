package folders

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/project"
)

func TestCheckFolder(t *testing.T) {
	folder := t.TempDir()
	file := filepath.Join(folder, "file")
	require.NoError(t, os.WriteFile(file, nil, 0o600))

	path, err := Checker{}.CheckFolder(folder + "/x/../")
	require.NoError(t, err)
	assert.Equal(t, folder, path)

	t.Setenv("HOME", folder)
	path, err = Checker{}.CheckFolder("~")
	require.NoError(t, err)
	assert.Equal(t, folder, path)

	for _, path := range []string{"~/missing", "~other", "", ".", file, filepath.Join(folder, "missing")} {
		_, err := Checker{}.CheckFolder(path)
		require.ErrorIs(t, err, project.ErrFolder, path)
	}
}
