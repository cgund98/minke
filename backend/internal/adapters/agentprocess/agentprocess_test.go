package agentprocess

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/adapters/hostsandbox"
	"github.com/cgund98/minke/backend/internal/adapters/sqlite"
	"github.com/cgund98/minke/backend/internal/adapters/sqlite/repo"
	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/project"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
	"github.com/cgund98/minke/backend/internal/domain/session"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

type workspace struct {
	dir      string
	unusable *atomic.Bool // The settings of the project.
}

func (w workspace) EnsureFolder(context.Context, string) error { return nil }

func (w workspace) Plan(context.Context, string, sandbox.RuntimeName) (sandbox.Spec, []string, error) {
	if w.unusable.Load() {
		return sandbox.Spec{}, nil, assert.AnError
	}
	return sandbox.Spec{Dir: w.dir}, nil, nil
}

func (w workspace) MoveConversation(context.Context, string, sandbox.RuntimeName, sandbox.RuntimeName) error {
	return nil
}
func (w workspace) BeforeStart(context.Context, string, sandbox.RuntimeName) error { return nil }
func (w workspace) AfterStop(context.Context, string, sandbox.RuntimeName) error   { return nil }

// startEngine returns a real engine with a sandbox on this computer for "s1".
func startEngine(t *testing.T) *sandbox.Service {
	t.Helper()
	engine, _ := startEngineWithSettings(t)
	return engine
}

// startEngineWithSettings also returns what makes the settings unusable.
func startEngineWithSettings(t *testing.T) (*sandbox.Service, *atomic.Bool) {
	t.Helper()
	unusable := &atomic.Bool{}
	dir := t.TempDir()
	database, err := sqlite.Open(t.Context(), filepath.Join(dir, "db"))
	require.NoError(t, err)
	runtime, err := hostsandbox.New(filepath.Join(dir, "sandboxes"), slog.New(slog.DiscardHandler))
	require.NoError(t, err)
	engine := sandbox.NewService(sandbox.Options{
		Runtimes: map[sandbox.RuntimeName]sandbox.Runtime{sandbox.RuntimeHost: runtime}, Repository: repo.NewSandboxRepository(database), Workspace: workspace{t.TempDir(), unusable},
		Logger: slog.New(slog.DiscardHandler),
	})
	require.NoError(t, engine.Start(t.Context()))
	t.Cleanup(func() {
		engine.Close(context.Background())
		assert.NoError(t, database.Close())
	})
	created := time.Now()
	_, err = repo.NewProjectRepository(database).CreateOrTouch(t.Context(), project.Project{ID: "p1", Folder: "/p", CreatedAt: created, LastUsedAt: created})
	require.NoError(t, err)
	_, err = repo.NewSessionRepository(database).Create(t.Context(), session.Session{
		ID: "s1", ProjectID: "p1", Name: "one", CreatedAt: created, Worktree: &worktree.Worktree{State: worktree.StateCreated},
	})
	require.NoError(t, err)
	require.NoError(t, engine.Create(t.Context(), "s1", sandbox.RuntimeHost))
	require.NoError(t, engine.Supervise(t.Context(), "s1"))
	return engine, unusable
}

func TestProcess(t *testing.T) {
	engine := startEngine(t)
	sandboxes, processes := NewSandboxes(engine), NewProcesses(engine, slog.New(slog.DiscardHandler))
	assert.False(t, sandboxes.Status("s1").Running)
	require.NoError(t, processes.StopLeftovers(t.Context(), "s1"))
	require.NoError(t, sandboxes.EnsureRunning(t.Context(), "s1"))
	assert.Equal(t, agent.SandboxStatus{Available: true, Running: true}, sandboxes.Status("s1"))

	// What the program leaves behind holds its output open, and ends with it.
	p, err := processes.Start(t.Context(), "s1", "run1", Command{
		Args: []string{"sh", "-c", `read line; echo "$line $WORD"; sleep 300 & echo $!; echo oops >&2`},
		Env:  []string{"WORD=world"},
	})
	require.NoError(t, err)
	_, err = io.WriteString(p.Stdin(), "hello\n")
	require.NoError(t, err)
	output, err := io.ReadAll(p.Stdout())
	require.NoError(t, err)
	<-p.Done()
	require.NoError(t, p.Kill(t.Context()))

	words := strings.Fields(string(output))
	require.Len(t, words, 3)
	assert.Equal(t, []string{"hello", "world"}, words[:2])
	child, err := strconv.Atoi(words[2])
	require.NoError(t, err)
	assert.ErrorIs(t, syscall.Kill(child, 0), syscall.ESRCH)
	assert.Equal(t, "oops", p.ErrorOutput())
}

func TestSandboxErrors(t *testing.T) {
	engine := startEngine(t)
	sandboxes := NewSandboxes(engine)

	require.ErrorIs(t, sandboxes.EnsureRunning(t.Context(), "s2"), sandbox.ErrNoRecord)
	assert.Equal(t, agent.SandboxStatus{}, sandboxes.Status("s2"))

	engine.Close(t.Context())
	require.ErrorIs(t, sandboxes.EnsureRunning(t.Context(), "s1"), context.Canceled)
}

// It runs, but not with the settings of the project. If that counted as ready, the runner
// would try without end.
func TestUnusableSettingsAreNotReady(t *testing.T) {
	engine, unusable := startEngineWithSettings(t)
	sandboxes := NewSandboxes(engine)
	require.NoError(t, sandboxes.EnsureRunning(t.Context(), "s1"))

	unusable.Store(true)
	require.ErrorContains(t, sandboxes.EnsureRunning(t.Context(), "s1"), assert.AnError.Error())
	assert.Equal(t, agent.SandboxStatus{Available: true}, sandboxes.Status("s1"))

	unusable.Store(false)
	require.NoError(t, sandboxes.EnsureRunning(t.Context(), "s1"))
	assert.True(t, sandboxes.Status("s1").Running)
}

func TestWatchChanges(t *testing.T) {
	engine := startEngine(t)
	ctx, cancel := context.WithCancel(t.Context())
	changed, ended := make(chan string, 100), make(chan struct{})
	go func() {
		defer close(ended)
		NewSandboxes(engine).WatchChanges(ctx, func(id string) { changed <- id })
	}()

	// It may not listen yet, so there are changes until it hears of one.
	for heard := false; !heard; {
		require.NoError(t, engine.Do(t.Context(), "s1", sandbox.CommandRestart))
		select {
		case id := <-changed:
			assert.Equal(t, "s1", id)
			heard = true
		default:
		}
	}
	cancel()
	<-ended
}
