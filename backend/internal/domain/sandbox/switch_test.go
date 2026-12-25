package sandbox

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestASessionSwitchesToAnotherSandbox(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld("install")
		service := w.start(t)
		w.add(t, service)
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		before := w.ref()

		require.NoError(t, service.Switch(t.Context(), "s", RuntimeMicroVM))
		assert.Equal(t, PhaseRunning, phase(t, service))
		status, err := service.Status("s")
		require.NoError(t, err)
		assert.Equal(t, RuntimeMicroVM, status.Runtime)
		assert.NotEqual(t, before.ID, w.ref().ID, "another sandbox has another ID")
		assert.Empty(t, w.runtime.refs())
		assert.Equal(t, []Ref{w.ref()}, w.other.refs())
		assert.Equal(t, []string{"install"}, w.other.ran(), "the new one is set up")
		assert.Equal(t, []RuntimeName{RuntimeMicroVM}, w.moves)
		_, err = service.StartProcess(t.Context(), "s", "p", Command{Args: []string{"sh"}})
		require.NoError(t, err)
		assert.Equal(t, []string{"install", "sh"}, w.other.ran())
		service.Close(t.Context())

		next := w.start(t)
		require.NoError(t, next.Do(t.Context(), "s", CommandStart))
		assert.Equal(t, []Ref{w.ref()}, w.other.refs(), "it is the same one after a restart of Minke")
		next.Close(t.Context())
	})
}

func TestASwitchToTheSameRuntimeOnlyStarts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld()
		service := w.start(t)
		w.add(t, service)
		before := w.ref()
		require.NoError(t, service.Switch(t.Context(), "s", RuntimeDocker))
		assert.Equal(t, PhaseRunning, phase(t, service))
		assert.Equal(t, before, w.ref())
		assert.Empty(t, w.moves)
		service.Close(t.Context())
	})
}

func TestAFailedSwitchKeepsTheOldSandbox(t *testing.T) {
	broken := errors.New("no image")
	for name, breakIt := range map[string]func(w *world){
		"the image is missing": func(w *world) {
			w.other.setBefore(func(_ context.Context, method string) error {
				if method == "Create" {
					return broken
				}
				return nil
			})
		},
		"the runtime does not answer": func(w *world) {
			w.other.setBefore(func(context.Context, string) error { return broken })
		},
		"the settings cannot be used":      func(w *world) { w.configure(func(w *world) { w.planErr = broken }) },
		"the conversation cannot be moved": func(w *world) { w.configure(func(w *world) { w.moveErr = broken }) },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld()
				service := w.start(t)
				w.add(t, service)
				require.NoError(t, service.Do(t.Context(), "s", CommandStart))
				synctest.Wait()
				before := w.ref()
				breakIt(w)
				require.ErrorIs(t, service.Switch(t.Context(), "s", RuntimeMicroVM), broken)

				w.other.setBefore(nil)
				w.configure(func(w *world) { w.planErr, w.moveErr = nil, nil })
				status, err := service.Status("s")
				require.NoError(t, err)
				assert.Equal(t, RuntimeDocker, status.Runtime)
				assert.Nil(t, status.Failure, "nothing is wrong with the old one")
				assert.Equal(t, []Ref{before}, w.runtime.refs())
				assert.Empty(t, w.other.refs())
				require.NoError(t, service.Do(t.Context(), "s", CommandStart))
				service.Close(t.Context())
			})
		})
	}
}

func TestASessionCanLeaveARuntimeThatDoesNotAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld()
		service := w.start(t)
		w.add(t, service)
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		synctest.Wait()
		w.runtime.setBefore(func(context.Context, string) error { return ErrUnavailable })
		require.ErrorIs(t, service.Do(t.Context(), "s", CommandRestart), ErrUnavailable)
		time.Sleep(2 * probeInterval)
		assert.Equal(t, PhaseUnavailable, phase(t, service))

		require.NoError(t, service.Switch(t.Context(), "s", RuntimeMicroVM))
		assert.Equal(t, PhaseRunning, phase(t, service))
		assert.Len(t, w.runtime.refs(), 1, "nobody could remove it")
		w.runtime.setBefore(nil)
		time.Sleep(2 * probeInterval)
		synctest.Wait()
		assert.Empty(t, w.runtime.refs(), "it goes when the runtime is back")
		service.Close(t.Context())
	})
}

func TestAStopReplacesASwitch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld()
		service := w.start(t)
		w.add(t, service)
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		before, _ := block("Create")
		w.other.setBefore(before)
		switched := async(func() error { return service.Switch(t.Context(), "s", RuntimeMicroVM) })
		synctest.Wait()
		assert.Equal(t, []string{"s"}, service.Starting())
		require.NoError(t, service.Do(t.Context(), "s", CommandStop))
		require.ErrorIs(t, <-switched, ErrReplaced)
		assert.Equal(t, PhaseStopped, phase(t, service))
		assert.Equal(t, RuntimeDocker, w.repository.row("s").Runtime)
		assert.Empty(t, w.other.refs())
		service.Close(t.Context())
	})
}
