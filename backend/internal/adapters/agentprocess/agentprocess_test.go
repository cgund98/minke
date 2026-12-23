package agentprocess

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/adapters/hostsandbox"
	"github.com/cgund98/minke/backend/internal/adapters/sqlite"
	"github.com/cgund98/minke/backend/internal/adapters/sqlite/repo"
	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

type workspace struct{ dir string }

func (w workspace) EnsureFolder(context.Context, string) error { return nil }

func (w workspace) Plan(context.Context, string) (sandbox.Spec, []string, error) {
	return sandbox.Spec{Dir: w.dir}, nil, nil
}

// startEngine returns a real engine with a sandbox on this computer for "s1".
func startEngine(t *testing.T) *sandbox.Service {
	t.Helper()
	dir := t.TempDir()
	database, err := sqlite.Open(t.Context(), filepath.Join(dir, "db"))
	require.NoError(t, err)
	runtime, err := hostsandbox.New(filepath.Join(dir, "sandboxes"), slog.New(slog.DiscardHandler))
	require.NoError(t, err)
	engine := sandbox.NewService(sandbox.Options{
		Runtime: runtime, Repository: repo.NewSandboxRepository(database), Workspace: workspace{t.TempDir()},
		Logger: slog.New(slog.DiscardHandler),
	})
	require.NoError(t, engine.Start(t.Context()))
	t.Cleanup(func() {
		engine.Close(context.Background())
		assert.NoError(t, database.Close())
	})
	require.NoError(t, engine.Create(t.Context(), "s1"))
	return engine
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
