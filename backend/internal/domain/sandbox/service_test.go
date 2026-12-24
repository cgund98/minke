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

// block makes one method wait until it is canceled or released.
func block(method string) (before func(context.Context, string) error, release func()) {
	gate := make(chan struct{})
	return func(ctx context.Context, called string) error {
		if called != method {
			return nil
		}
		select {
		case <-gate:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}, func() { close(gate) }
}

func async(f func() error) <-chan error {
	result := make(chan error, 1)
	go func() { result <- f() }()
	return result
}

func TestStartStopDelete(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld("install")
		service := w.start(t)
		require.NoError(t, service.Create(t.Context(), "s"))
		synctest.Wait()
		assert.Equal(t, PhaseStopped, phase(t, service))

		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		assert.Equal(t, PhaseRunning, phase(t, service))
		require.NoError(t, service.Do(t.Context(), "s", CommandStop))
		assert.Equal(t, PhaseStopped, phase(t, service))
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		assert.Equal(t, []string{"install"}, w.runtime.ran(), "setup counts for the files it wrote to")

		require.NoError(t, service.Do(t.Context(), "s", CommandDelete))
		_, err := service.Status("s")
		require.ErrorIs(t, err, ErrNoRecord)
		assert.Empty(t, w.runtime.refs())
		service.Close(t.Context())
	})
}

func TestStopReplacesAStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld()
		service := w.start(t)
		require.NoError(t, service.Create(t.Context(), "s"))
		// The start takes a while to give up, so the stop has to wait.
		gaveUp := make(chan struct{})
		w.runtime.setBefore(func(ctx context.Context, called string) error {
			if called != "Create" {
				return nil
			}
			<-ctx.Done()
			<-gaveUp
			return ctx.Err()
		})
		started := async(func() error { return service.Do(t.Context(), "s", CommandStart) })
		synctest.Wait()

		// The page that asked goes away; the stop happens all the same.
		ctx, leave := context.WithCancel(t.Context())
		stopped := async(func() error { return service.Do(ctx, "s", CommandStop) })
		synctest.Wait()
		leave()
		require.ErrorIs(t, <-stopped, context.Canceled)
		close(gaveUp)
		require.ErrorIs(t, <-started, ErrReplaced)
		synctest.Wait()
		assert.Equal(t, PhaseStopped, phase(t, service))
		assert.Nil(t, w.repository.row("s").Operation)
		service.Close(t.Context())
	})
}

func TestStartingIsWhatIsBeingBroughtUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld("install")
		before, release := block("Create")
		service := w.start(t)
		require.NoError(t, service.Create(t.Context(), "s"))
		synctest.Wait()
		assert.Empty(t, service.Starting())
		w.runtime.setBefore(before)
		started := async(func() error { return service.Do(t.Context(), "s", CommandStart) })
		synctest.Wait()
		assert.Equal(t, []string{"s"}, service.Starting())
		release()
		require.NoError(t, <-started)
		assert.Empty(t, service.Starting())
		service.Close(t.Context())
	})
}

func TestAStartAfterAStopRuns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld()
		service := w.start(t)
		require.NoError(t, service.Create(t.Context(), "s"))
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		before, release := block("Stop")
		w.runtime.setBefore(before)
		stopped := async(func() error { return service.Do(t.Context(), "s", CommandStop) })
		synctest.Wait()
		started := async(func() error { return service.Do(t.Context(), "s", CommandStart) })
		synctest.Wait()
		release()
		require.NoError(t, <-stopped)
		require.NoError(t, <-started)
		assert.Equal(t, PhaseRunning, phase(t, service))
		service.Close(t.Context())
	})
}

func TestAFailedSetupWaitsForTryAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld("first", "second")
		fixed := false
		w.runtime.exit = func(command string) (string, int, <-chan struct{}) {
			if command == "second" && !fixed {
				return "no network", 7, nil
			}
			return "", 0, nil
		}
		service := w.start(t)
		require.NoError(t, service.Create(t.Context(), "s"))

		var failure *Failure
		require.ErrorAs(t, service.Do(t.Context(), "s", CommandStart), &failure)
		assert.Equal(t, 7, failure.ExitCode)
		assert.Equal(t, "no network", failure.Log)
		assert.Equal(t, PhaseSetupFailed, phase(t, service))
		_, err := service.StartProcess(t.Context(), "s", "terminal", Command{Args: []string{"sh"}})
		require.NoError(t, err, "a terminal can open")

		require.NoError(t, service.Do(t.Context(), "s", CommandStop))
		require.ErrorAs(t, service.Do(t.Context(), "s", CommandStart), &failure, "a message does not run it again")
		w.runtime.mu.Lock()
		fixed = true
		w.runtime.mu.Unlock()
		require.NoError(t, service.Do(t.Context(), "s", CommandRetry))
		assert.Equal(t, []string{"first", "second", "sh", "second"}, w.runtime.ran())
		service.Close(t.Context())
	})
}

func TestStopEndsASetupCommand(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld("install")
		w.runtime.exit = func(string) (string, int, <-chan struct{}) { return "", 0, t.Context().Done() }
		service := w.start(t)
		require.NoError(t, service.Create(t.Context(), "s"))
		started := async(func() error { return service.Do(t.Context(), "s", CommandStart) })
		synctest.Wait()
		assert.Equal(t, PhaseSettingUp, phase(t, service))
		require.NoError(t, service.Do(t.Context(), "s", CommandStop))
		require.ErrorIs(t, <-started, ErrReplaced)
		assert.Contains(t, w.runtime.kills[1], "setup-", "the command's whole tree is ended")
		service.Close(t.Context())
	})
}

func TestAFailedRebuildKeepsTheOldSandbox(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld()
		service := w.start(t)
		require.NoError(t, service.Create(t.Context(), "s"))
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		broken := errors.New("no image")
		w.runtime.setBefore(func(_ context.Context, method string) error {
			if method == "Create" {
				return broken
			}
			return nil
		})
		require.ErrorIs(t, service.Do(t.Context(), "s", CommandRebuild), broken)
		assert.Equal(t, PhaseRunning, phase(t, service))

		w.runtime.setBefore(nil)
		require.NoError(t, service.Do(t.Context(), "s", CommandRebuild))
		assert.Equal(t, []Ref{{Owner: "me", ID: "s", Generation: 2}}, w.runtime.refs())
		service.Close(t.Context())
	})
}

// After a crash in any runtime call of any command, the next start leaves nothing
// unfinished, at most one sandbox, and no process of the earlier Minke.
func TestCrashAnywhere(t *testing.T) {
	methods := []string{"Probe", "Create", "Start", "Stop", "Remove", "Inspect", "List", "KillProcesses"}
	for _, kind := range []CommandKind{CommandStart, CommandStop, CommandRestart, CommandRebuild, CommandDelete} {
		for _, method := range methods {
			t.Run(string(kind)+" "+method, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					w := newWorld()
					service := w.start(t)
					require.NoError(t, service.Create(t.Context(), "s"))
					if kind != CommandStart {
						require.NoError(t, service.Do(t.Context(), "s", CommandStart))
					}
					synctest.Wait()
					before, _ := block(method)
					w.runtime.setBefore(before)
					done := async(func() error { return service.Do(t.Context(), "s", kind) })
					synctest.Wait()
					crash(service)
					t.Log("the command ended with", <-done) // Whatever that is, the next start repairs it.

					w.runtime.setBefore(nil)
					next := w.start(t)
					time.Sleep(time.Second)
					synctest.Wait()
					if _, stored := w.repository.rows["s"]; !stored {
						assert.Equal(t, CommandDelete, kind)
						assert.Empty(t, w.runtime.refs())
						next.Close(t.Context())
						return
					}
					assert.Nil(t, w.repository.row("s").Operation)
					require.NoError(t, next.WaitRecovered(t.Context(), "s"))
					require.NoError(t, next.Do(t.Context(), "s", CommandRetry))
					assert.Len(t, w.runtime.refs(), 1)
					next.Close(t.Context())
				})
			})
		}
	}
}

func TestAnOutageIsNotAStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld()
		service := w.start(t)
		require.NoError(t, service.Create(t.Context(), "s"))
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		synctest.Wait()

		w.runtime.setBefore(func(context.Context, string) error { return ErrUnavailable })
		require.ErrorIs(t, service.Do(t.Context(), "s", CommandRestart), ErrUnavailable)
		time.Sleep(2 * probeInterval)
		assert.Equal(t, PhaseUnavailable, phase(t, service))
		assert.NotNil(t, w.repository.row("s").Seen, "it is not forgotten")

		// Another daemon does not know the sandbox. That does not mean it is gone.
		w.runtime.mu.Lock()
		w.runtime.instance, w.runtime.before = "two", nil
		w.runtime.mu.Unlock()
		time.Sleep(2 * probeInterval)
		assert.Equal(t, PhaseUnavailable, phase(t, service))
		require.ErrorIs(t, service.Do(t.Context(), "s", CommandStart), ErrOtherInstance)
		status, err := service.Status("s")
		require.NoError(t, err)
		assert.True(t, status.Elsewhere)
		service.Close(t.Context())
	})
}

func TestASandboxOfAnotherDaemonCanBeGivenUp(t *testing.T) {
	for _, kind := range []CommandKind{CommandRebuild, CommandDelete} {
		t.Run(string(kind), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld("make")
				service := w.start(t)
				require.NoError(t, service.Create(t.Context(), "s"))
				require.NoError(t, service.Do(t.Context(), "s", CommandStart))
				synctest.Wait()
				w.runtime.mu.Lock()
				w.runtime.instance, w.runtime.sandboxes = "two", map[Ref]Facts{}
				w.runtime.mu.Unlock()
				require.NoError(t, service.Do(t.Context(), "s", kind))
				if kind == CommandDelete {
					assert.Empty(t, w.repository.rows)
				} else {
					assert.Equal(t, "two", w.repository.row("s").Instance)
					assert.Len(t, w.runtime.refs(), 1)
					assert.Equal(t, []string{"make", "make"}, w.runtime.ran(), "the new one is set up too")
					require.NoError(t, service.Do(t.Context(), "s", CommandStart))
				}
				service.Close(t.Context())
			})
		})
	}
}

func TestCloseStopsWhatRunsWithinItsTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld()
		service := w.start(t)
		require.NoError(t, service.Create(t.Context(), "s"))
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		synctest.Wait()
		before, _ := block("Stop")
		w.runtime.setBefore(before)
		begin := time.Now()
		service.Close(t.Context())
		assert.LessOrEqual(t, time.Since(begin), 3*time.Second)
		assert.Equal(t, CommandStop, w.repository.row("s").Operation.Kind, "the next start finishes it")
		require.ErrorIs(t, service.Do(t.Context(), "s", CommandStart), ErrClosing)
	})
}

func TestCloseDoesNotWaitForAProgramThatHangsAtItsStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld()
		service := w.start(t)
		require.NoError(t, service.Create(t.Context(), "s"))
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		synctest.Wait()
		before, _ := block("Exec")
		w.runtime.setBefore(before)
		started := async(func() error {
			_, err := service.StartProcess(t.Context(), "s", "p", Command{Args: []string{"claude"}})
			return err
		})
		synctest.Wait()
		begin := time.Now()
		service.Close(t.Context())
		assert.LessOrEqual(t, time.Since(begin), 3*time.Second)
		require.Error(t, <-started)
	})
}

func TestOrphansAreRemoved(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld()
		orphan, foreign := Ref{Owner: "me", ID: "old", Generation: 1}, Ref{Owner: "them", ID: "s", Generation: 1}
		w.runtime.sandboxes[orphan] = Facts{Ref: orphan}
		w.runtime.sandboxes[foreign] = Facts{Ref: foreign}
		service := w.start(t)
		synctest.Wait()
		assert.Equal(t, []Ref{foreign}, w.runtime.refs())
		service.Close(t.Context())
	})
}

func TestSubscribersLearnOfChanges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		service := newWorld().start(t)
		require.NoError(t, service.Create(t.Context(), "s"))
		changes := service.Subscribe()
		defer changes.Close()
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		<-changes.Wake()
		assert.Equal(t, []string{"s"}, changes.Take(), "many changes are one entry")
		service.Close(t.Context())
	})
}
