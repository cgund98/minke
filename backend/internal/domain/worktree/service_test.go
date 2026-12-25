package worktree

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/events"
)

// world is the disk, Git, and the database around a Service. It outlives one.
type world struct {
	mu           sync.Mutex
	rows         map[string]Worktree
	folders      []ProjectFolder
	wroteIgnored bool
	facts        Facts
	// calls are what changed something, in order.
	calls []string
	// blocked keeps Create and AddFromBranch from returning until they are given up.
	blocked  bool
	fail     error
	losses   Losses
	setAside Losses // In a ref.
	running  bool   // The sandbox.
	stuck    bool   // It cannot be stopped.
	// occupied is a path at which there is something.
	occupied string
}

func newWorld(w Worktree) *world {
	w.SessionID, w.Repository, w.Folder, w.Branch = "s1", "/work", "/work/.minke/worktrees/one", "one"
	return &world{rows: map[string]Worktree{"s1": w}, running: true, facts: readyFacts}
}

var (
	readyFacts = Facts{
		Glance:    Glance{RepositoryPresent: true, Content: ContentFiles, HasGitFile: true},
		Connected: true, Registered: true, BranchExists: true,
	}
	deletedFacts = Facts{Glance: Glance{RepositoryPresent: true, Content: ContentNothing}, Registered: true, BranchExists: true}
)

func (w *world) call(name string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.calls = append(w.calls, name)
	return w.fail
}

func (w *world) change(f func()) {
	w.mu.Lock()
	defer w.mu.Unlock()
	f()
}

func (w *world) row() Worktree {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.rows["s1"]
}

func (w *world) made() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.calls)
}

func (w *world) GetByID(_ context.Context, id string) (Worktree, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if row, ok := w.rows[id]; ok {
		return row, nil
	}
	if slices.ContainsFunc(w.folders, func(f ProjectFolder) bool { return f.SessionID == id }) {
		return Worktree{}, ErrNoWorktree
	}
	return Worktree{}, ErrNotFound
}

func (w *world) List(context.Context) ([]Worktree, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Collect(maps.Values(w.rows)), nil
}

func (w *world) ListProjectFolders(context.Context) ([]ProjectFolder, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.folders), nil
}

func (w *world) UpdateState(ctx context.Context, row Worktree) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	w.change(func() {
		row.Restored = row.Restored || w.rows[row.SessionID].Restored
		w.rows[row.SessionID] = row
	})
	return nil
}

func (w *world) ClearRestored(context.Context, string) error {
	w.change(func() { row := w.rows["s1"]; row.Restored = false; w.rows["s1"] = row })
	return nil
}

func (w *world) CheckBranchName(context.Context, string) error { return nil }
func (w *world) FindBranchInTheWay(_ context.Context, _, name string) (string, error) {
	return map[string]string{"taken": "taken/x"}[name], nil
}

func (w *world) ResolveBranch(_ context.Context, _, branch string) (string, error) {
	if branch != "main" {
		return "", ErrNoBaseBranch
	}
	return "c0", nil
}

func (w *world) Branches(context.Context, string) (names []string, byDefault string, err error) {
	return nil, "", nil
}
func (w *world) PrepareFolders(context.Context, string) error { return nil }
func (w *world) KeepIgnored(string) error {
	w.change(func() { w.wroteIgnored = true })
	return nil
}

func (w *world) Occupied(path string) bool {
	return path == "/work/.minke/worktrees/occupied" || path == w.occupied
}

func (w *world) make(ctx context.Context, name string) (string, error) {
	err := w.call(name)
	w.mu.Lock()
	blocked := w.blocked
	w.mu.Unlock()
	if blocked {
		<-ctx.Done()
		return "", ctx.Err()
	}
	if err == nil {
		w.change(func() { w.facts = readyFacts })
	}
	return "/work/.git/worktrees/one", err
}

func (w *world) Create(ctx context.Context, _ Worktree) (string, error) { return w.make(ctx, "create") }

func (w *world) AddFromBranch(ctx context.Context, _ Worktree) (string, error) {
	return w.make(ctx, "add from branch")
}

func (w *world) RestoreFromIndex(ctx context.Context, _ Worktree) error {
	_, err := w.make(ctx, "restore from index")
	return err
}

func (w *world) WriteGitFile(Worktree) error {
	_, err := w.make(context.Background(), "write .git")
	return err
}

func (w *world) Glance(Worktree) Glance {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.facts.Glance
}

func (w *world) Inspect(context.Context, Worktree) (Facts, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.facts, nil
}

func (w *world) CountSetAside(context.Context, Worktree) (Losses, error) { return w.setAside, nil }

func (w *world) CountLosses(context.Context, Worktree) (Losses, error) { return w.losses, nil }

func (w *world) Remove(_ context.Context, _ Worktree, force bool) error {
	return w.call(map[bool]string{false: "remove", true: "remove by force"}[force])
}

func (w *world) LeaveAside(context.Context, Worktree) error { return w.call("leave aside") }

func (w *world) stopSandbox(context.Context, string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stuck {
		return errors.New("it does not stop")
	}
	w.running = false
	return nil
}

// start runs a Service in a synctest bubble. The caller closes it.
func (w *world) start(t *testing.T) *Service {
	t.Helper()
	s := NewService(w, w, events.NewBus(), slog.New(slog.DiscardHandler))
	require.NoError(t, s.Start(t.Context(), w.stopSandbox))
	return s
}

func (w *world) condition(s *Service) Condition { return s.Overview(w.row()).Condition }

func TestPlan(t *testing.T) {
	s := NewService(newWorld(Worktree{}), newWorld(Worktree{}), events.NewBus(), slog.New(slog.DiscardHandler))
	planned, err := s.Plan(t.Context(), "s2", "/work", "two", "main")
	require.NoError(t, err)
	assert.Equal(t, Worktree{
		SessionID: "s2", Repository: "/work", Folder: "/work/.minke/worktrees/two", State: StateCreating,
		Branch: "two", BaseBranch: "main", BaseCommit: "c0",
	}, planned)
	_, err = s.Plan(t.Context(), "s2", "/work", "taken", "main")
	require.ErrorIs(t, err, ErrBranchExists)
	_, err = s.Plan(t.Context(), "s2", "/work", "two", "gone")
	require.ErrorIs(t, err, ErrNoBaseBranch)
	_, err = s.Plan(t.Context(), "s2", "/work", "occupied", "main")
	require.Error(t, err)
}

func TestEnsureWaitsForTheCreation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(Worktree{State: StateCreating})
		w.blocked = true
		s := w.start(t)
		synctest.Wait()
		assert.Equal(t, ConditionCreating, w.condition(s))

		// Pressing Stop ends only the waiting.
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		require.ErrorIs(t, s.Ensure(ctx, "s1"), context.DeadlineExceeded)
		cancel()
		assert.Equal(t, ConditionCreating, w.condition(s))
		assert.Equal(t, []string{"create"}, w.made())

		// What was cut off is finished at the next start.
		s.Close()
		assert.Empty(t, w.row().Failure)
		w.change(func() { w.blocked = false })
		s = w.start(t)
		require.NoError(t, s.Ensure(t.Context(), "s1"))
		assert.Equal(t, StateCreated, w.row().State)
		assert.Equal(t, ConditionReady, w.condition(s))
		assert.False(t, w.row().Restored)
		s.Close()
	})
}

func TestCreationThatFailsWaitsForAPerson(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(Worktree{State: StateCreating})
		w.fail = &RefusedError{Reason: "no space", Output: "error: no space\nmore"}
		s := w.start(t)
		synctest.Wait()
		assert.Equal(t, ConditionCreateFailed, w.condition(s))
		s.Close()

		s = w.start(t)
		synctest.Wait()
		assert.Len(t, w.made(), 1, "a start does not try again")
		err := s.Ensure(t.Context(), "s1")
		var condition *ConditionError
		require.ErrorAs(t, err, &condition)
		assert.Equal(t, "The worktree could not be created: no space", err.Error())
		assert.Equal(t, Status{Condition: ConditionCreateFailed, Failure: "no space\nerror: no space\nmore"}, condition.Status)
		assert.Len(t, w.made(), 2, "a message does")
		w.fail = nil
		require.NoError(t, s.Ensure(t.Context(), "s1"))
		assert.Empty(t, w.row().Failure)
		s.Close()
	})
}

func TestDeletedWorktreeStopsTheSandbox(t *testing.T) {
	for name, test := range map[string]struct {
		facts   Facts
		want    Condition
		running bool
	}{
		"deleted":      {deletedFacts, ConditionMissing, false},
		"project away": {Facts{Glance: Glance{Content: ContentNothing}}, ConditionProjectMissing, true},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(Worktree{State: StateCreated})
				s := w.start(t)
				defer s.Close()
				synctest.Wait()
				assert.Equal(t, ConditionReady, w.condition(s))

				// Something that is gone for a moment is no reason to stop anything.
				w.change(func() { w.facts = test.facts })
				time.Sleep(lookInterval + confirmDelay/2)
				w.change(func() { w.facts = readyFacts })
				time.Sleep(lookInterval)
				assert.True(t, w.running)

				w.change(func() { w.facts = test.facts })
				time.Sleep(lookInterval + confirmDelay + time.Second)
				synctest.Wait()
				assert.Equal(t, test.want, w.condition(s))
				assert.Equal(t, test.running, w.running)
				assert.Empty(t, w.made(), "nothing is restored by itself")
				require.ErrorAs(t, s.Ensure(t.Context(), "s1"), new(*ConditionError))

				w.change(func() { w.facts = readyFacts })
				time.Sleep(lookInterval + confirmDelay + time.Second)
				assert.Equal(t, ConditionReady, w.condition(s), "put back by hand")
			})
		})
	}
}

// A window that reads the branch finds out first that the worktree is gone.
func TestDeletedWorktreeStopsTheSandboxAlsoWhenOthersLookFirst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(Worktree{State: StateCreated})
		s := w.start(t)
		defer s.Close()
		synctest.Wait()
		w.change(func() { w.facts, w.stuck = deletedFacts, true })
		_, status, err := s.Check(t.Context(), "s1")
		require.NoError(t, err)
		assert.Equal(t, ConditionMissing, status.Condition)

		time.Sleep(lookInterval + confirmDelay + time.Second)
		w.change(func() { w.stuck = false })
		time.Sleep(lookInterval + confirmDelay + time.Second)
		w.mu.Lock()
		defer w.mu.Unlock()
		assert.False(t, w.running, "what failed is tried again")
	})
}

// It is gone and back between two looks of the watcher, but a window saw that it was gone.
func TestWorktreeThatOnlyAWindowMissedIsReadyAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(Worktree{State: StateCreated})
		s := w.start(t)
		defer s.Close()
		synctest.Wait()
		var before Facts
		w.change(func() { before, w.facts = w.facts, deletedFacts })
		stored, status, err := s.Check(t.Context(), "s1")
		require.NoError(t, err)
		require.Equal(t, ConditionMissing, status.Condition)
		w.change(func() { w.facts = before })

		time.Sleep(lookInterval + confirmDelay + time.Second)
		assert.Equal(t, ConditionReady, s.Overview(stored).Condition)
	})
}

func TestRestore(t *testing.T) {
	pruned, disconnected, used := deletedFacts, readyFacts, deletedFacts
	pruned.Registered = false
	disconnected.Connected, disconnected.HasGitFile = false, false
	used.Registered, used.BranchUsedAt = false, "/elsewhere"
	for name, test := range map[string]struct {
		facts Facts
		calls []string
		note  bool // The agent remembers what may be gone.
		want  Status
	}{
		"ready":        {readyFacts, nil, false, Status{Condition: ConditionReady}},
		"deleted":      {deletedFacts, []string{"restore from index"}, true, Status{Condition: ConditionReady}},
		"pruned":       {pruned, []string{"add from branch"}, true, Status{Condition: ConditionReady}},
		"disconnected": {disconnected, []string{"write .git"}, false, Status{Condition: ConditionReady}},
		"used":         {used, nil, false, Status{Condition: ConditionMissing, Failure: "The branch one is checked out in /elsewhere."}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(Worktree{State: StateCreated})
				w.facts = test.facts
				s := w.start(t)
				defer s.Close()

				got, err := s.Restore(t.Context(), "s1")

				require.NoError(t, err)
				assert.Equal(t, test.want, got)
				assert.Equal(t, test.calls, w.made())
				assert.Equal(t, StateCreated, w.row().State)
				note, err := s.Note(t.Context(), "s1")
				require.NoError(t, err)
				assert.Equal(t, test.note, note != "")
				require.NoError(t, s.NoteDelivered(t.Context(), "s1"))
				note, err = s.Note(t.Context(), "s1")
				require.NoError(t, err)
				assert.Empty(t, note)
			})
		})
	}
}

func TestRestoreThatWasCutOffIsFinishedAtTheNextStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(Worktree{State: StateCreated})
		w.facts.Registered, w.facts.Glance, w.blocked = false, deletedFacts.Glance, true
		s := w.start(t)
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		_, err := s.Restore(ctx, "s1")
		require.ErrorIs(t, err, context.DeadlineExceeded)
		s.Close()
		assert.Equal(t, StateRestoring, w.row().State)

		w.blocked = false
		s = w.start(t)
		defer s.Close()
		require.NoError(t, s.Ensure(t.Context(), "s1"))
		assert.Equal(t, StateCreated, w.row().State)
		assert.True(t, w.row().Restored)
	})
}

func TestRemove(t *testing.T) {
	disconnected, unrecognized, pruned := readyFacts, readyFacts, deletedFacts
	disconnected.Connected, disconnected.HasGitFile = false, false
	unrecognized.Connected = false
	pruned.Registered = false
	some := Losses{Files: 1}
	for name, test := range map[string]struct {
		facts   Facts
		state   State
		losses  Losses
		removal Removal
		refused bool
		calls   []string
	}{
		"clean":              {readyFacts, StateCreated, Losses{}, RemovalRemove, false, []string{"remove"}},
		"with changes":       {readyFacts, StateCreated, some, RemovalRemove, true, []string{"remove"}},
		"discarded":          {readyFacts, StateCreated, some, RemovalDiscard, false, []string{"remove by force"}},
		"kept":               {readyFacts, StateCreated, some, RemovalKeep, false, []string{"leave aside"}},
		"deleted":            {deletedFacts, StateCreated, some, RemovalRemove, false, []string{"remove"}},
		"deleted and pruned": {pruned, StateCreated, some, RemovalRemove, false, []string{"remove"}},
		"not Minke's":        {unrecognized, StateCreated, some, RemovalDiscard, false, nil},
		"never created":      {deletedFacts, StateCreating, Losses{}, RemovalRemove, false, []string{"create", "remove by force"}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(Worktree{State: test.state})
				w.facts, w.losses, w.blocked = test.facts, test.losses, true
				s := w.start(t)
				defer s.Close()
				synctest.Wait()

				err := s.CheckRemoval(t.Context(), w.row(), test.removal)
				assert.Equal(t, test.refused, err != nil)
				require.NoError(t, s.Remove(t.Context(), w.row(), test.removal))
				assert.Equal(t, test.calls, w.made())
			})
		})
	}
	t.Run("without its project", func(t *testing.T) {
		for _, state := range []State{StateCreated, StateCreating} {
			w := newWorld(Worktree{State: state, Failure: "no"})
			w.facts = Facts{}
			s := NewService(w, w, events.NewBus(), slog.New(slog.DiscardHandler))
			var condition *ConditionError
			require.ErrorAs(t, s.Remove(t.Context(), w.row(), RemovalDiscard), &condition)
			assert.Equal(t, ConditionProjectMissing, condition.Status.Condition)
			require.NoError(t, s.Remove(t.Context(), w.row(), RemovalKeep))
			assert.Empty(t, w.calls)
		}
	})
	t.Run("another folder came after it was moved aside", func(t *testing.T) {
		w := newWorld(Worktree{State: StateCreated})
		w.facts, w.occupied = unrecognized, w.row().AsideFolder()
		s := NewService(w, w, events.NewBus(), slog.New(slog.DiscardHandler))
		require.NoError(t, s.Remove(t.Context(), w.row(), RemovalRemove))
		assert.Equal(t, []string{"remove"}, w.calls)
	})
	t.Run("changes that were set aside outlive the folder", func(t *testing.T) {
		for _, facts := range []Facts{deletedFacts, pruned} {
			w := newWorld(Worktree{State: StateCreated})
			w.facts, w.setAside = facts, some
			s := NewService(w, w, events.NewBus(), slog.New(slog.DiscardHandler))
			var losses *LossesError
			require.ErrorAs(t, s.CheckRemoval(t.Context(), w.row(), RemovalRemove), &losses)
			assert.Equal(t, some, losses.Losses)
			require.ErrorAs(t, s.Remove(t.Context(), w.row(), RemovalRemove), &losses)
			assert.Empty(t, w.calls)

			w.occupied = w.row().AsideFolder() // They were checked before it was moved.
			require.NoError(t, s.Remove(t.Context(), w.row(), RemovalRemove))
			w.occupied = ""
			require.NoError(t, s.Remove(t.Context(), w.row(), RemovalDiscard))
			assert.Equal(t, []string{"remove", "remove by force"}, w.calls)
		}
	})
	t.Run("disconnected", func(t *testing.T) {
		w := newWorld(Worktree{State: StateCreated})
		w.facts = disconnected
		s := NewService(w, w, events.NewBus(), slog.New(slog.DiscardHandler))
		require.NoError(t, s.Remove(t.Context(), w.row(), RemovalRemove))
		assert.Equal(t, []string{"write .git", "remove"}, w.calls, "without the file, Git would refuse")
	})
}

// Without its folder, a session in the project has nothing: the agent would go on in the Trash.
func TestAProjectFolderThatIsGoneStopsTheSandbox(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		folder := ProjectFolder{SessionID: "s2", Folder: "/work"}
		w := &world{running: true, facts: readyFacts, folders: []ProjectFolder{folder}}
		s := w.start(t)
		defer s.Close()
		synctest.Wait()
		condition := func() Condition { return s.ProjectFolderOverview("s2").Condition }
		runs := func() (running bool) {
			w.change(func() { running = w.running })
			return running
		}
		assert.Equal(t, ConditionReady, condition())
		note, err := s.Note(t.Context(), "s2")
		require.NoError(t, err)
		assert.Empty(t, note)

		// Gone for a moment.
		gone := Facts{Glance: Glance{Content: ContentNothing}}
		w.change(func() { w.facts = gone })
		time.Sleep(lookInterval + confirmDelay/2)
		w.change(func() { w.facts = readyFacts })
		time.Sleep(lookInterval)
		assert.True(t, runs())

		// Somebody else finds out first, and it cannot be stopped at once.
		w.change(func() { w.facts, w.stuck = gone, true })
		assert.Equal(t, ConditionProjectMissing, s.CheckProjectFolder(folder).Condition)
		time.Sleep(lookInterval + confirmDelay + time.Second)
		assert.True(t, runs())
		w.change(func() { w.stuck = false })
		time.Sleep(lookInterval + confirmDelay + time.Second)
		assert.False(t, runs())
		assert.Equal(t, ConditionProjectMissing, condition())

		w.change(func() { w.facts = readyFacts })
		time.Sleep(lookInterval + confirmDelay + time.Second)
		assert.Equal(t, ConditionReady, condition())
		assert.Empty(t, w.made())
		w.change(func() { assert.False(t, w.wroteIgnored, "nothing is written into the project") })
	})
}
