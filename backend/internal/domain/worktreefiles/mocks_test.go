package worktreefiles

import (
	"context"
	"testing"

	"github.com/stretchr/testify/mock"

	"github.com/cgund98/minke/backend/internal/domain/filecontent"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

// mockWorld is everything around the Service.
type mockWorld struct{ mock.Mock }

func newMockWorld(t *testing.T) *mockWorld {
	t.Helper()
	m := &mockWorld{}
	m.Test(t)
	t.Cleanup(func() { m.AssertExpectations(t) })
	return m
}

func (m *mockWorld) Check(_ context.Context, id string) (worktree.Worktree, worktree.Status, error) {
	args := m.Called(id)
	return worktree.Worktree{SessionID: id, Folder: "/w"}, worktree.Status{Condition: args.Get(0).(worktree.Condition)}, args.Error(1)
}

func (m *mockWorld) LastKnown(_ context.Context, id string) (worktree.Worktree, worktree.Status, error) {
	args := m.Called(id)
	return worktree.Worktree{SessionID: id, Folder: "/w"}, worktree.Status{Condition: args.Get(0).(worktree.Condition)}, args.Error(1)
}

func (m *mockWorld) ReadFile(folder, path string) (filecontent.Content, error) {
	args := m.Called(folder, path)
	return args.Get(0).(filecontent.Content), args.Error(1)
}

func (m *mockWorld) ReadPicture(folder, path string) ([]byte, error) {
	args := m.Called(folder, path)
	return []byte(args.String(0)), args.Error(1)
}

func (m *mockWorld) ReadFolder(folder, path string) ([]Entry, error) {
	args := m.Called(folder, path)
	return args.Get(0).([]Entry), args.Error(1)
}

func (m *mockWorld) Ignored(_ context.Context, _ worktree.Worktree, paths []string) (map[string]bool, error) {
	args := m.Called(paths)
	return args.Get(0).(map[string]bool), args.Error(1)
}
