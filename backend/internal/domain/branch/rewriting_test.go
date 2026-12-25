package branch

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

func (w *world) UpdateRewritten(_ context.Context, _ string, r Rewritten) error {
	w.change(func() { w.stored.Undo, w.stored.Paused, w.rewritten = r.Undo, nil, append(w.rewritten, r) })
	return nil
}

func (w *world) UpdatePaused(_ context.Context, _ string, paused *Paused) error {
	w.change(func() { w.stored.Paused = paused })
	return nil
}

func (w *world) UpdateLooked(_ context.Context, _ string, paused Paused) error {
	paused.Looked = true
	w.change(func() { w.stored.Paused = &paused })
	return nil
}

func (w *world) Rewrite(ctx context.Context, _ worktree.Worktree, onto string, picks []Pick) (made []string, err error) {
	err = w.call(ctx, "rewrite on "+onto, func() {
		w.rewrites = append(w.rewrites, picks)
		for range picks {
			made = append(made, "n"+string(rune('1'+len(made))))
		}
	})
	if w.conflicts {
		return nil, &ConflictError{Commit: "c1", Files: []string{"a"}}
	}
	return made, err
}

func (w *world) SameContent(context.Context, worktree.Worktree, string, string) (bool, error) {
	return !w.differs, nil
}

func (w *world) MoveBranch(ctx context.Context, _ worktree.Worktree, from, to string) error {
	return w.call(ctx, "move "+from+" to "+to, func() { w.snapshot.Head = to })
}

func (w *world) PrepareCarry(ctx context.Context, _ worktree.Worktree, from, to string) (Carry, error) {
	return Carry{From: from, To: to, Snapshot: "before", Result: "after"}, w.call(ctx, "prepare", nil)
}

func (w *world) Carry(ctx context.Context, _ worktree.Worktree, c Carry) error {
	return w.call(ctx, "carry "+c.From+" to "+c.To, func() { w.snapshot.Head, w.carried = c.To, w.stored.Step.Carry })
}

func (w *world) FinishCarry(ctx context.Context, _ worktree.Worktree, c Carry) (bool, []string, error) {
	return true, nil, w.call(ctx, "finish carry to "+c.To, func() { w.snapshot.Head = c.To })
}

func (w *world) FetchBase(ctx context.Context, _ worktree.Worktree, base string) error {
	return w.call(ctx, "fetch "+base, nil)
}

func (w *world) BaseTip(context.Context, worktree.Worktree, string) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.baseTip, nil
}

func (w *world) SetAside(ctx context.Context, _ worktree.Worktree) (string, error) {
	return "aside", w.call(ctx, "set aside", nil)
}

func (w *world) SetAsideRef(worktree.Worktree, string) string { return "refs/aside" }

func (w *world) StartRebase(ctx context.Context, _ worktree.Worktree, _, onto string, _ []Pick) error {
	return w.call(ctx, "start on "+onto, func() { w.snapshot.PausedAt = w.stopsAt })
}

func (w *world) ContinueRebase(ctx context.Context, _ worktree.Worktree, _ string) error {
	return w.call(ctx, "continue", func() { w.snapshot.PausedAt = nil; w.snapshot.Head = "done" })
}

func (w *world) CancelRebase(ctx context.Context, _ worktree.Worktree, _, setAside string, overwrite bool) ([]string, error) {
	what := "cancel with "
	if overwrite {
		what = "overwrite with "
	}
	return w.backLeft, w.call(ctx, what+setAside, func() { w.snapshot.PausedAt = nil })
}

func (w *world) PausedAt(context.Context, worktree.Worktree, string, []ConflictFile) (*PausedAt, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.snapshot.PausedAt, nil
}

func (w *world) PutBack(ctx context.Context, _ worktree.Worktree, _ string) (PutBack, error) {
	return PutBack{Conflicts: w.backConflicts, Left: w.backLeft}, w.call(ctx, "put back", nil)
}

func (w *world) ForgetSetAside(ctx context.Context, _ worktree.Worktree, _ string) error {
	return w.call(ctx, "forget", nil)
}

func five() []Commit {
	return []Commit{
		commitBy(me, "c5", "c4", "Five"), commitBy(me, "c4", "c3", "Four"), commitBy(me, "c3", "c2", "Three"),
		commitBy(me, "c2", "c1", "Two"), commitBy(me, "c1", "c0", "One"),
	}
}

func TestPlanEdit(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		edit  Edit
		want  [][]string // The oldest first.
		place int
	}{
		"move up":     {Edit{Action: ActionMove, Commit: "c2", Position: 0}, [][]string{{"c1"}, {"c3"}, {"c4"}, {"c5"}, {"c2"}}, 0},
		"move down":   {Edit{Action: ActionMove, Commit: "c5", Position: 4}, [][]string{{"c5"}, {"c1"}, {"c2"}, {"c3"}, {"c4"}}, 4},
		"drop":        {Edit{Action: ActionDrop, Commit: "c1"}, [][]string{{"c2"}, {"c3"}, {"c4"}, {"c5"}}, 3},
		"squash down": {Edit{Action: ActionSquashInto, Commit: "c4", Target: "c2"}, [][]string{{"c1"}, {"c2", "c4"}, {"c3"}, {"c5"}}, 2},
		"squash up":   {Edit{Action: ActionSquashInto, Commit: "c2", Target: "c4"}, [][]string{{"c1"}, {"c3"}, {"c2", "c4"}, {"c5"}}, 1},
		"reword":      {Edit{Action: ActionReword, Commit: "c2", Message: Message{Subject: "x"}}, [][]string{{"c1"}, {"c2"}, {"c3"}, {"c4"}, {"c5"}}, 3},
	} {
		picks, place := planEdit(five(), test.edit)
		var got [][]string
		for _, pick := range picks {
			got = append(got, pick.Commits)
		}
		assert.Equal(t, test.want, got, name)
		assert.Equal(t, test.place, place, name)
	}
	picks, _ := planEdit(five(), Edit{Action: ActionSquashInto, Commit: "c2", Target: "c4"})
	assert.Equal(t, Pick{Commits: []string{"c2", "c4"}, Identity: "c4", Message: Message{"Four", "- Two"}}, picks[2])
	assert.Equal(t, Message{"A", "why\n\n- B"}, joinMessages(Message{"A", "why"}, "B"))
	assert.Equal(t, Message{"A", "- C\n- B"}, joinMessages(Message{"A", "- C\n"}, "B"))
}

func TestWhatCanBeEdited(t *testing.T) {
	t.Parallel()
	able := func(change func(*Snapshot)) Snapshot {
		return at(0, func(s *Snapshot) {
			s.CanEdit = true
			if change != nil {
				change(s)
			}
		})
	}
	for name, test := range map[string]struct {
		snapshot Snapshot
		stored   Stored
		edit     Edit
		refused  string
	}{
		"drop":                 {able(nil), Stored{}, Edit{Action: ActionDrop, Commit: "c1"}, ""},
		"drop the only one":    {able(func(s *Snapshot) { s.Commits = s.Commits[:1] }), Stored{}, Edit{Action: ActionDrop, Commit: "c2"}, "only commit"},
		"uncommit an older":    {able(nil), Stored{}, Edit{Action: ActionUncommit, Commit: "c1"}, "newest"},
		"move nowhere":         {able(nil), Stored{}, Edit{Action: ActionMove, Commit: "c2"}, "cannot move"},
		"move too far":         {able(nil), Stored{}, Edit{Action: ActionMove, Commit: "c2", Position: 2}, "cannot move"},
		"reword to nothing":    {able(nil), Stored{}, Edit{Action: ActionReword, Commit: "c1", Message: Message{Subject: " "}}, "message"},
		"squash into itself":   {able(nil), Stored{}, Edit{Action: ActionSquashInto, Commit: "c1", Target: "c1"}, "itself"},
		"fold nothing":         {able(func(s *Snapshot) { s.Files = nil }), Stored{}, Edit{Action: ActionFoldInto, Commit: "c1"}, "nothing to put"},
		"an old Git":           {at(0, nil), Stored{}, Edit{Action: ActionDrop, Commit: "c1"}, "2.40"},
		"after the merge":      {able(nil), Stored{Merged: true}, Edit{Action: ActionDrop, Commit: "c1"}, "merged already"},
		"while one is paused":  {able(func(s *Snapshot) { s.PausedAt = &PausedAt{} }), Stored{Paused: &Paused{}}, Edit{Action: ActionDrop, Commit: "c1"}, "paused"},
		"somebody else's":      {able(func(s *Snapshot) { s.Commits[1].AuthorEmail = "p@example.com" }), Stored{}, Edit{Action: ActionDrop, Commit: "c2"}, "somebody else"},
		"a rebase of a person": {able(func(s *Snapshot) { s.Operation = true }), Stored{}, Edit{Action: ActionDrop, Commit: "c1"}, "under way"},
	} {
		state := describe(one, test.snapshot, test.stored)
		test.edit.Expected = Expected{Head: "c2"}
		err := state.checkEdit(test.edit)
		if test.refused == "" {
			require.NoError(t, err, name)
			continue
		}
		require.ErrorAs(t, err, new(*ImpossibleError), name)
		require.ErrorContains(t, err, test.refused, name)
	}
	state := describe(one, able(nil), Stored{})
	require.ErrorIs(t, state.checkEdit(Edit{Action: ActionDrop, Commit: "gone", Expected: Expected{Head: "c2"}}), ErrBranchChanged)
	require.ErrorIs(t, state.checkEdit(Edit{Action: ActionDrop, Commit: "c1", Expected: Expected{Head: "old"}}), ErrBranchChanged)
}

func TestOlderVersions(t *testing.T) {
	t.Parallel()
	dated := func(sha, subject, date string) Commit {
		commit := commitBy(me, sha, "p", subject)
		commit.AuthorDate = date
		return commit
	}
	state := describe(one, at(0, func(s *Snapshot) {
		s.Commits = []Commit{dated("c2", "Second", "2"), dated("c1", "First", "1")}
		s.Origin, s.OnlyOnOrigin = "o3", []Commit{dated("o3", "Dropped", "3"), dated("o2", "Second", "2"), dated("o1", "First", "9")}
	}), Stored{})
	assert.Len(t, state.Replaced, 3)
	assert.Equal(t, []string{"o2"}, state.OlderVersions)
}

func able() Snapshot { return at(1, func(s *Snapshot) { s.CanEdit = true }) }

func TestEditKeepsOrCarriesFiles(t *testing.T) {
	w := newWorld(able())
	s := w.start(t)
	expected := func() Expected { return w.steps(Steps{}).Expected }
	state, err := s.Edit(t.Context(), "s1", Edit{Action: ActionReword, Commit: "c1", Message: Message{Subject: "x"}, Expected: expected()})
	require.NoError(t, err)
	assert.Equal(t, []string{"rewrite on c0", "move c2 to n2"}, w.made())
	assert.Equal(t, &Undoable{What: "new message", Commit: "c1"}, state.Undoable, "the commit in its place")

	w.change(func() { w.snapshot, w.calls, w.differs = able(), nil, true })
	_, err = s.Edit(t.Context(), "s1", Edit{Action: ActionDrop, Commit: "c1", Expected: expected()})
	require.NoError(t, err)
	assert.Equal(t, []string{"rewrite on c0", "prepare", "carry c2 to n1"}, w.made())
	assert.Equal(t, Carry{From: "c2", To: "n1", Snapshot: "before", Result: "after"}, w.carried, "it was noted before")
	assert.True(t, w.stored.Undo.Carry)
	assert.Zero(t, w.stored.Step)

	w.change(func() { w.calls = nil })
	_, err = s.Undo(t.Context(), "s1", expected())
	require.NoError(t, err)
	assert.Equal(t, []string{"prepare", "carry n1 to c2"}, w.made())

	w.change(func() { w.snapshot, w.calls = able(), nil })
	state, err = s.Edit(t.Context(), "s1", Edit{Action: ActionUncommit, Commit: "c2", Expected: expected()})
	require.NoError(t, err)
	assert.Equal(t, []string{"move c2 to c1"}, w.made())
	assert.Equal(t, "uncommit", state.Undoable.What, "although origin has what is left")
}

func TestFoldIntoAnOlderCommitTakesBackItsOwn(t *testing.T) {
	w := newWorld(able())
	w.fail["rewrite on c0"] = &StoppedError{Problem: Problem{Kind: ProblemCommit}}
	s := w.start(t)
	_, err := s.Edit(t.Context(), "s1", Edit{Action: ActionFoldInto, Commit: "c1", Expected: w.steps(Steps{}).Expected})
	require.NoError(t, err)
	assert.Equal(t, []string{"commit", "rewrite on c0", "reset to c2"}, w.made())
}

func TestRebase(t *testing.T) {
	w := newWorld(able())
	w.baseTip, w.differs = "m2", true
	s := w.start(t)
	expected := w.steps(Steps{}).Expected
	state, err := s.Rebase(t.Context(), "s1", "dev", expected)
	require.NoError(t, err)
	assert.Equal(t, []string{"fetch dev", "rewrite on m2", "prepare", "carry c2 to n2"}, w.made())
	assert.Equal(t, []Rewritten{{
		Undo:       Undo{What: "rebase", Before: "c2", After: "n2", Place: -1, Origin: "c1", BaseBranch: "main", Carry: true},
		BaseBranch: "dev", BaseCommit: "m2", Retarget: true,
	}}, w.rewritten)
	assert.Equal(t, &Undoable{What: "rebase"}, state.Undoable)
	assert.True(t, w.summaries[len(w.summaries)-1].Rebased)
	_, err = s.Undo(t.Context(), "s1", w.steps(Steps{}).Expected)
	require.NoError(t, err)
	assert.Equal(t, "main", w.rewritten[1].BaseBranch)

	w.change(func() { w.snapshot, w.calls = able(), nil })
	w.fail["fetch main"] = &worktree.RefusedError{Output: "no route"}
	state, err = s.Rebase(t.Context(), "s1", "", expected)
	require.NoError(t, err)
	assert.Equal(t, ProblemFetch, state.Problem.Kind)
	assert.Equal(t, []string{"fetch main"}, w.made())
	_, err = s.Rebase(t.Context(), "s1", "HAR-142", expected)
	require.ErrorAs(t, err, new(*ImpossibleError))
}

func TestSourceBranchIsFetchedWhenSomebodyLooks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(able())
		w.baseTip = "m1"
		s := w.start(t)
		s.Opened("s1")
		s.Opened("s1")
		synctest.Wait()
		assert.Equal(t, []string{"fetch main"}, w.made(), "once")
		time.Sleep(fetchBaseInterval + time.Second)
		s.Opened("s1")
		synctest.Wait()
		assert.Len(t, w.made(), 2)

		s.HostSawBase("s1", "m1")
		synctest.Wait()
		assert.Len(t, w.made(), 2, "it is here already")
		s.HostSawBase("s1", "m2")
		synctest.Wait()
		s.HostSawBase("s1", "m2")
		s.Opened("s1")
		synctest.Wait()
		assert.Len(t, w.made(), 3, "each commit once, and the host watches it")
	})
}

func pausedWorld() *world {
	w := newWorld(able())
	w.baseTip, w.conflicts = "m2", true
	w.stopsAt = &PausedAt{Commit: "c1", Number: 1, Total: 2, Files: []ConflictFile{{Path: "a", Hash: "h1", Marked: true}}, Unmerged: []string{"a"}}
	return w
}

func TestPauseThenContinueOrCancel(t *testing.T) {
	w := pausedWorld()
	s := w.start(t)
	expected := w.steps(Steps{}).Expected
	state, err := s.Rebase(t.Context(), "s1", "", expected)
	require.NoError(t, err)
	assert.Equal(t, []string{"fetch main", "rewrite on m2", "set aside", "start on m2"}, w.made())
	assert.Equal(t, &PausedState{What: "rebase", BaseBranch: "main", Commit: "c1", Files: []string{"a"}, Number: 1, Total: 2}, state.Paused)
	assert.Zero(t, w.stored.Step)
	assert.True(t, w.summaries[len(w.summaries)-1].Paused)
	_, err = s.ContinueRebase(t.Context(), "s1", expected)
	require.ErrorContains(t, err, "still a conflict in `a`")
	_, err = s.Do(t.Context(), "s1", Steps{Shape: ShapeCommit, Message: Message{Subject: "x"}, Expected: expected})
	require.ErrorContains(t, err, "paused")

	w.change(func() {
		w.calls = nil
		at := *w.snapshot.PausedAt
		at.Files = []ConflictFile{{Path: "a", Hash: "h2"}}
		w.snapshot.PausedAt = &at
		w.backConflicts = []string{"b"}
	})
	state, err = s.ContinueRebase(t.Context(), "s1", expected)
	require.NoError(t, err)
	assert.Equal(t, []string{"continue", "put back", "forget"}, w.made(), "all of it is in the files")
	assert.Equal(t, ProblemPutBack, state.Problem.Kind)
	assert.Nil(t, w.stored.Paused)
	assert.Equal(t, "done", w.stored.Undo.After)

	w = pausedWorld()
	s = w.start(t)
	_, err = s.Rebase(t.Context(), "s1", "", expected)
	require.NoError(t, err)
	state, err = s.CancelRebase(t.Context(), "s1", expected)
	require.NoError(t, err)
	assert.Equal(t, []string{"overwrite with aside", "forget"}, w.made()[4:])
	assert.Nil(t, state.Paused)
	assert.Nil(t, w.stored.Paused)
	_, err = s.CancelRebase(t.Context(), "s1", expected)
	require.ErrorAs(t, err, new(*ImpossibleError))
}

func TestWhenAConflictIsDecided(t *testing.T) {
	t.Parallel()
	marked, deleted := ConflictFile{Path: "a", Hash: "1", Marked: true}, ConflictFile{Path: "a", Hash: "1"}
	for name, test := range map[string]struct {
		before, now ConflictFile
		unmerged    bool
		looked      bool
		open        bool
	}{
		"markers":                  {marked, marked, true, false, true},
		"markers that were staged": {marked, marked, false, true, true},
		"no markers any more":      {marked, ConflictFile{Path: "a", Hash: "2"}, true, false, false},
		"deleted by one":           {deleted, deleted, true, false, true},
		"and then changed":         {deleted, ConflictFile{Path: "a", Hash: "2"}, true, false, false},
		"and then deleted":         {deleted, ConflictFile{Path: "a"}, true, false, false},
		"and then staged":          {deleted, deleted, false, false, false},
		"after a turn of Claude":   {deleted, deleted, true, true, false},
	} {
		assert.Equal(t, test.open, isOpen(Paused{Files: []ConflictFile{test.before}, Looked: test.looked}, test.now, test.unmerged), name)
	}
}

func TestTurnOfTheAgentIsNoted(t *testing.T) {
	w := pausedWorld()
	w.stored.Paused = &Paused{Head: "c2"}
	w.snapshot.PausedAt = w.stopsAt
	s := w.start(t)
	require.True(t, w.turns.TakeForAgent("s1"))
	w.turns.EndForAgent("s1")
	s.Close()
	w.mu.Lock()
	defer w.mu.Unlock()
	assert.True(t, w.stored.Paused.Looked)
}

func TestRebaseThatSomebodyElseEnded(t *testing.T) {
	for name, test := range map[string]struct {
		change func(*Snapshot)
		made   []string
		lost   bool
	}{
		"aborted":        {func(*Snapshot) {}, []string{"cancel with aside", "forget"}, false},
		"and committed":  {func(s *Snapshot) { s.Head, s.HasOldHead = "x", true }, []string{"cancel with aside", "forget"}, false},
		"finished":       {func(s *Snapshot) { s.Head, s.RebasedTo = "x", "x" }, []string{"put back", "forget"}, false},
		"something else": {func(s *Snapshot) { s.Head = "x" }, nil, true},
		"on no branch":   {func(s *Snapshot) { s.CheckedOut = "" }, nil, true},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(able())
			test.change(&w.snapshot)
			w.stored.Paused = &Paused{What: "rebase", Head: "c2", Before: "c2", Onto: "m2", SetAside: "aside"}
			s := w.start(t)
			state, err := s.Get(t.Context(), "s1")
			require.NoError(t, err)
			assert.Equal(t, test.made, w.made())
			assert.Equal(t, test.lost, state.PauseLost)
			if !test.lost {
				assert.Empty(t, state.Blocked)
				assert.Nil(t, w.stored.Paused)
				return
			}
			assert.Contains(t, state.Blocked, "refs/aside")
			_, err = s.CancelRebase(t.Context(), "s1", w.steps(Steps{}).Expected)
			require.NoError(t, err)
			assert.Empty(t, w.made(), "it only forgets")
			assert.Nil(t, w.stored.Paused)
		})
	}
}

// The problem is the only thing that says where the person's changes are.
func TestNobodyMissesWhatWasNotPutBack(t *testing.T) {
	w := newWorld(able())
	w.stored.Paused = &Paused{What: "rebase", Head: "c2", Before: "c2", Onto: "m2", SetAside: "aside"}
	w.backLeft = []string{"new.txt"}
	s := w.start(t)
	var meanwhile []State
	w.onStep = func() {
		state, err := s.Get(t.Context(), "s1")
		require.NoError(t, err)
		meanwhile = append(meanwhile, state)
	}
	state, err := s.Get(t.Context(), "s1")
	require.NoError(t, err)
	require.NotNil(t, state.Problem)
	assert.Contains(t, state.Problem.Message, "refs/aside")
	assert.Empty(t, state.Busy)
	require.Len(t, meanwhile, 1)
	assert.Empty(t, meanwhile[0].Blocked)
	assert.NotEmpty(t, meanwhile[0].Busy, "the problem is not noted yet")

	_, err = s.settle(t.Context(), "s1") // By somebody who has read the branch before.
	require.ErrorIs(t, err, errSettled)
	state, err = s.Get(t.Context(), "s1")
	require.NoError(t, err)
	assert.NotNil(t, state.Problem)
	assert.Empty(t, state.Busy)
}

func TestRepairAfterACrash(t *testing.T) {
	then := Rewritten{Undo: Undo{What: "rebase", After: "n2"}, BaseBranch: "dev", BaseCommit: "m2"}
	w := newWorld(able())
	w.stored.Step = UnfinishedStep{Kind: stepCarry, Head: "c2", Carry: Carry{From: "c2", To: "n2"}, Then: then}
	require.NoError(t, w.start(t).Repair(t.Context()))
	assert.Equal(t, []string{"clean up", "finish carry to n2"}, w.made())
	assert.Equal(t, []Rewritten{then}, w.rewritten)
	assert.Zero(t, w.stored.Step)

	w = newWorld(able())
	w.snapshot.Head = "c3"
	w.stored.Step, w.stored.Paused = UnfinishedStep{Kind: stepPause, Head: "c3"}, &Paused{Head: "c3", Before: "c2", SetAside: "aside"}
	require.NoError(t, w.start(t).Repair(t.Context()))
	assert.Equal(t, []string{"clean up", "cancel with aside", "reset to c2", "forget"}, w.made())
	assert.Nil(t, w.stored.Paused)

	w = newWorld(able())
	w.stored.Step, w.stored.Paused = UnfinishedStep{Kind: stepContinue, Head: "c2"}, &Paused{Head: "c2"}
	require.NoError(t, w.start(t).Repair(t.Context()))
	assert.Equal(t, []string{"clean up"}, w.made())
	assert.NotNil(t, w.stored.Paused, "the person decides")
}

// Nobody knows how far a step got that ends in an error, such as on a full disk.
func TestStepThatBreaksIsFinished(t *testing.T) {
	w := newWorld(able())
	w.differs = true
	w.fail["carry c2 to n1"] = errors.New("disk full")
	s := w.start(t)
	_, err := s.Edit(t.Context(), "s1", Edit{Action: ActionDrop, Commit: "c1", Expected: w.steps(Steps{}).Expected})
	require.ErrorContains(t, err, "disk full")
	assert.Equal(t, []string{"clean up", "finish carry to n1"}, w.made()[3:])
	assert.Zero(t, w.stored.Step)
}

// What could not be put back is only in the ref, so the ref stays and the person is told.
func TestWhatIsLeftOutKeepsItsRef(t *testing.T) {
	w := newWorld(able())
	w.backLeft = []string{"a"}
	w.stored.Paused = &Paused{What: "rebase", Head: "c2", Before: "c2", Onto: "m2", SetAside: "aside"}
	state, err := w.start(t).Get(t.Context(), "s1")
	require.NoError(t, err)
	assert.Equal(t, []string{"cancel with aside"}, w.made())
	require.NotNil(t, state.Problem)
	assert.Contains(t, state.Problem.Message, "`refs/aside`")

	w = newWorld(able())
	w.backLeft = []string{"a"}
	w.stored.Step, w.stored.Paused = UnfinishedStep{Kind: stepPause, Head: "c2"}, &Paused{Head: "c2", Before: "c2", SetAside: "aside"}
	s := w.start(t)
	require.NoError(t, s.Repair(t.Context()))
	assert.Equal(t, []string{"clean up", "cancel with aside"}, w.made())
	state, err = s.Get(t.Context(), "s1")
	require.NoError(t, err)
	require.NotNil(t, state.Problem)
	assert.Contains(t, state.Problem.Message, "`refs/aside`")
}

// The branch has a commit on top of the rebase. Taking the rebase back would drop it.
func TestNoUndoAcrossALaterCommit(t *testing.T) {
	w := newWorld(able())
	w.snapshot.Head, w.snapshot.RebasedTo = "later", "done"
	w.stored.Paused = &Paused{What: "move", Head: "c2", Before: "c2", Onto: "m", SetAside: "aside"}
	state, err := w.start(t).Get(t.Context(), "s1")
	require.NoError(t, err)
	assert.Equal(t, "done", w.stored.Undo.After)
	assert.Nil(t, state.Undoable)
}
