package worktreefiles

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

func TestVersionChangesWithWhatIsShown(t *testing.T) {
	versions := map[string]bool{}
	for _, file := range []File{
		{Kind: KindText}, {Kind: KindText, Text: "a"}, {Kind: KindText, Text: "b"}, {Kind: KindMissing},
		{Kind: KindUnreadable, Reason: "a"}, {Kind: KindUnreadable, Reason: "b"},
	} {
		versions[file.Version()] = true
	}
	assert.Len(t, versions, 6)
}

func TestReadsAFileWithoutAskingGit(t *testing.T) {
	m := newMockWorld(t)
	m.On("LastKnown", "s1").Return(worktree.ConditionReady, nil)
	m.On("ReadFile", "/w", "a.txt").Return(File{Kind: KindText, Text: "a"}, nil)

	file, err := NewService(m, m, m).ReadFile(t.Context(), "s1", "a.txt")
	require.NoError(t, err)
	assert.Equal(t, "a", file.Text)
}

func TestDoesNotReadAWorktreeThatIsNotReady(t *testing.T) {
	m := newMockWorld(t)
	m.On("LastKnown", "s1").Return(worktree.ConditionUnrecognized, nil)
	m.On("Check", "s1").Return(worktree.ConditionUnrecognized, nil)
	service := NewService(m, m, m)

	var condition *worktree.ConditionError
	_, err := service.ReadFile(t.Context(), "s1", "a.txt")
	require.ErrorAs(t, err, &condition)
	_, err = service.ReadFolder(t.Context(), "s1", "")
	require.ErrorAs(t, err, &condition)
}

func TestSaysWhyAWorktreeIsGone(t *testing.T) {
	m := newMockWorld(t)
	m.On("LastKnown", "s1").Return(worktree.ConditionReady, nil)
	m.On("ReadFile", "/w", "a.txt").Return(File{}, ErrNoWorktree)
	m.On("Check", "s1").Return(worktree.ConditionMissing, nil)

	_, err := NewService(m, m, m).ReadFile(t.Context(), "s1", "a.txt")
	var condition *worktree.ConditionError
	require.ErrorAs(t, err, &condition)
	assert.Equal(t, worktree.ConditionMissing, condition.Status.Condition)
}

func TestFolderHasFoldersFirstAndNothingIgnored(t *testing.T) {
	m := newMockWorld(t)
	m.On("Check", "s1").Return(worktree.ConditionReady, nil)
	m.On("ReadFolder", "/w", "src").Return([]Entry{{Name: ".git"}, {Name: "b"}, {Name: "A"}, {Name: "a.log"}, {Name: "z", IsFolder: true}}, nil)
	m.On("Ignored", []string{"src/b", "src/A", "src/a.log", "src/z"}).Return(map[string]bool{"src/a.log": true}, nil)

	folder, err := NewService(m, m, m).ReadFolder(t.Context(), "s1", "src")
	require.NoError(t, err)
	assert.Equal(t, Folder{Entries: []Entry{{Name: "z", IsFolder: true}, {Name: "A"}, {Name: "b"}}}, folder)
}

func TestLargeFolderIsCutOff(t *testing.T) {
	entries, paths := make([]Entry, maxEntries+1), make([]string, maxEntries+1)
	for i := range entries {
		paths[i] = fmt.Sprintf("%05d", i)
		entries[i] = Entry{Name: paths[i]}
	}
	m := newMockWorld(t)
	m.On("Check", "s1").Return(worktree.ConditionReady, nil)
	m.On("ReadFolder", "/w", "").Return(entries, nil)
	m.On("Ignored", paths).Return(map[string]bool{}, nil)

	folder, err := NewService(m, m, m).ReadFolder(t.Context(), "s1", "")
	require.NoError(t, err)
	assert.True(t, folder.Truncated)
	assert.Len(t, folder.Entries, maxEntries)
}
