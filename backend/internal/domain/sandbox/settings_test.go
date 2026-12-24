package sandbox

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var discard = slog.New(slog.DiscardHandler)

func TestAStartAppliesChangedSettings(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld("install")
		service := w.start(t)
		require.NoError(t, service.Create(t.Context(), "s"))
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		assert.Equal(t, []Ref{{Owner: "me", ID: "s", Generation: 1}}, w.runtime.refs(), "nothing has changed")

		// Also while the sandbox runs, as it does between two agents.
		w.configure(func(w *world) { w.spec.MemoryMB = 8192 })
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		second := Ref{Owner: "me", ID: "s", Generation: 2}
		assert.Equal(t, []Ref{second}, w.runtime.refs())
		assert.Equal(t, 8192, w.runtime.specs[second].MemoryMB)
		assert.Equal(t, []string{"install", "install"}, w.runtime.ran(), "the new files need the setup too")

		require.NoError(t, service.Do(t.Context(), "s", CommandStop))
		w.configure(func(w *world) { w.setup = []string{"other"} })
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		assert.Equal(t, 3, w.runtime.refs()[0].Generation)
		assert.Equal(t, []string{"install", "install", "other"}, w.runtime.ran())
		service.Close(t.Context())
	})
}

func TestChangedSettingsWaitForARunningProgram(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld()
		end := make(chan struct{})
		w.runtime.exit = func(string) (string, int, <-chan struct{}) { return "", 0, end }
		service := w.start(t)
		require.NoError(t, service.Create(t.Context(), "s"))
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		agent, err := service.StartProcess(t.Context(), "s", "agent", Command{Args: []string{"claude"}})
		require.NoError(t, err)

		w.configure(func(w *world) { w.spec.Image = "app:2" })
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		assert.Equal(t, 1, w.runtime.refs()[0].Generation, "the agent goes on")

		close(end)
		<-agent.Done()
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		assert.Equal(t, 2, w.runtime.refs()[0].Generation)
		service.Close(t.Context())
	})
}

func TestChangedSettingsDoNotWaitForAShell(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld()
		agentEnds, shellEnds := make(chan struct{}), make(chan struct{})
		w.runtime.exit = func(command string) (string, int, <-chan struct{}) {
			if command == "shell" {
				return "", 0, shellEnds
			}
			return "", 0, agentEnds
		}
		service := w.start(t)
		require.NoError(t, service.Create(t.Context(), "s"))
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		shell, err := service.StartProcess(t.Context(), "s", "shell", Command{Terminal: &TerminalSize{Columns: 80, Rows: 24}})
		require.NoError(t, err)
		agent, err := service.StartProcess(t.Context(), "s", "agent", Command{Args: []string{"claude"}})
		require.NoError(t, err)

		w.configure(func(w *world) { w.spec.Image = "app:2" })
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		assert.Equal(t, 1, w.runtime.refs()[0].Generation, "the agent goes on")
		assert.False(t, shell.SandboxStopped())

		close(agentEnds)
		<-agent.Done()
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		assert.Equal(t, 2, w.runtime.refs()[0].Generation, "the shell does not hold it back")
		assert.True(t, shell.SandboxStopped(), "a program in the new one does not count")
		close(shellEnds)
		<-shell.Done()
		service.Close(t.Context())
	})
}

func TestUnreadableSettingsStopAStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld()
		service := w.start(t)
		require.NoError(t, service.Create(t.Context(), "s"))
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))

		broken := errors.New("line 3 is wrong")
		w.configure(func(w *world) { w.planErr = broken })
		require.ErrorIs(t, service.Do(t.Context(), "s", CommandStart), broken)
		status, err := service.Status("s")
		require.NoError(t, err)
		assert.Equal(t, "line 3 is wrong", status.Failure.Message)

		w.configure(func(w *world) { w.planErr = nil })
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		status, err = service.Status("s")
		require.NoError(t, err)
		assert.Nil(t, status.Failure)
		assert.Equal(t, 1, w.runtime.refs()[0].Generation, "the sandbox was never touched")
		service.Close(t.Context())
	})
}

func TestTheImageIsCheckedOnceBeforeTheSetup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld("install")
		w.spec.Checks = []Check{{Args: []string{"git"}, Missing: "The image needs git."}}
		code := 127
		w.runtime.exit = func(command string) (string, int, <-chan struct{}) {
			if command == "git" {
				return "not found", code, nil
			}
			return "", 0, nil
		}
		service := w.start(t)
		require.NoError(t, service.Create(t.Context(), "s"))
		var failure *Failure
		require.ErrorAs(t, service.Do(t.Context(), "s", CommandStart), &failure)
		assert.Equal(t, StageCheck, failure.Stage)
		assert.Equal(t, "The image needs git.", failure.Message)
		assert.Equal(t, "not found", failure.Log)
		assert.Equal(t, PhaseSetupFailed, phase(t, service))

		w.runtime.mu.Lock()
		code = 0
		w.runtime.mu.Unlock()
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		require.NoError(t, service.Do(t.Context(), "s", CommandRestart))
		assert.Equal(t, []string{"git", "git", "install"}, w.runtime.ran())
		service.Close(t.Context())
	})
}

// A runtime that is away stops its own sandboxes only.
func TestRuntimesFailApart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld()
		host := newFakeRuntime()
		service := NewService(Options{
			Owner: "me", Repository: w.repository, Workspace: w, Logger: discard,
			Runtimes: map[RuntimeName]Runtime{RuntimeDocker: w.runtime, RuntimeHost: host},
		})
		require.NoError(t, service.Start(t.Context()))
		require.NoError(t, service.Create(t.Context(), "contained"))
		w.configure(func(w *world) { w.name = RuntimeHost })
		require.NoError(t, service.Create(t.Context(), "s"))
		for _, id := range []string{"contained", "s"} {
			require.NoError(t, service.Do(t.Context(), id, CommandStart))
		}
		assert.Len(t, w.runtime.refs(), 1)
		assert.Len(t, host.refs(), 1)
		synctest.Wait()

		w.runtime.setBefore(func(context.Context, string) error { return ErrUnavailable })
		require.ErrorIs(t, service.Do(t.Context(), "contained", CommandRestart), ErrUnavailable)
		time.Sleep(2 * probeInterval)
		status, err := service.Status("contained")
		require.NoError(t, err)
		assert.Equal(t, PhaseUnavailable, status.Phase)
		assert.Equal(t, RuntimeDocker, status.Runtime)
		assert.Equal(t, PhaseRunning, phase(t, service))
		service.Close(t.Context())
	})
}

func TestOutOfMemoryIsACauseOfItsOwn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld()
		service := w.start(t)
		require.NoError(t, service.Create(t.Context(), "s"))
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		require.NoError(t, w.runtime.change(w.runtime.refs()[0], func(facts *Facts) {
			facts.State, facts.OutOfMemory = StateStopped, true
		}))
		time.Sleep(lookInterval + time.Second)
		synctest.Wait()
		status, err := service.Status("s")
		require.NoError(t, err)
		assert.Equal(t, PhaseStopped, status.Phase)
		assert.Equal(t, CauseMemory, status.StopCause)
		service.Close(t.Context())
	})
}

func TestAReplacedFileTakesARestartAndNoNewSandbox(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld("make")
		mounts := func(file string) func(*world) {
			return func(w *world) { w.spec.Mounts = []Mount{{Source: "/token", Target: "/minke/token", File: file}} }
		}
		w.configure(mounts("1"))
		service := w.start(t)
		require.NoError(t, service.Create(t.Context(), "s"))
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		boot := w.repository.row("s").Seen.Boot
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		assert.Equal(t, boot, w.repository.row("s").Seen.Boot)

		w.configure(mounts("2"))
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		row := w.repository.row("s")
		assert.NotEqual(t, boot, row.Seen.Boot)
		assert.Equal(t, 1, row.Generation)
		assert.Equal(t, []string{"make"}, w.runtime.ran(), "what was set up is still there")
		service.Close(t.Context())
	})
}

func TestTheSameImageFromAnotherFileChangesNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld()
		w.spec.ImageArchive = "/a.tar"
		service := w.start(t)
		require.NoError(t, service.Create(t.Context(), "s"))
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		w.configure(func(w *world) { w.spec.ImageArchive = "/b.tar" })
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		assert.Equal(t, 1, w.runtime.refs()[0].Generation)

		w.configure(func(w *world) { w.spec.Image = "another" })
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		require.Equal(t, 2, w.runtime.refs()[0].Generation)
		assert.Equal(t, "/b.tar", w.runtime.specs[w.runtime.refs()[0]].ImageArchive)
		service.Close(t.Context())
	})
}
