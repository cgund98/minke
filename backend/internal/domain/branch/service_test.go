package branch

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

// world is Git, the worktree, and the row of one session. It outlives a Service.
type world struct {
	mu        sync.Mutex
	snapshot  Snapshot
	stored    Stored
	condition worktree.Condition
	calls     []string
	fail      map[string]error
	block     string // The call that does not return until it is given up.
	summaries []worktree.Summary
	turns     *worktree.Turns
	hooked    Message // The message of a commit after its hooks.
	squashed  Message
	cleaned   UnfinishedStep
	diffs     []FileDiff
	scope     Scope    // Of the last Diff.
	held      []string // Besides the head, what the branch has been at.
	asked     agent.OneOffQuestion
	answer    string
	template  string
	onStep    func() // Before a step is noted, or that there is none any more.
	rewrites  [][]Pick
	conflicts bool // In the next plan.
	differs   bool // Whether new commits have other files.
	carried   Carry
	baseTip   string
	rewritten []Rewritten
	stopsAt   *PausedAt // Where the next rebase stops.

	backConflicts []string
	backLeft      []string
}

func newWorld(s Snapshot) *world {
	return &world{snapshot: s, condition: worktree.ConditionReady, fail: map[string]error{}, turns: worktree.NewTurns()}
}

func (w *world) start(t *testing.T) *Service {
	t.Helper()
	s := NewService(Options{Repository: w, Worktrees: w, Git: w, Agent: w, Sandboxes: w, Templates: w, Turns: w.turns, Logger: slog.New(slog.DiscardHandler)})
	w.turns.WhenEnded(func(string) {}, s.AgentEnded)
	t.Cleanup(s.Close)
	return s
}

func (w *world) change(f func()) {
	w.mu.Lock()
	defer w.mu.Unlock()
	f()
}

func (w *world) call(ctx context.Context, name string, then func()) error {
	w.mu.Lock()
	w.calls = append(w.calls, name)
	err, blocked := w.fail[name], w.block == name
	if err == nil && !blocked && then != nil {
		then()
	}
	w.mu.Unlock()
	if blocked {
		<-ctx.Done()
		return ctx.Err()
	}
	return err
}

func (w *world) made() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.calls)
}

func (w *world) GetByID(context.Context, string) (Stored, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.stored, nil
}

func (w *world) UpdateBroughtIn(_ context.Context, _, commit string) error {
	w.change(func() { w.stored.BroughtIn = commit })
	return nil
}

func (w *world) UpdateUndo(_ context.Context, _ string, undo Undo) error {
	w.change(func() { w.stored.Undo = undo })
	return nil
}

func (w *world) UpdateStep(ctx context.Context, _ string, step UnfinishedStep) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if w.onStep != nil {
		w.onStep()
	}
	w.change(func() { w.stored.Step = step })
	return nil
}

func (w *world) ListUnfinished(context.Context) ([]string, error) {
	if w.stored.Step.Kind == "" {
		return nil, nil
	}
	return []string{"s1"}, nil
}

func (w *world) Check(context.Context, string) (worktree.Worktree, worktree.Status, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return one, worktree.Status{Condition: w.condition}, w.fail["check"]
}

func (w *world) LastKnown(ctx context.Context, id string) (worktree.Worktree, worktree.Status, error) {
	return w.Check(ctx, id)
}

func (w *world) SetSummary(_ string, summary worktree.Summary) {
	w.change(func() { w.summaries = append(w.summaries, summary) })
}

func (w *world) Read(ctx context.Context, _ worktree.Worktree, _ Stored) (Snapshot, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.snapshot, ctx.Err()
}

func (w *world) Position(context.Context, worktree.Worktree) (Position, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return Position{Origin: w.snapshot.Origin, Held: append([]string{w.snapshot.Head}, w.held...)}, nil
}

func (w *world) Diff(_ context.Context, _ worktree.Worktree, scope Scope) ([]FileDiff, error) {
	w.change(func() { w.scope = scope })
	return w.diffs, nil
}

func (w *world) EarlierSubjects(context.Context, worktree.Worktree) ([]string, error) {
	return []string{"Add a door"}, nil
}

func (w *world) Template(string) (string, error) { return w.template, w.fail["template"] }

func (w *world) EnsureRunning(ctx context.Context, _ string) error {
	return w.call(ctx, "ensure running", nil)
}

func (w *world) Ask(ctx context.Context, q agent.OneOffQuestion) (string, error) {
	err := w.call(ctx, "ask", func() { w.asked = q })
	return w.answer, err
}

// commits puts one commit in place of the newest ones, and leaves no changes.
func (w *world) commits(sha string, replaced int) func() {
	return func() {
		w.snapshot.Files = nil
		w.snapshot.Commits = append([]Commit{commitBy(me, sha, "p", sha)}, w.snapshot.Commits[replaced:]...)
		w.snapshot.AheadOfOrigin = append(w.snapshot.AheadOfOrigin, sha)
		w.snapshot.Head = sha
	}
}

func (w *world) CommitAll(ctx context.Context, _ worktree.Worktree, _ Message, skipHooks bool) error {
	if skipHooks {
		return w.call(ctx, "commit without hooks", w.commits("new", 0))
	}
	return w.call(ctx, "commit", w.commits("new", 0))
}

func (w *world) FoldAll(ctx context.Context, _ worktree.Worktree, _ bool) error {
	return w.call(ctx, "fold", w.commits("folded", 1))
}

func (w *world) Reword(ctx context.Context, _ worktree.Worktree, _ Message, _ bool) error {
	return w.call(ctx, "reword", w.commits("reworded", 1))
}

func (w *world) Squash(ctx context.Context, _ worktree.Worktree, head, parent string, message Message) error {
	w.change(func() { w.squashed = message })
	return w.call(ctx, "squash "+head+" onto "+parent, func() { w.commits("squashed", len(w.snapshot.Commits))() })
}

func (w *world) ResetTo(ctx context.Context, _ worktree.Worktree, commit string) error {
	return w.call(ctx, "reset to "+commit, func() { w.snapshot.Head = commit })
}

func (w *world) MessageOf(context.Context, worktree.Worktree, string) (Message, error) {
	return w.hooked, nil
}

func (w *world) HeadOf(context.Context, worktree.Worktree) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.snapshot.Head, nil
}

func (w *world) Push(ctx context.Context, _ worktree.Worktree, origin string, force, _ bool) error {
	name := "push over " + origin
	if force {
		name = "force " + name
	}
	return w.call(ctx, name, func() { w.snapshot.Origin, w.snapshot.AheadOfOrigin = w.snapshot.Head, nil })
}

func (w *world) Fetch(ctx context.Context, _ worktree.Worktree) error {
	return w.call(ctx, "fetch", nil)
}

func (w *world) RebaseOntoOrigin(ctx context.Context, _ worktree.Worktree) error {
	return w.call(ctx, "rebase", nil)
}

func (w *world) CherryPick(ctx context.Context, _ worktree.Worktree, commits []string) error {
	return w.call(ctx, "pick "+commits[0], nil)
}

func (w *world) CleanUp(ctx context.Context, _ worktree.Worktree, step UnfinishedStep) error {
	w.change(func() { w.cleaned = step })
	return w.call(ctx, "clean up", nil)
}

func (w *world) steps(steps Steps) Steps {
	w.mu.Lock()
	defer w.mu.Unlock()
	steps.Expected = Expected{Head: w.snapshot.Head, Origin: w.snapshot.Origin}
	if steps.Message == (Message{}) {
		steps.Message = Message{Subject: "x"}
	}
	return steps
}

func TestSquashAndForcePush(t *testing.T) {
	w := newWorld(at(1, nil))
	s := w.start(t)
	state, err := s.Do(t.Context(), "s1", w.steps(Steps{Shape: ShapeSquash, Push: PushForce}))
	require.NoError(t, err)
	// The changes are committed first, so that at no moment anything is only staged.
	assert.Equal(t, []string{"commit", "squash new onto c0", "force push over c1"}, w.made())
	assert.Nil(t, state.Problem)
	assert.Equal(t, "squashed", state.Origin)
	assert.Nil(t, state.Undoable, "it is pushed")
	assert.Zero(t, w.stored.Step)
	assert.Equal(t, Undo{What: "squash", Before: "c2", After: "squashed", Origin: "c1"}, w.stored.Undo)
}

func TestUndo(t *testing.T) {
	w := newWorld(at(0, nil))
	s := w.start(t)
	state, err := s.Do(t.Context(), "s1", w.steps(Steps{Shape: ShapeFold}))
	require.NoError(t, err)
	assert.Equal(t, "fold", state.Undoable.What)
	_, err = s.Undo(t.Context(), "s1", Expected{Head: "other"})
	require.ErrorIs(t, err, ErrBranchChanged)
	state, err = s.Undo(t.Context(), "s1", w.steps(Steps{}).Expected)
	require.NoError(t, err)
	assert.Equal(t, "c2", state.Head)
	assert.Nil(t, state.Undoable)
	_, err = s.Undo(t.Context(), "s1", w.steps(Steps{}).Expected)
	require.ErrorAs(t, err, new(*ImpossibleError))
	assert.Equal(t, []string{"fold", "reset to c2"}, w.made())
}

func TestProblemStaysUntilSomethingChanges(t *testing.T) {
	w := newWorld(at(1, nil))
	w.fail["commit"] = &StoppedError{Problem: Problem{Kind: ProblemCommitHook, Output: "lint"}}
	s := w.start(t)
	steps := w.steps(Steps{Shape: ShapeCommit, Push: PushNormal})
	state, err := s.Do(t.Context(), "s1", steps)
	require.NoError(t, err)
	assert.Equal(t, ProblemCommitHook, state.Problem.Kind)
	assert.Equal(t, []string{"commit"}, w.made(), "nothing is pushed after a problem")
	state, err = s.Get(t.Context(), "s1")
	require.NoError(t, err)
	assert.NotNil(t, state.Problem)
	assert.True(t, w.summaries[len(w.summaries)-1].Problem)

	steps.SkipHooks = true
	state, err = s.Do(t.Context(), "s1", steps)
	require.NoError(t, err)
	assert.Nil(t, state.Problem)
	assert.Equal(t, []string{"commit", "commit without hooks", "push over c1"}, w.made())

	for name, change := range map[string]func(){
		"an edit":        func() { w.change(func() { w.snapshot.Files = []FileChange{{Path: "b"}} }) },
		"the agent":      func() { require.True(t, w.turns.TakeForAgent("s1")); w.turns.EndForAgent("s1") },
		"another commit": func() { w.change(func() { w.snapshot.Head = "elsewhere" }) },
	} {
		w.change(func() { w.snapshot = at(1, nil) })
		state, err = s.Do(t.Context(), "s1", w.steps(Steps{Shape: ShapeCommit}))
		require.NoError(t, err)
		require.NotNil(t, state.Problem, name)
		change()
		state, err = s.Get(t.Context(), "s1")
		require.NoError(t, err)
		assert.Nil(t, state.Problem, name)
	}
}

func TestSomebodyElseHasPushed(t *testing.T) {
	w := newWorld(at(1, func(s *Snapshot) { s.Files = nil }))
	w.fail["push over c1"] = &StoppedError{OriginMoved: true, Problem: Problem{Kind: ProblemPush, Message: "moved"}}
	s := w.start(t)
	state, err := s.Do(t.Context(), "s1", w.steps(Steps{Push: PushNormal}))
	require.NoError(t, err)
	assert.Equal(t, []string{"push over c1", "fetch"}, w.made())
	assert.Equal(t, "moved", state.Problem.Message, "nobody knows yet what it was")

	w.change(func() {
		w.snapshot.Origin, w.snapshot.NeverOurs = "t1", []string{"t1"}
		w.snapshot.OnlyOnOrigin = []Commit{commitBy("Priya", "t1", "c1", "Theirs")}
		w.fail["rebase"] = &StoppedError{Problem: Problem{Kind: ProblemConflict, Message: "`a.ts`"}}
	})
	state, err = s.BringIn(t.Context(), "s1", w.steps(Steps{}).Expected)
	require.NoError(t, err)
	assert.Equal(t, "The commit by Priya and yours change the same lines of `a.ts`. Nothing was changed. Put them together in a terminal.", state.Problem.Message)

	// Ours replace something there, so theirs go on top, and count as ours from now on.
	w.change(func() {
		w.snapshot.OnlyOnOrigin = append(w.snapshot.OnlyOnOrigin, commitBy(me, "o1", "c1", "Before"))
	})
	_, err = s.BringIn(t.Context(), "s1", w.steps(Steps{}).Expected)
	require.NoError(t, err)
	assert.Equal(t, "pick t1", w.made()[len(w.made())-1])
	assert.Equal(t, "t1", w.stored.BroughtIn)

	w.change(func() { w.snapshot.Files = []FileChange{{Path: "a"}} })
	_, err = s.BringIn(t.Context(), "s1", w.steps(Steps{}).Expected)
	require.ErrorAs(t, err, new(*ImpossibleError))
}

func TestStepWaitsForNoAgentAndNoAgentForAWorktree(t *testing.T) {
	w := newWorld(at(0, nil))
	s := w.start(t)
	require.True(t, w.turns.TakeForAgent("s1"))
	_, err := s.Do(t.Context(), "s1", w.steps(Steps{Shape: ShapeCommit}))
	require.ErrorIs(t, err, worktree.ErrInUse)
	state, err := s.Get(t.Context(), "s1")
	require.NoError(t, err)
	assert.True(t, state.AgentWorks)
	w.turns.EndForAgent("s1")

	w.change(func() { w.condition = worktree.ConditionMissing })
	_, err = s.Do(t.Context(), "s1", w.steps(Steps{Shape: ShapeCommit}))
	require.ErrorAs(t, err, new(*worktree.ConditionError))
	assert.Empty(t, w.made())
}

// Or the person's next step could be refused because of the one that is done.
func TestTurnEndsBeforeTheAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(at(0, nil))
		s := w.start(t)
		ended := false
		w.turns.WhenEnded(func(string) {
			time.Sleep(time.Second) // An answer that does not wait for the end would be first.
			ended = true
		}, s.AgentEnded)
		_, err := s.Do(t.Context(), "s1", w.steps(Steps{Shape: ShapeCommit}))
		require.NoError(t, err)
		assert.True(t, ended)
	})
}

func TestStepOutlivesItsCallerButNotMinke(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(at(0, nil))
		w.block = "push over "
		s := w.start(t)
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		_, err := s.Do(ctx, "s1", w.steps(Steps{Push: PushNormal}))
		require.ErrorIs(t, err, context.DeadlineExceeded)
		state, err := s.Get(t.Context(), "s1")
		require.NoError(t, err)
		assert.Equal(t, "Pushing", state.Busy)
		assert.False(t, w.turns.TakeForAgent("s1"))
		_, err = s.Do(t.Context(), "s1", w.steps(Steps{Push: PushNormal}))
		require.ErrorIs(t, err, worktree.ErrInUse)

		s.Close()
		unfinished := UnfinishedStep{Kind: "push", Head: "c2", Began: time.Now().Add(-time.Second)}
		assert.Equal(t, unfinished, w.stored.Step)
		w.block = ""
		s = w.start(t)
		require.NoError(t, s.Repair(t.Context()))
		synctest.Wait()
		assert.Equal(t, []string{"push over ", "clean up", "fetch"}, w.made())
		assert.Equal(t, unfinished, w.cleaned)
		assert.Zero(t, w.stored.Step)
	})
}

func TestStepThatHangsIsEnded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(at(0, nil))
		w.block = "commit"
		s := w.start(t)
		state, err := s.Do(t.Context(), "s1", w.steps(Steps{Shape: ShapeCommit}))
		require.NoError(t, err)
		assert.Contains(t, state.Problem.Message, "10 minutes")
		assert.Equal(t, []string{"commit", "clean up"}, w.made())
		assert.Zero(t, w.stored.Step)
		assert.True(t, w.turns.TakeForAgent("s1"))
	})
}

func TestUnforeseenErrorIsNoProblem(t *testing.T) {
	w := newWorld(at(0, nil))
	w.fail["commit"] = errors.New("the disk is gone")
	_, err := w.start(t).Do(t.Context(), "s1", w.steps(Steps{Shape: ShapeCommit}))
	require.ErrorContains(t, err, "the disk is gone")
	assert.Zero(t, w.stored.Step)
	assert.True(t, w.turns.TakeForAgent("s1"))
}

func TestSquashKeepsWhatAHookAddedToTheMessage(t *testing.T) {
	w := newWorld(at(0, nil))
	w.hooked = Message{Subject: "All", Body: "Change-Id: I1"}
	require.NotEmpty(t, w.snapshot.Files)
	_, err := w.start(t).Do(t.Context(), "s1", w.steps(Steps{Shape: ShapeSquash, Message: Message{Subject: "All"}}))
	require.NoError(t, err)
	assert.Equal(t, w.hooked, w.squashed)
}

func TestWhatSomebodyElsePushedIsFetchedEarly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(Snapshot{Head: "c2", Origin: "c1"})
		w.held = []string{"c0", "c1"}
		s := w.start(t)
		saw := func(commit string, again bool) int {
			s.HostSaw("s1", commit, again)
			synctest.Wait()
			return countOf(w.made(), "fetch")
		}
		assert.Zero(t, saw("c1", false), "origin has it, as far as we know")
		assert.Zero(t, saw("c0", false), "the host is behind our own push")
		assert.Equal(t, 1, saw("theirs", false))
		assert.Equal(t, 1, saw("theirs", false), "once is enough")
		assert.Equal(t, 2, saw("theirs", true), "a person waits, and it did not arrive")
	})
}

func countOf(calls []string, name string) (n int) {
	for _, call := range calls {
		if call == name {
			n++
		}
	}
	return n
}

func TestASessionWithoutAWorktreeHasNoBranch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(Snapshot{})
		w.fail["check"] = worktree.ErrNoWorktree
		var log strings.Builder
		s := NewService(Options{Repository: w, Worktrees: w, Git: w, Agent: w, Sandboxes: w, Turns: w.turns, Logger: slog.New(slog.NewTextHandler(&log, nil))})
		w.turns.WhenEnded(func(string) {}, s.AgentEnded)
		ctx := t.Context()

		// Also while the agent works: waiting would not help.
		require.True(t, w.turns.TakeForAgent("s1"))
		for name, call := range map[string]func() error{
			"get":      func() error { _, err := s.Get(ctx, "s1"); return err },
			"diff":     func() error { _, err := s.Diff(ctx, "s1", ScopeAll); return err },
			"position": func() error { _, err := s.Position(ctx, "s1"); return err },
			"do":       func() error { _, err := s.Do(ctx, "s1", Steps{Shape: ShapeCommit}); return err },
			"undo":     func() error { _, err := s.Undo(ctx, "s1", Expected{}); return err },
			"bring in": func() error { _, err := s.BringIn(ctx, "s1", Expected{}); return err },
			"edit":     func() error { _, err := s.Edit(ctx, "s1", Edit{}); return err },
			"rebase":   func() error { _, err := s.Rebase(ctx, "s1", "main", Expected{}); return err },
			"continue": func() error { _, err := s.ContinueRebase(ctx, "s1", Expected{}); return err },
			"cancel":   func() error { _, err := s.CancelRebase(ctx, "s1", Expected{}); return err },
			"message":  func() error { _, err := s.WriteMessage(ctx, "s1", ShapeCommit); return err },
		} {
			require.ErrorIs(t, call(), worktree.ErrNoWorktree, name)
		}

		// The end of a turn is no request of anybody.
		w.turns.EndForAgent("s1")
		s.Opened("s1")
		synctest.Wait()
		s.Close()
		assert.Empty(t, w.made(), "Git was not started")
		assert.Empty(t, log.String())
	})
}
