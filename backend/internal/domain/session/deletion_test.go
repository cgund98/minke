package session

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/events"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

const (
	remove  = worktree.RemovalRemove
	discard = worktree.RemovalDiscard
	keep    = worktree.RemovalKeep
)

var (
	some    = worktree.Losses{Files: 2}
	nothing = worktree.Losses{}

	stopping = []string{"start deletion", "hold messages", "sandbox stop", "start removing"}
)

func removing(removal worktree.Removal) []string {
	return []string{"end agent", "sandbox delete", "worktree " + string(removal), "delete attachments", "delete agent settings", "delete session", "forget agent"}
}

// inDeletion runs a test in a bubble, with the session s1 and a service that has started.
func inDeletion(t *testing.T, test func(t *testing.T, w *world, s *Service)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		w := newWorld()
		w.sessions["s1"] = Session{ID: "s1", ProjectID: "work", Name: "one", Worktree: &worktree.Worktree{Folder: "/work/one", State: worktree.StateCreated}}
		w.sandboxes["s1"] = sandbox.Status{Phase: sandbox.PhaseRunning}
		s := w.restart(t)
		w.made()
		test(t, w, s)
	})
}

func (w *world) restart(t *testing.T) *Service {
	t.Helper()
	w.turns = worktree.NewTurns() // They are only in memory.
	s := w.service(t)
	require.NoError(t, s.Repair(t.Context()))
	s.ResumeDeletions()
	return s
}

func requireGone(t *testing.T, w *world, s *Service) {
	t.Helper()
	synctest.Wait()
	_, stored := w.stored("s1")
	assert.False(t, stored)
	assert.Nil(t, s.deletionOf("s1"))
	unblock, ok := w.turns.Block("s1")
	require.True(t, ok, "the turns are free again")
	unblock()
}

func TestDelete(t *testing.T) {
	for removal, want := range map[worktree.Removal][]string{
		remove:  append(append([]string{}, stopping...), removing(remove)...),
		discard: append([]string{"start deletion"}, removing(discard)...),
		keep:    append([]string{"start deletion"}, removing(keep)...),
	} {
		t.Run(string(removal), func(t *testing.T) {
			inDeletion(t, func(t *testing.T, w *world, s *Service) {
				t.Helper()
				require.NoError(t, s.Delete(t.Context(), "s1", removal))
				requireGone(t, w, s)
				assert.Equal(t, want, w.made())
				require.ErrorIs(t, s.Delete(t.Context(), "s1", removal), ErrNotFound)
			})
		})
	}
}

func TestDeleteWithoutASandbox(t *testing.T) {
	inDeletion(t, func(t *testing.T, w *world, s *Service) {
		t.Helper()
		w.change(func() { delete(w.sandboxes, "s1") })
		require.NoError(t, s.Delete(t.Context(), "s1", remove))
		requireGone(t, w, s)
	})
}

func TestDeleteAnswersBeforeTheWork(t *testing.T) {
	inDeletion(t, func(t *testing.T, w *world, s *Service) {
		t.Helper()
		held := make(chan struct{})
		w.hold["sandbox stop"] = held
		ctx, cancel := context.WithCancel(t.Context())
		require.NoError(t, s.Delete(ctx, "s1", remove))
		cancel() // A closed window must not leave half a session.
		synctest.Wait()

		listed, err := s.Sessions(t.Context())
		require.NoError(t, err)
		require.Len(t, listed, 1)
		assert.Equal(t, &Deletion{State: DeletionWorking}, listed[0].Deletion)

		_, err = s.Add(t.Context(), NewSession{ID: "s2", ProjectID: "work", Name: "two", BaseBranch: "main"})
		require.NoError(t, err, "nobody else waits for it")
		_, err = s.Add(t.Context(), NewSession{ID: "s3", ProjectID: "work", Name: "one", BaseBranch: "main"})
		require.ErrorIs(t, err, ErrNameTaken)

		require.NoError(t, s.Delete(t.Context(), "s1", discard), "a second one changes nothing")
		require.ErrorIs(t, s.Delete(t.Context(), "s1", keep), worktree.ErrInUse, "the folder may be gone in a moment")
		require.ErrorIs(t, s.CancelDeletion(t.Context(), "s1"), ErrNotCancelable)
		stored, _ := w.stored("s1")
		assert.Equal(t, remove, stored.Removal)

		close(held)
		requireGone(t, w, s)
	})
}

func TestNothingElseCanBeDoneDuringADeletion(t *testing.T) {
	inDeletion(t, func(t *testing.T, w *world, s *Service) {
		t.Helper()
		w.hold["sandbox stop"] = make(chan struct{})
		require.NoError(t, s.Delete(t.Context(), "s1", remove))
		synctest.Wait()
		archived := true
		_, change := s.Change(t.Context(), "s1", Changes{Archived: &archived})
		_, restore := s.RestoreWorktree(t.Context(), "s1")
		_, add := s.Add(t.Context(), NewSession{ID: "s1", ProjectID: "work", Name: "one", BaseBranch: "main"})
		for _, err := range []error{change, restore, add, s.CheckExists(t.Context(), "s1"), s.ControlSandbox(t.Context(), "s1", sandbox.CommandStart), s.SwitchSandbox(t.Context(), "s1", sandbox.RuntimeHost)} {
			require.ErrorIs(t, err, ErrDeleting)
		}
		assert.False(t, w.turns.TakeForAgent("s1"))
	})
}

func TestDeleteIsRefusedWhenSomethingWouldBeLost(t *testing.T) {
	inDeletion(t, func(t *testing.T, w *world, s *Service) {
		t.Helper()
		w.losses = []worktree.Losses{some}
		var losses *worktree.LossesError
		require.ErrorAs(t, s.Delete(t.Context(), "s1", remove), &losses)
		assert.Equal(t, some, losses.Losses)
		assert.Empty(t, w.made())
		assert.True(t, w.turns.TakeForAgent("s1"))
	})
}

func TestDeleteThatWasGivenUpEarlyChangesNothing(t *testing.T) {
	inDeletion(t, func(t *testing.T, w *world, s *Service) {
		t.Helper()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		require.ErrorIs(t, s.Delete(ctx, "s1", remove), context.Canceled)
		assert.Empty(t, w.made())
	})
}

// askedAboutChanges is a deletion during whose stop the agent has written something.
func askedAboutChanges(t *testing.T, test func(t *testing.T, w *world, s *Service)) {
	t.Helper()
	inDeletion(t, func(t *testing.T, w *world, s *Service) {
		t.Helper()
		w.losses = []worktree.Losses{nothing, some}
		require.NoError(t, s.Delete(t.Context(), "s1", remove))
		synctest.Wait()
		shown := s.deletionOf("s1")
		require.NotNil(t, shown.Problem)
		assert.Equal(t, Deletion{State: DeletionNeedsYou, CanCancel: true, Problem: &DeletionProblem{
			Kind: ProblemChanges, Message: shown.Problem.Message, Folder: "/work/one", Losses: some,
		}}, *shown)
		assert.Equal(t, stopping[:3], w.made(), "nothing is deleted")
		test(t, w, s)
	})
}

func TestChangesWhileStopping(t *testing.T) {
	t.Run("wait for the person", func(t *testing.T) {
		askedAboutChanges(t, func(t *testing.T, w *world, _ *Service) {
			t.Helper()

			time.Sleep(24 * time.Hour)
			assert.Empty(t, w.made())
		})
	})
	t.Run("are committed meanwhile", func(t *testing.T) {
		askedAboutChanges(t, func(t *testing.T, w *world, s *Service) {
			t.Helper()
			require.NoError(t, s.Delete(t.Context(), "s1", remove))
			requireGone(t, w, s)
		})
	})
	t.Run("are given up", func(t *testing.T) {
		askedAboutChanges(t, func(t *testing.T, w *world, s *Service) {
			t.Helper()
			require.NoError(t, s.Delete(t.Context(), "s1", discard))
			requireGone(t, w, s)
			assert.Equal(t, append([]string{"start removing"}, removing(discard)...), w.made())
		})
	})
	t.Run("are more when they are given up", func(t *testing.T) {
		askedAboutChanges(t, func(t *testing.T, w *world, s *Service) {
			t.Helper()
			more := worktree.Losses{Files: 6}
			w.losses = []worktree.Losses{more, more}
			var losses *worktree.LossesError
			require.ErrorAs(t, s.Delete(t.Context(), "s1", discard), &losses)
			synctest.Wait()
			shown := s.deletionOf("s1")
			assert.Equal(t, DeletionNeedsYou, shown.State)
			assert.True(t, shown.CanCancel)
			assert.Equal(t, more, shown.Problem.Losses)
			assert.Empty(t, w.made(), "nobody was told of these")

			require.NoError(t, s.Delete(t.Context(), "s1", discard))
			requireGone(t, w, s)
		})
	})
	t.Run("are found again by the next start", func(t *testing.T) {
		askedAboutChanges(t, func(t *testing.T, w *world, s *Service) {
			t.Helper()
			s.Close()
			w.change(func() { w.losses = []worktree.Losses{some} })
			next := w.restart(t)
			synctest.Wait()
			assert.Equal(t, DeletionNeedsYou, next.deletionOf("s1").State)
		})
	})
}

func TestCancelDeletion(t *testing.T) {
	askedAboutChanges(t, func(t *testing.T, w *world, s *Service) {
		t.Helper()
		subscription := w.bus.Subscribe()
		defer subscription.Close()
		require.NoError(t, s.CancelDeletion(t.Context(), "s1"))
		synctest.Wait()

		assert.Equal(t, DeletionChangedPayload{}, (<-subscription.Events()).Data)
		assert.Equal(t, []string{"cancel deletion", "create worktree"}, w.made())
		require.NoError(t, s.CheckExists(t.Context(), "s1"))
		listed, err := s.Sessions(t.Context())
		require.NoError(t, err)
		assert.Nil(t, listed[0].Deletion)
		require.True(t, w.turns.TakeForAgent("s1"))
		w.turns.EndForAgent("s1")
		require.ErrorIs(t, s.CancelDeletion(t.Context(), "s1"), ErrNotCancelable)
		require.ErrorIs(t, s.CancelDeletion(t.Context(), "s2"), ErrNotFound)

		time.Sleep(time.Hour)
		assert.Empty(t, w.made(), "the job has ended")
		require.NoError(t, s.Delete(t.Context(), "s1", remove), "it can begin again")
		requireGone(t, w, s)
	})
}

// Whoever is first wins: it is either an ordinary session with a sandbox, or gone.
func TestCancelAgainstGoingOn(t *testing.T) {
	askedAboutChanges(t, func(t *testing.T, w *world, s *Service) {
		t.Helper()
		canceled := make(chan error, 1)
		go func() { canceled <- s.CancelDeletion(t.Context(), "s1") }()
		again := s.Delete(t.Context(), "s1", discard)
		err := <-canceled
		time.Sleep(time.Hour)
		stored, there := w.stored("s1")
		if err != nil {
			if !errors.Is(err, ErrNotFound) { // The deletion may even have finished before.
				require.ErrorIs(t, err, ErrNotCancelable)
			}
			require.NoError(t, again)
			assert.False(t, there)
			return
		}
		if there { // Otherwise a new deletion has begun after the cancel.
			assert.False(t, stored.Deleting())
			assert.Contains(t, w.sandboxes, "s1")
		}
	})
}

// Each step fails once, or is cut off once. The next try finishes, in this Minke or the next.
func TestEveryStepCanBeRepeated(t *testing.T) {
	for _, step := range append(append([]string{}, stopping[1:]...), removing(remove)[:6]...) {
		t.Run("failed: "+step, func(t *testing.T) {
			inDeletion(t, func(t *testing.T, w *world, s *Service) {
				t.Helper()
				w.failing[step] = assert.AnError
				require.NoError(t, s.Delete(t.Context(), "s1", remove))
				synctest.Wait()
				assert.Equal(t, DeletionWorking, s.deletionOf("s1").State, "the first failure is nobody's business")
				w.change(func() { clear(w.failing) })
				time.Sleep(shortPauses[0])
				requireGone(t, w, s)
			})
		})
		t.Run("before a restart: "+step, func(t *testing.T) {
			inDeletion(t, func(t *testing.T, w *world, s *Service) {
				t.Helper()
				w.failing[step] = assert.AnError
				require.NoError(t, s.Delete(t.Context(), "s1", remove))
				synctest.Wait()
				s.Close()
				w.change(func() { clear(w.failing) })
				next := w.restart(t)
				requireGone(t, w, next)
			})
		})
	}
	for _, step := range []string{"sandbox stop", "end agent", "sandbox delete", "worktree remove"} {
		t.Run("cut off: "+step, func(t *testing.T) {
			inDeletion(t, func(t *testing.T, w *world, s *Service) {
				t.Helper()
				w.hold[step] = make(chan struct{})
				require.NoError(t, s.Delete(t.Context(), "s1", remove))
				synctest.Wait()
				began := time.Now()
				s.Close()
				assert.Zero(t, time.Since(began))
				w.change(func() { clear(w.hold) })
				next := w.restart(t)
				requireGone(t, w, next)
			})
		})
	}
}

func TestTriesGetRarer(t *testing.T) {
	inDeletion(t, func(t *testing.T, w *world, s *Service) {
		t.Helper()
		w.failing["worktree discard"] = &worktree.LeftoverError{Folder: "/work/..deleting-s1", Err: assert.AnError}
		require.NoError(t, s.Delete(t.Context(), "s1", discard))
		tried := func() int {
			synctest.Wait()
			count := 0
			for _, call := range w.made() {
				if call == "worktree discard" {
					count++
				}
			}
			return count
		}
		assert.Equal(t, 1, tried())
		time.Sleep(5*time.Second - 1)
		assert.Zero(t, tried())
		time.Sleep(time.Nanosecond)
		assert.Equal(t, 1, tried())
		assert.Equal(t, DeletionWorking, s.deletionOf("s1").State)
		time.Sleep(30 * time.Second)
		assert.Equal(t, 1, tried())
		shown := s.deletionOf("s1")
		assert.Equal(t, DeletionNeedsYou, shown.State)
		assert.False(t, shown.CanCancel)
		assert.Equal(t, ProblemWorktree, shown.Problem.Kind)
		assert.Equal(t, "/work/..deleting-s1", shown.Problem.Folder)
		time.Sleep(10 * time.Minute)
		assert.Equal(t, 2, tried())

		require.NoError(t, s.Delete(t.Context(), "s1", remove))
		assert.Equal(t, 1, tried(), "at once, and still with what the person has decided")
		assert.Equal(t, DeletionNeedsYou, s.deletionOf("s1").State)

		require.NoError(t, s.Delete(t.Context(), "s1", keep))
		requireGone(t, w, s)
		assert.Contains(t, w.made(), "worktree keep")
	})
}

func TestDeletionWaitsForTheRuntime(t *testing.T) {
	inDeletion(t, func(t *testing.T, w *world, s *Service) {
		t.Helper()
		w.down = true
		require.NoError(t, s.Delete(t.Context(), "s1", discard))
		synctest.Wait()
		assert.Equal(t, Deletion{State: DeletionWaiting}, *s.deletionOf("s1"))
		w.made()

		w.changes <- "s1" // It is still away, such as after our own try.
		time.Sleep(time.Minute)
		assert.Empty(t, w.made())
		time.Sleep(5 * time.Minute)
		assert.NotEmpty(t, w.made())
		assert.Equal(t, DeletionWaiting, s.deletionOf("s1").State, "that is no failure")

		w.change(func() { w.down = false })
		w.changes <- "s1"
		time.Sleep(changePause)
		requireGone(t, w, s)
	})
}

// Such as a Docker that was reset.
func TestDeleteWhatAnotherRuntimeHas(t *testing.T) {
	inDeletion(t, func(t *testing.T, w *world, s *Service) {
		t.Helper()
		w.failing["sandbox stop"] = sandbox.ErrOtherInstance
		require.NoError(t, s.Delete(t.Context(), "s1", remove))
		requireGone(t, w, s)
		assert.Equal(t, append(append([]string{}, stopping...), removing(remove)...), w.made())
	})
}

func TestGitHasItsOwnTimeToLook(t *testing.T) {
	inDeletion(t, func(t *testing.T, w *world, s *Service) {
		t.Helper()
		w.looking = 50 * time.Second
		require.NoError(t, s.Delete(t.Context(), "s1", remove))
		time.Sleep(time.Minute)
		requireGone(t, w, s)
	})
}

func TestProblemsOfTheWorktree(t *testing.T) {
	missing := &worktree.ConditionError{Status: worktree.Status{Condition: worktree.ConditionProjectMissing}}
	t.Run("the project comes back", func(t *testing.T) {
		inDeletion(t, func(t *testing.T, w *world, s *Service) {
			t.Helper()
			w.failing["worktree remove"] = missing
			require.NoError(t, s.Delete(t.Context(), "s1", remove))
			synctest.Wait()
			assert.Equal(t, DeletionNeedsYou, s.deletionOf("s1").State)
			assert.Equal(t, ProblemProjectMissing, s.deletionOf("s1").Problem.Kind)
			w.change(func() { clear(w.failing) })
			time.Sleep(5 * time.Minute)
			requireGone(t, w, s)
		})
	})
	t.Run("changes after the sandbox is gone", func(t *testing.T) {
		inDeletion(t, func(t *testing.T, w *world, s *Service) {
			t.Helper()
			w.failing["worktree remove"] = &worktree.LossesError{Losses: some}
			require.NoError(t, s.Delete(t.Context(), "s1", remove))
			synctest.Wait()
			shown := s.deletionOf("s1")
			assert.Equal(t, ProblemChanges, shown.Problem.Kind)
			assert.False(t, shown.CanCancel)
			require.ErrorIs(t, s.CancelDeletion(t.Context(), "s1"), ErrNotCancelable)
			require.NoError(t, s.Delete(t.Context(), "s1", discard))
			requireGone(t, w, s)
		})
	})
	t.Run("the folder that is left is named", func(t *testing.T) {
		for want, err := range map[string]error{"It took too long.": context.DeadlineExceeded, "no": &worktree.RefusedError{Reason: "no"}} {
			inDeletion(t, func(t *testing.T, w *world, s *Service) {
				t.Helper()
				w.failing["worktree remove"] = &worktree.LeftoverError{Folder: "/work/aside", Err: err}
				require.NoError(t, s.Delete(t.Context(), "s1", remove))
				time.Sleep(time.Minute)
				assert.Equal(t, &DeletionProblem{Kind: ProblemWorktree, Message: want, Folder: "/work/aside"}, s.deletionOf("s1").Problem)
			})
		}
	})
	t.Run("a folder that is kept, and that Git will not forget", func(t *testing.T) {
		inDeletion(t, func(t *testing.T, w *world, s *Service) {
			t.Helper()
			w.failing["worktree keep"] = &worktree.RefusedError{Reason: "no"}
			require.NoError(t, s.Delete(t.Context(), "s1", keep))
			requireGone(t, w, s)
		})
	})
}

func TestRepairGoesOnAfterAFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld()
		w.sessions["s1"], w.sessions["s2"] = Session{ID: "s1", ProjectID: "work", DeletionPhase: DeletionRemoving, Removal: remove}, Session{ID: "s2"}
		w.failing["sandbox delete"] = assert.AnError
		s := w.service(t)
		require.NoError(t, s.Repair(t.Context()))
		assert.Equal(t, []string{"start worktrees"}, w.made(), "nothing is deleted before the others have started")
		assert.False(t, w.turns.TakeForAgent("s1"), "no waiting message starts the agent")
		s.ResumeDeletions()
		synctest.Wait()
		assert.NotContains(t, w.sandboxes, "s1")
		_, err := s.Add(t.Context(), NewSession{ID: "s1", ProjectID: "work", Name: "one", BaseBranch: "main"})
		require.ErrorIs(t, err, ErrDeleting, "adding it again does not bring it back")
	})
}

func TestDeletionEvents(t *testing.T) {
	inDeletion(t, func(t *testing.T, w *world, s *Service) {
		t.Helper()
		subscription := w.bus.Subscribe()
		defer subscription.Close()
		w.down = true
		require.NoError(t, s.Delete(t.Context(), "s1", discard))
		synctest.Wait()
		next := func() events.Event { return <-subscription.Events() }
		first := next()
		assert.Equal(t, "s1", first.Subject)
		assert.Equal(t, DeletionChangedPayload{Deletion: &Deletion{State: DeletionWorking}}, first.Data)
		assert.Equal(t, DeletionChangedPayload{Deletion: &Deletion{State: DeletionWaiting}}, next().Data)
	})
}

func TestNoDeletionBeginsAfterClose(t *testing.T) {
	inDeletion(t, func(t *testing.T, w *world, s *Service) {
		t.Helper()
		s.Close()
		require.ErrorIs(t, s.Delete(t.Context(), "s1", discard), sandbox.ErrClosing)
		assert.Empty(t, w.made())
	})
}

func TestDeletingASessionLeavesTheProjectFolder(t *testing.T) {
	for _, removal := range []worktree.Removal{remove, discard, keep} {
		t.Run(string(removal), func(t *testing.T) {
			inDeletion(t, func(t *testing.T, w *world, s *Service) {
				t.Helper()
				w.change(func() {
					w.sessions["s1"] = Session{ID: "s1", ProjectID: "work", Name: "one", ProjectFolder: "/work"}
					w.losses = []worktree.Losses{some}
				})
				held := make(chan struct{})
				w.hold["sandbox delete"] = held
				require.NoError(t, s.Delete(t.Context(), "s1", removal))
				synctest.Wait()
				require.NoError(t, s.Delete(t.Context(), "s1", keep), "there is no folder to be too late for")
				require.ErrorIs(t, s.CancelDeletion(t.Context(), "s1"), ErrNotCancelable)

				// A crash changes nothing about it.
				s.Close()
				w.change(func() { delete(w.hold, "sandbox delete") })
				w.made()
				s = w.restart(t)
				requireGone(t, w, s)
				assert.Equal(t, []string{
					"start worktrees", "end agent", "sandbox delete", "forget the folder", "delete attachments", "delete agent settings", "delete session", "forget agent",
				}, w.made())
				assert.Len(t, w.losses, 1, "nobody asks what would be lost")
			})
		})
	}
}
