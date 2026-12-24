package folders

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/worktreefiles"
)

func TestReadFile(t *testing.T) {
	parent := t.TempDir()
	folder := filepath.Join(parent, "worktree")
	require.NoError(t, os.MkdirAll(filepath.Join(folder, "docs"), 0o700))
	for name, content := range map[string]string{
		"../secret.txt": "secret", "a.txt": "a\n", "empty": "", "latin.txt": "caf\xe9", "binary": "a\x00b",
		"full": strings.Repeat("a", worktreefiles.MaxTextBytes), "larger": strings.Repeat("a", worktreefiles.MaxTextBytes+1),
	} {
		require.NoError(t, os.WriteFile(filepath.Join(folder, name), []byte(content), 0o600))
	}
	require.NoError(t, os.WriteFile(filepath.Join(folder, "closed"), nil, 0))
	require.NoError(t, os.Symlink("../a.txt", filepath.Join(folder, "docs", "inside")))
	require.NoError(t, os.Symlink("../../secret.txt", filepath.Join(folder, "docs", "outside")))
	require.NoError(t, os.Symlink(parent, filepath.Join(folder, "up")))
	require.NoError(t, syscall.Mkfifo(filepath.Join(folder, "pipe"), 0o600))

	for path, want := range map[string]worktreefiles.File{
		"a.txt":           {Kind: worktreefiles.KindText, Text: "a\n"},
		"docs/inside":     {Kind: worktreefiles.KindText, Text: "a\n"},
		"empty":           {Kind: worktreefiles.KindText},
		"latin.txt":       {Kind: worktreefiles.KindText, Text: "caf\uFFFD"},
		"binary":          {Kind: worktreefiles.KindBinary},
		"larger":          {Kind: worktreefiles.KindTooLarge},
		"gone":            {Kind: worktreefiles.KindMissing},
		"a.txt/b":         {Kind: worktreefiles.KindMissing},
		"docs":            unreadable("This is a folder."),
		"pipe":            unreadable("This is not a regular file."),
		"closed":          unreadable("Minke has no permission to read this file."),
		"docs/outside":    unreadable("This path can't be opened inside the worktree."),
		"up/secret.txt":   unreadable("This path can't be opened inside the worktree."),
		"../secret.txt":   unreadable("This path can't be opened inside the worktree."),
		folder + "/a.txt": unreadable("This path can't be opened inside the worktree."),
	} {
		got, err := WorktreeFiles{}.ReadFile(folder, path)
		require.NoError(t, err, path)
		assert.Equal(t, want, got, path)
	}
	full, err := WorktreeFiles{}.ReadFile(folder, "full")
	require.NoError(t, err)
	assert.Len(t, full.Text, worktreefiles.MaxTextBytes)

	_, err = WorktreeFiles{}.ReadFile(filepath.Join(parent, "gone"), "a.txt")
	require.ErrorIs(t, err, worktreefiles.ErrNoWorktree)
}

func TestReadFolder(t *testing.T) {
	parent := t.TempDir()
	folder := filepath.Join(parent, "worktree")
	require.NoError(t, os.MkdirAll(filepath.Join(folder, "docs", "empty"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(folder, "a.txt"), nil, 0o600))
	require.NoError(t, os.Symlink(parent, filepath.Join(folder, "up")))

	entries, err := WorktreeFiles{}.ReadFolder(folder, "")
	require.NoError(t, err)
	assert.ElementsMatch(t, []worktreefiles.Entry{{Name: "a.txt"}, {Name: "docs", IsFolder: true}, {Name: "up"}}, entries)
	entries, err = WorktreeFiles{}.ReadFolder(folder, "docs")
	require.NoError(t, err)
	assert.Equal(t, []worktreefiles.Entry{{Name: "empty", IsFolder: true}}, entries)

	for _, path := range []string{"up", "..", "gone", "a.txt"} {
		entries, err = WorktreeFiles{}.ReadFolder(folder, path)
		require.NoError(t, err, path)
		assert.Empty(t, entries, path)
	}
	_, err = WorktreeFiles{}.ReadFolder(filepath.Join(parent, "gone"), "")
	require.ErrorIs(t, err, worktreefiles.ErrNoWorktree)
}
