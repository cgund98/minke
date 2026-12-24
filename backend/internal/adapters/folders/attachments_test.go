package folders

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/iotest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/attachment"
)

// pixel is a GIF.
const pixel = "GIF89a\x02\x00\x01\x00\x00\x00\x00;"

func TestAttachments(t *testing.T) {
	appPath := t.TempDir()
	disk := NewAttachments(appPath)
	session := filepath.Join(appPath, "sessions/s1")
	require.NoError(t, os.MkdirAll(filepath.Join(session, "transcripts"), 0o700))
	_, err := disk.Find("s1", "a")
	require.ErrorIs(t, err, attachment.ErrNotFound)

	want := attachment.Attachment{ID: "a", Name: "b c.gif", Kind: "image", Width: 2, Height: 1, Path: filepath.Join(session, "attachments/a/b c.gif")}
	got, err := disk.Copy("s1", "a", "b c.gif", strings.NewReader(pixel))
	require.NoError(t, err)
	assert.Equal(t, want, got)
	assert.NoFileExists(t, want.Path, "the agent does not see it yet")
	got, err = disk.Copy("s1", "a", "other", strings.NewReader("x"))
	require.NoError(t, err)
	assert.Equal(t, want, got, "the first one counts")

	for range 2 {
		require.NoError(t, disk.MarkSent("s1", "a"))
		content, err := os.ReadFile(want.Path)
		require.NoError(t, err)
		assert.Equal(t, pixel, string(content))
		got, err = disk.Find("s1", "a")
		require.NoError(t, err)
		assert.Equal(t, want, got)
	}
	info, err := os.Stat(want.Path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o444), info.Mode())
	require.NoError(t, disk.DeleteUnsent("s1", "a"))
	assert.FileExists(t, want.Path, "it was sent")
	require.ErrorIs(t, disk.MarkSent("s1", "unknown"), attachment.ErrNotFound)

	_, err = disk.Copy("s1", "b", "b", strings.NewReader("x"))
	require.NoError(t, err)
	require.NoError(t, disk.DeleteUnsent("s1", "b"))
	_, err = disk.Find("s1", "b")
	require.ErrorIs(t, err, attachment.ErrNotFound)

	_, err = disk.Copy("s1", "c", "c", io.MultiReader(strings.NewReader("half"), iotest.ErrReader(errors.New("cut"))))
	require.ErrorContains(t, err, "cut")
	left, err := os.ReadDir(filepath.Join(session, "uploads"))
	require.NoError(t, err)
	assert.Empty(t, left)

	require.NoError(t, disk.DeleteAll("s1"))
	require.NoError(t, disk.DeleteAll("s1"))
	require.NoError(t, disk.DeleteAll("unknown"))
	assert.NoDirExists(t, filepath.Join(session, "attachments"))
	assert.DirExists(t, filepath.Join(session, "transcripts"), "conversations stay")
}

func TestTwoCopiesWithOneID(t *testing.T) {
	disk := NewAttachments(t.TempDir())
	var both sync.WaitGroup
	names := make([]string, 8)
	for i := range names {
		both.Go(func() {
			got, err := disk.Copy("s1", "a", string(rune('a'+i)), strings.NewReader("x"))
			assert.NoError(t, err)
			names[i] = got.Name
		})
	}
	both.Wait()
	for _, name := range names {
		assert.Equal(t, names[0], name)
	}
}

// The second one can end when the message has long gone.
func TestCopyThatEndsAfterItWasSent(t *testing.T) {
	appPath := t.TempDir()
	disk := NewAttachments(appPath)
	copyOne := func(content string) {
		_, err := disk.Copy("s1", "a", "a", strings.NewReader(content))
		require.NoError(t, err)
	}
	copyOne("first")
	require.NoError(t, disk.MarkSent("s1", "a"))
	copyOne("second")
	require.NoError(t, disk.MarkSent("s1", "a"), "the message is sent again after an unclear failure")
	content, err := os.ReadFile(filepath.Join(appPath, "sessions/s1/attachments/a/a"))
	require.NoError(t, err)
	assert.Equal(t, "first", string(content))
	assert.NoDirExists(t, filepath.Join(appPath, "sessions/s1/uploads/a"))
}

func TestDeletesOldUnsentAttachments(t *testing.T) {
	appPath := t.TempDir()
	disk := NewAttachments(appPath)
	require.NoError(t, disk.DeleteOldUnsent(time.Now()), "there are no sessions yet")
	for _, id := range []string{"old", "new", "sent"} {
		_, err := disk.Copy("s1", id, "x", strings.NewReader("x"))
		require.NoError(t, err)
	}
	require.NoError(t, disk.MarkSent("s1", "sent"))
	uploads := filepath.Join(appPath, "sessions/s1/uploads")
	require.NoError(t, os.Mkdir(filepath.Join(uploads, "cut.X.partial"), 0o700))
	yesterday := time.Now().Add(-25 * time.Hour)
	for _, path := range []string{filepath.Join(uploads, "old"), filepath.Join(uploads, "cut.X.partial"), filepath.Join(disk.SentFolder("s1"), "sent")} {
		require.NoError(t, os.Chtimes(path, yesterday, yesterday))
	}
	require.NoError(t, disk.DeleteOldUnsent(time.Now().Add(-24*time.Hour)))
	left, err := os.ReadDir(uploads)
	require.NoError(t, err)
	require.Len(t, left, 1)
	assert.Equal(t, "new", left[0].Name())
	_, err = disk.Find("s1", "sent")
	require.NoError(t, err)
}

// On this computer, an agent can write there too.
func TestAttachmentsStayInTheSessionsFolder(t *testing.T) {
	appPath, outside := t.TempDir(), t.TempDir()
	disk := NewAttachments(appPath)
	require.NoError(t, os.WriteFile(filepath.Join(outside, "secret.gif"), []byte(pixel), 0o600))
	sent := disk.SentFolder("s1")
	require.NoError(t, os.MkdirAll(filepath.Join(sent, "file"), 0o700))
	require.NoError(t, os.MkdirAll(filepath.Join(sent, "pipe"), 0o700))
	require.NoError(t, os.Symlink(outside, filepath.Join(sent, "folder")))
	require.NoError(t, os.Symlink(filepath.Join(outside, "secret.gif"), filepath.Join(sent, "file/a.gif")))
	require.NoError(t, syscall.Mkfifo(filepath.Join(sent, "pipe/a.gif"), 0o600))
	for _, id := range []string{"folder", "file", "pipe"} {
		_, err := disk.Find("s1", id)
		require.Error(t, err, id)
	}
	require.NoError(t, disk.DeleteAll("s1"))
	assert.FileExists(t, filepath.Join(outside, "secret.gif"))
}
