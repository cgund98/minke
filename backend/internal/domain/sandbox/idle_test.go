package sandbox

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type nothing struct{ Connection }

func (nothing) Close() error { return nil }

func newVMWorld() *world {
	w := newWorld()
	w.name = RuntimeMicroVM
	return w
}

func TestAnIdleVMStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newVMWorld()
		service := w.start(t)
		defer service.Close(context.Background())
		require.NoError(t, service.Create(t.Context(), "s"))
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		assert.True(t, w.isProtected())

		// A program that runs holds it, however long.
		release := make(chan struct{})
		w.runtime.mu.Lock()
		w.runtime.exit = func(string) (string, int, <-chan struct{}) { return "", 0, release }
		w.runtime.mu.Unlock()
		program, err := service.StartProcess(t.Context(), "s", "p", Command{Args: []string{"x"}})
		require.NoError(t, err)
		time.Sleep(3 * time.Hour)
		assert.Equal(t, PhaseRunning, phase(t, service))
		close(release)
		<-program.Done()

		// So does a connection.
		time.Sleep(idleVMTimeout - time.Minute)
		row := w.repository.row("s")
		ref := Ref{Owner: "me", ID: "s", Generation: row.Generation}
		w.runtime.setDial(func() (Connection, error) { return nothing{}, nil })
		connection, err := service.backends[RuntimeMicroVM].processes.dial(t.Context(), ref, 1)
		require.NoError(t, err)
		time.Sleep(3 * time.Hour)
		assert.Equal(t, PhaseRunning, phase(t, service))
		require.NoError(t, connection.Close())
		require.NoError(t, connection.Close(), "counts once")

		// A message counts, also before its program runs.
		time.Sleep(idleVMTimeout - time.Minute)
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		time.Sleep(idleVMTimeout - time.Minute)
		assert.Equal(t, PhaseRunning, phase(t, service))

		time.Sleep(2 * time.Minute)
		assert.Equal(t, PhaseStopped, phase(t, service))
		status, err := service.Status("s")
		require.NoError(t, err)
		assert.Equal(t, CauseIdle, status.StopCause)
		assert.Nil(t, status.Failure)
		assert.False(t, w.isProtected())
		_, err = service.StartProcess(t.Context(), "s", "p", Command{Args: []string{"x"}})
		require.ErrorIs(t, err, ErrNotOpen)

		// It stays so, and the next message brings it back.
		time.Sleep(time.Hour)
		status, err = service.Status("s")
		require.NoError(t, err)
		assert.Equal(t, CauseIdle, status.StopCause)
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		assert.Equal(t, PhaseRunning, phase(t, service))
		assert.True(t, w.isProtected())
	})
}

func TestShellsAndTheIdleStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newVMWorld()
		service := w.start(t)
		defer service.Close(context.Background())
		require.NoError(t, service.Create(t.Context(), "s"))
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		release := make(chan struct{})
		defer close(release)
		w.runtime.mu.Lock()
		w.runtime.exit = func(string) (string, int, <-chan struct{}) { return "", 0, release }
		w.runtime.mu.Unlock()
		time.Sleep(idleVMTimeout - time.Minute)
		shell, err := service.StartProcess(t.Context(), "s", "p", Command{Terminal: &TerminalSize{Columns: 80, Rows: 24}})
		require.NoError(t, err)
		time.Sleep(idleVMTimeout - time.Minute)
		assert.Equal(t, PhaseRunning, phase(t, service), "opening one counts")

		_, err = shell.Stdin().Write([]byte("x"))
		require.NoError(t, err)
		time.Sleep(idleVMTimeout - time.Minute)
		assert.Equal(t, PhaseRunning, phase(t, service), "typing counts")

		w.runtime.runsCommand.Store(true)
		time.Sleep(3 * time.Hour)
		assert.Equal(t, PhaseRunning, phase(t, service), "a command that it runs is not cut off")

		w.runtime.runsCommand.Store(false)
		time.Sleep(2 * idleVMTimeout)
		assert.Equal(t, PhaseStopped, phase(t, service), "a forgotten shell does not hold it")
		assert.True(t, shell.SandboxStopped())
	})
}

func TestAnIdleContainerGoesOn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld()
		service := w.start(t)
		defer service.Close(context.Background())
		require.NoError(t, service.Create(t.Context(), "s"))
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		time.Sleep(10 * time.Hour)
		assert.Equal(t, PhaseRunning, phase(t, service))
	})
}

func TestAFolderThatCannotBeProtectedKeepsItFromStarting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newVMWorld()
		w.protectErr = assert.AnError
		service := w.start(t)
		defer service.Close(context.Background())
		require.NoError(t, service.Create(t.Context(), "s"))
		require.ErrorIs(t, service.Do(t.Context(), "s", CommandStart), assert.AnError)
		assert.Equal(t, PhaseFailed, phase(t, service))
		for _, facts := range w.runtime.sandboxes {
			assert.Equal(t, StateStopped, facts.State)
		}
	})
}

// A new sandbox of the session needs them, so only the end of the session takes them.
func TestVolumesGoWithTheSession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newVMWorld()
		w.runtime.sandboxes[Ref{Owner: "me", ID: "gone", Generation: 4}] = Facts{Ref: Ref{Owner: "me", ID: "gone", Generation: 4}}
		service := w.start(t)
		defer service.Close(context.Background())
		synctest.Wait()
		assert.Equal(t, []string{"gone"}, w.runtime.volumesRemoved)
		require.NoError(t, service.Create(t.Context(), "s"))
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		require.NoError(t, service.Do(t.Context(), "s", CommandRebuild))
		require.NoError(t, service.Do(t.Context(), "s", CommandStop))
		assert.Equal(t, []string{"gone"}, w.runtime.volumesRemoved)
		require.NoError(t, service.Do(t.Context(), "s", CommandDelete))
		assert.Equal(t, []string{"gone", "s"}, w.runtime.volumesRemoved)
	})
}

func TestAnUnavailableRuntimeSaysWhy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newVMWorld()
		w.runtime.setBefore(func(context.Context, string) error { return assert.AnError })
		service := w.start(t)
		defer service.Close(context.Background())
		require.NoError(t, service.Create(t.Context(), "s"))
		assert.Equal(t, PhaseUnavailable, phase(t, service))
		status, err := service.Status("s")
		require.NoError(t, err)
		assert.Equal(t, assert.AnError.Error(), status.Reason)
		assert.Equal(t, assert.AnError.Error(), service.Runtimes()[RuntimeMicroVM].Reason)
	})
}

// A message that comes while an idle VM stops cuts the stop off.
func TestAMessageDuringAnIdleStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newVMWorld()
		service := w.start(t)
		defer service.Close(context.Background())
		require.NoError(t, service.Create(t.Context(), "s"))
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		ref := w.runtime.refs()[0]
		cutOff := false
		w.runtime.setBefore(func(ctx context.Context, method string) error {
			if method != "Stop" || cutOff {
				return nil
			}
			cutOff = true
			<-ctx.Done()
			_ = w.runtime.change(ref, func(facts *Facts) { facts.State = StateMustStop })
			return ctx.Err()
		})
		time.Sleep(idleVMTimeout + time.Minute)
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		assert.True(t, cutOff)
		assert.Equal(t, PhaseRunning, phase(t, service))
		assert.True(t, w.isProtected())
	})
}

func TestAFolderStaysProtectedWhileSomethingMayRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newVMWorld()
		service := w.start(t)
		defer service.Close(context.Background())
		require.NoError(t, service.Create(t.Context(), "s"))
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		change := func(state State) {
			require.NoError(t, w.runtime.change(w.runtime.refs()[0], func(facts *Facts) { facts.State = state }))
			service.find("s").hint()
		}
		change(StateMustStop)
		assert.Equal(t, PhaseStopped, phase(t, service))
		assert.True(t, w.isProtected())
		change(StateStopped)
		assert.Equal(t, PhaseStopped, phase(t, service))
		assert.False(t, w.isProtected())
	})
}

func TestAnotherReasonIsShown(t *testing.T) {
	b := &backend{}
	assert.True(t, b.setHealth(Info{}, errors.New("not installed")))
	since := b.Health().Since
	assert.False(t, b.setHealth(Info{}, errors.New("not installed")))
	assert.True(t, b.setHealth(Info{}, errors.New("the wrong file")))
	assert.Equal(t, "the wrong file", b.Health().Reason)
	assert.Equal(t, since, b.Health().Since)
	b.setHealth(Info{}, fmt.Errorf("%w: %w", ErrUnavailable, errors.New("Docker is off")))
	assert.Equal(t, "Docker is off", b.Health().Reason, "people read it")
}
