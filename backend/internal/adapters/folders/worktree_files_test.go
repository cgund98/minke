package folders

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/filecontent"
	"github.com/cgund98/minke/backend/internal/domain/picture"
	"github.com/cgund98/minke/backend/internal/domain/worktreefiles"
)

func TestReadFile(t *testing.T) {
	parent := t.TempDir()
	folder := filepath.Join(parent, "worktree")
	require.NoError(t, os.MkdirAll(filepath.Join(folder, "docs"), 0o700))
	for name, content := range map[string]string{
		"../secret.txt": "secret", "a.txt": "a\n", "empty": "", "latin.txt": "caf\xe9", "binary": "a\x00b",
		"full": strings.Repeat("a", filecontent.MaxTextBytes), "larger": strings.Repeat("a", filecontent.MaxTextBytes+1),
	} {
		require.NoError(t, os.WriteFile(filepath.Join(folder, name), []byte(content), 0o600))
	}
	require.NoError(t, os.WriteFile(filepath.Join(folder, "closed"), nil, 0))
	require.NoError(t, os.Symlink("../a.txt", filepath.Join(folder, "docs", "inside")))
	require.NoError(t, os.Symlink("../../secret.txt", filepath.Join(folder, "docs", "outside")))
	require.NoError(t, os.Symlink(parent, filepath.Join(folder, "up")))
	require.NoError(t, syscall.Mkfifo(filepath.Join(folder, "pipe"), 0o600))

	for path, want := range map[string]filecontent.Content{
		"a.txt":           {Kind: filecontent.KindText, Text: "a\n"},
		"docs/inside":     {Kind: filecontent.KindText, Text: "a\n"},
		"empty":           {Kind: filecontent.KindText},
		"latin.txt":       {Kind: filecontent.KindText, Text: "caf\uFFFD"},
		"binary":          {Kind: filecontent.KindBinary},
		"larger":          {Kind: filecontent.KindTooLarge},
		"gone":            {Kind: filecontent.KindMissing},
		"a.txt/b":         {Kind: filecontent.KindMissing},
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
	assert.Len(t, full.Text, filecontent.MaxTextBytes)

	_, err = WorktreeFiles{}.ReadFile(filepath.Join(parent, "gone"), "a.txt")
	require.ErrorIs(t, err, worktreefiles.ErrNoWorktree)
}

func TestReadsPicturesOfAWorktree(t *testing.T) {
	parent := t.TempDir()
	folder := filepath.Join(parent, "worktree")
	require.NoError(t, os.MkdirAll(filepath.Join(folder, "shots"), 0o700))
	var drawn bytes.Buffer
	require.NoError(t, png.Encode(&drawn, image.NewGray(image.Rect(0, 0, 4, 3))))
	large := append(bytes.Clone(drawn.Bytes()), make([]byte, picture.MaxBytes)...)
	for name, content := range map[string][]byte{
		"shots/a.txt": drawn.Bytes(), "fake.png": []byte("no picture"), "large.png": large, "../secret.png": drawn.Bytes(),
	} {
		require.NoError(t, os.WriteFile(filepath.Join(folder, name), content, 0o600))
	}
	require.NoError(t, os.Symlink("../secret.png", filepath.Join(folder, "outside.png")))
	require.NoError(t, syscall.Mkfifo(filepath.Join(folder, "pipe.png"), 0o600))

	content, err := WorktreeFiles{}.ReadPicture(folder, "shots/a.txt")
	require.NoError(t, err)
	assert.Equal(t, drawn.Bytes(), content)
	for _, path := range []string{"fake.png", "large.png", "outside.png", "../secret.png", "pipe.png", "gone.png", "shots"} {
		_, err := WorktreeFiles{}.ReadPicture(folder, path)
		require.ErrorIs(t, err, worktreefiles.ErrNoPicture, path)
	}
	_, err = WorktreeFiles{}.ReadPicture(filepath.Join(parent, "gone"), "a.png")
	require.ErrorIs(t, err, worktreefiles.ErrNoWorktree)

	first, err := WorktreeFiles{}.ReadFile(folder, "shots/a.txt")
	require.NoError(t, err)
	assert.Equal(t, filecontent.KindImage, first.Kind)
	assert.Equal(t, picture.Size{Width: 4, Height: 3}, first.Size)
	require.NoError(t, os.Chtimes(filepath.Join(folder, "shots/a.txt"), time.Time{}, time.Now().Add(time.Hour)))
	second, err := WorktreeFiles{}.ReadFile(folder, "shots/a.txt")
	require.NoError(t, err)
	assert.NotEqual(t, first.Version(), second.Version(), "it was written again")
	tooLarge, err := WorktreeFiles{}.ReadFile(folder, "large.png")
	require.NoError(t, err)
	assert.Equal(t, filecontent.KindBinary, tooLarge.Kind)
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
