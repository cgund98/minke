package claude

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAConversationMovesWithItsSession(t *testing.T) {
	data, user := t.TempDir(), t.TempDir()
	files := NewSandboxFiles(data, attachedIn(data), user, TokenFile{}, someProjects{}, talking(testConversation), slog.New(slog.DiscardHandler))
	require.NoError(t, files.CopyConversation(t.Context(), "s1", true), "nobody has written yet")

	name := filepath.Join("-work-one", testConversation)
	write := func(root, name, text string) {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(root, name), []byte(text), 0o600))
	}
	read := func(root, name string) string {
		text, err := os.ReadFile(filepath.Join(root, name)) //nolint:gosec // The test's own.
		require.NoError(t, err)
		return string(text)
	}
	host, sandbox := filepath.Join(user, "projects"), files.Transcripts("s1")
	write(host, name+".jsonl", "one")
	write(host, name+"/subagents/agent-a.jsonl", "a subagent")
	write(host, "-work-one/00000000-0000-0000-0000-000000000000.jsonl", "of another session")

	require.NoError(t, files.CopyConversation(t.Context(), "s1", true))
	assert.Equal(t, "one", read(sandbox, name+".jsonl"))
	assert.Equal(t, "a subagent", read(sandbox, name+"/subagents/agent-a.jsonl"))
	assert.Equal(t, "one", read(host, name+".jsonl"), "a move that is cut off loses nothing")
	assert.NoFileExists(t, filepath.Join(sandbox, "-work-one/00000000-0000-0000-0000-000000000000.jsonl"))

	// It went on in there. The agent has put a link beside it, to have Minke read a secret.
	write(sandbox, name+".jsonl", "one, two")
	secret := filepath.Join(t.TempDir(), "secret")
	require.NoError(t, os.WriteFile(secret, []byte("mine"), 0o600))
	require.NoError(t, os.Symlink(secret, filepath.Join(sandbox, name, "link")))
	require.NoError(t, files.CopyConversation(t.Context(), "s1", false))
	assert.Equal(t, "one, two", read(host, name+".jsonl"))
	assert.NoFileExists(t, filepath.Join(host, name, "link"))
}

func TestAConversationIsNotCopiedThroughALink(t *testing.T) {
	data, user := t.TempDir(), t.TempDir()
	files := NewSandboxFiles(data, attachedIn(data), user, TokenFile{}, someProjects{}, talking(testConversation), slog.New(slog.DiscardHandler))
	host, elsewhere := filepath.Join(user, "projects", "-work-one"), t.TempDir()
	require.NoError(t, os.MkdirAll(host, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(host, testConversation+".jsonl"), []byte("one"), 0o600))
	require.NoError(t, os.MkdirAll(files.Transcripts("s1"), 0o700))
	require.NoError(t, os.Symlink(elsewhere, filepath.Join(files.Transcripts("s1"), "-work-one")))

	require.Error(t, files.CopyConversation(t.Context(), "s1", true))
	found, err := os.ReadDir(elsewhere)
	require.NoError(t, err)
	assert.Empty(t, found)
}

func TestAHistoryFollowsTheConversation(t *testing.T) {
	before, after := newTranscript(t), newTranscript(t)
	before.turn(1)
	after.turn(1)
	after.turn(2)
	folder := before.projects
	h := newHistory(func() string { return folder }, testConversation)
	page, _ := before.newest(h, 10)
	first := len(page.Entries)
	require.Positive(t, first)
	folder = after.projects
	page, _ = after.newest(h, 20)
	assert.Len(t, page.Entries, 2*first)
}
