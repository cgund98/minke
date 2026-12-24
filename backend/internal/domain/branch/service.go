package branch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

const (
	// StepTimeout is long, because hooks may run tests.
	StepTimeout = 10 * time.Minute
	// storeTimeout is for what must still be stored when a step was cut off.
	storeTimeout  = 2 * time.Second
	repairTimeout = 10 * time.Second // For each session.
)

// Service reads the branches of all sessions and changes them, one step at a time for
// each. A step goes on when its caller leaves.
type Service struct {
	repository Repository
	worktrees  Worktrees
	git        Git
	agent      Agent
	sandboxes  Sandboxes
	turns      *worktree.Turns
	logger     *slog.Logger

	ctx        context.Context // Ends when Minke closes. Owns every goroutine.
	cancel     context.CancelFunc
	background sync.WaitGroup

	mu         sync.Mutex // Guards what follows. Never held during I/O or a wait.
	closing    bool
	busy       map[string]string
	problems   map[string]stoppedAt
	refreshing map[string]bool // True: once more, when the refresh under way is done.
}

// stoppedAt is a problem and the branch as it was then. When that changes, by the agent
// or in an editor, the problem may be solved.
type stoppedAt struct {
	problem Problem
	head    string
	files   []FileChange
}

// Options is what a Service needs.
type Options struct {
	Repository Repository
	Worktrees  Worktrees
	Git        Git
	Agent      Agent
	Sandboxes  Sandboxes
	Turns      *worktree.Turns
	Logger     *slog.Logger
}

// NewService returns a Service.
func NewService(opts Options) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{
		repository: opts.Repository, worktrees: opts.Worktrees, git: opts.Git, agent: opts.Agent, sandboxes: opts.Sandboxes, turns: opts.Turns, logger: opts.Logger,
		ctx: ctx, cancel: cancel,
		busy: map[string]string{}, problems: map[string]stoppedAt{}, refreshing: map[string]bool{},
	}
}

// Repair takes back what a crash has cut off in the middle of a step. Call it before any
// agent can start.
func (s *Service) Repair(ctx context.Context) error {
	ids, err := s.repository.ListUnfinished(ctx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.repairOne(ctx, id); err != nil {
			s.logger.Error("could not repair a branch", "session", id, "error", err)
		}
	}
	return ctx.Err()
}

func (s *Service) repairOne(ctx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(ctx, repairTimeout)
	defer cancel()
	stored, err := s.repository.GetByID(ctx, id)
	if err != nil {
		return err
	}
	w, status, err := s.worktrees.Check(ctx, id)
	if err != nil {
		return err
	}
	if status.Condition != worktree.ConditionReady {
		return nil // Not now. The step stays stored, for a later start.
	}
	s.logger.Info("cleaning up after a Git step that was cut off", "session", id, "step", stored.Step.Kind)
	if err := s.git.CleanUp(ctx, w, stored.Step); err != nil {
		return err
	}
	if stored.Step.Kind == stepPush {
		// It may have arrived. Without a network, the next push finds out.
		s.start(func() {
			if err := s.git.Fetch(s.ctx, w); err != nil {
				s.logger.Info("could not ask origin about a push that was cut off", "session", id, "error", err)
			}
			s.Refresh(id)
		})
	}
	return s.repository.UpdateStep(ctx, id, UnfinishedStep{})
}

// ReadAll reads every branch once in the background, for the list of sessions.
func (s *Service) ReadAll(sessions SessionLister) {
	s.start(func() {
		all, err := sessions.List(s.ctx)
		if err != nil {
			s.logger.Error("could not list the branches", "error", err)
			return
		}
		for _, w := range all { // One after another: this is not urgent.
			if w.State == worktree.StateCreated {
				s.refresh(w.SessionID)
			}
		}
	})
}

// start runs f in the background, unless Minke is closing.
func (s *Service) start(f func()) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return false
	}
	s.background.Go(f)
	return true
}

// Close ends the step under way. The next start cleans up after it.
func (s *Service) Close() {
	s.mu.Lock()
	s.closing = true
	s.mu.Unlock()
	s.cancel()
	s.background.Wait()
}

// AgentEnded is for the end of a turn: the agent may have changed anything, and has
// probably solved what it was asked to.
func (s *Service) AgentEnded(sessionID string) {
	s.mu.Lock()
	delete(s.problems, sessionID)
	s.mu.Unlock()
	s.Refresh(sessionID)
}

// Refresh reads a branch again in the background, for the list of sessions.
func (s *Service) Refresh(sessionID string) {
	s.mu.Lock()
	_, running := s.refreshing[sessionID]
	s.refreshing[sessionID] = running
	s.mu.Unlock()
	if running {
		return
	}
	started := s.start(func() {
		for {
			s.refresh(sessionID)
			s.mu.Lock()
			again := s.refreshing[sessionID] && !s.closing
			s.refreshing[sessionID] = false
			if !again {
				delete(s.refreshing, sessionID)
			}
			s.mu.Unlock()
			if !again {
				return
			}
		}
	})
	if !started {
		s.mu.Lock()
		delete(s.refreshing, sessionID)
		s.mu.Unlock()
	}
}

func (s *Service) refresh(sessionID string) {
	_, err := s.Get(s.ctx, sessionID)
	var condition *worktree.ConditionError
	if err != nil && s.ctx.Err() == nil && !errors.As(err, &condition) && !errors.Is(err, worktree.ErrNotFound) {
		s.logger.Warn("could not read a branch", "session", sessionID, "error", err)
	}
}

// Get reads the branch. It returns a *worktree.ConditionError when there is no worktree
// to read it in.
func (s *Service) Get(ctx context.Context, sessionID string) (State, error) {
	w, err := s.ready(ctx, sessionID)
	if err != nil {
		return State{}, err
	}
	return s.read(ctx, w)
}

func (s *Service) ready(ctx context.Context, sessionID string) (worktree.Worktree, error) {
	w, status, err := s.worktrees.Check(ctx, sessionID)
	if err == nil && status.Condition != worktree.ConditionReady {
		err = &worktree.ConditionError{Status: status}
	}
	return w, err
}

func (s *Service) read(ctx context.Context, w worktree.Worktree) (State, error) {
	stored, err := s.repository.GetByID(ctx, w.SessionID)
	if err != nil {
		return State{}, err
	}
	snapshot, err := s.git.Read(ctx, w, stored)
	if err != nil {
		return State{}, err
	}
	state := describe(w, snapshot, stored)
	s.mu.Lock()
	state.Busy = s.busy[w.SessionID]
	if stopped, ok := s.problems[w.SessionID]; ok {
		if state.Busy == "" && (stopped.head != state.Head || !reflect.DeepEqual(stopped.files, state.Files)) {
			delete(s.problems, w.SessionID)
		} else {
			state.Problem = &stopped.problem
		}
	}
	s.mu.Unlock()
	state.AgentWorks = s.turns.AgentWorks(w.SessionID)
	s.worktrees.SetSummary(w.SessionID, state.summarize())
	return state, nil
}

// Diff returns what has changed.
func (s *Service) Diff(ctx context.Context, sessionID string, scope Scope) ([]FileDiff, error) {
	w, err := s.ready(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	return s.git.Diff(ctx, w, scope)
}

// The kinds of steps, as they are stored.
const (
	stepCommit  = "commit"
	stepRewrite = "rewrite"
	stepPush    = "push"
	StepBringIn = "bring_in"
)

// Do does the steps and returns the branch as it is then. A hook or a server that stops
// one is not an error: the state holds the problem.
func (s *Service) Do(ctx context.Context, sessionID string, steps Steps) (State, error) {
	return s.change(ctx, sessionID, func(state State) error { return state.check(steps) },
		func(ctx context.Context, w worktree.Worktree, state State) error {
			if steps.Shape != ShapeNone {
				if err := s.reshape(ctx, w, state, steps); err != nil {
					return err
				}
			}
			if steps.Push == PushNone {
				return nil
			}
			return s.push(ctx, w, state, steps)
		})
}

// change runs work while the agent waits. It belongs to the Service, so it goes on when
// ctx ends.
func (s *Service) change(ctx context.Context, sessionID string, check func(State) error, work func(context.Context, worktree.Worktree, State) error) (State, error) {
	end, ok := s.turns.TakeForGit(sessionID)
	if !ok {
		return State{}, worktree.ErrInUse
	}
	// Only now, because deleting and restoring wait for this turn.
	w, err := s.ready(ctx, sessionID)
	if err != nil {
		end()
		return State{}, err
	}
	type result struct {
		state State
		err   error
	}
	done := make(chan result, 1)
	started := s.start(func() {
		ctx, cancel := context.WithTimeout(s.ctx, StepTimeout)
		defer cancel()
		state, err := s.runSteps(ctx, w, check, work)
		end() // Before the answer, or the person's next step could be refused.
		done <- result{state, err}
	})
	if !started {
		end()
		return State{}, worktree.ErrClosing
	}
	select {
	case r := <-done:
		return r.state, r.err
	case <-ctx.Done():
		return State{}, ctx.Err()
	}
}

func (s *Service) runSteps(ctx context.Context, w worktree.Worktree, check func(State) error, work func(context.Context, worktree.Worktree, State) error) (State, error) {
	state, err := s.read(ctx, w)
	if err != nil {
		return State{}, err
	}
	if err := check(state); err != nil {
		return State{}, err
	}
	s.mu.Lock()
	delete(s.problems, w.SessionID)
	s.mu.Unlock()

	workErr := work(ctx, w, state)
	s.setBusy(w.SessionID, "")
	if errors.Is(ctx.Err(), context.Canceled) {
		return State{}, worktree.ErrClosing // The step stays stored, for the next start.
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		// Git was ended in the middle of it, as by a crash.
		workErr = &StoppedError{Problem: Problem{Kind: ProblemCommit, Message: "It did not finish in 10 minutes, and was stopped."}}
		if err := s.cleanUp(context.WithoutCancel(ctx), w); err != nil {
			return State{}, err // The step stays stored, for the next start.
		}
	}
	storeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storeTimeout)
	defer cancel()
	if err := s.repository.UpdateStep(storeCtx, w.SessionID, UnfinishedStep{}); err != nil {
		return State{}, errors.Join(workErr, err)
	}
	var stopped *StoppedError
	if workErr != nil && !errors.As(workErr, &stopped) {
		return State{}, workErr
	}
	after, err := s.read(context.WithoutCancel(ctx), w)
	if err != nil || stopped == nil || stopped.OriginMoved && len(after.Theirs) > 0 {
		return after, err // Theirs says it better than any output.
	}
	s.logger.Info("a Git step was stopped", "session", w.SessionID, "kind", stopped.Problem.Kind)
	s.mu.Lock()
	s.problems[w.SessionID] = stoppedAt{problem: stopped.Problem, head: after.Head, files: after.Files}
	s.mu.Unlock()
	after.Problem = &stopped.Problem
	s.worktrees.SetSummary(w.SessionID, after.summarize())
	return after, nil
}

func (s *Service) cleanUp(ctx context.Context, w worktree.Worktree) error {
	ctx, cancel := context.WithTimeout(ctx, repairTimeout)
	defer cancel()
	stored, err := s.repository.GetByID(ctx, w.SessionID)
	if err != nil || stored.Step.Kind == "" {
		return err
	}
	return s.git.CleanUp(ctx, w, stored.Step)
}

func (s *Service) setBusy(sessionID, words string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if words == "" {
		delete(s.busy, sessionID)
	} else {
		s.busy[sessionID] = words
	}
}

// begin notes a step before Git changes anything, so that a crash leaves a trace.
func (s *Service) begin(ctx context.Context, w worktree.Worktree, kind, words, head string) error {
	s.setBusy(w.SessionID, words)
	return s.repository.UpdateStep(ctx, w.SessionID, UnfinishedStep{Kind: kind, Head: head, Began: time.Now()})
}

func (s *Service) reshape(ctx context.Context, w worktree.Worktree, state State, steps Steps) error {
	kind, words, what := stepRewrite, "Squashing", "squash"
	switch steps.Shape {
	case ShapeCommit:
		kind, words, what = stepCommit, "Committing", ""
	case ShapeFold:
		words, what = "Committing", "fold"
	case ShapeReword:
		words, what = "Saving the message", "new message"
	case ShapeNone, ShapeSquash:
	}
	if err := s.begin(ctx, w, kind, words, state.Head); err != nil {
		return err
	}
	var err error
	switch steps.Shape {
	case ShapeNone:
	case ShapeCommit:
		err = s.git.CommitAll(ctx, w, steps.Message, steps.SkipHooks)
	case ShapeFold:
		err = s.git.FoldAll(ctx, w, steps.SkipHooks)
	case ShapeReword:
		err = s.git.Reword(ctx, w, steps.Message, steps.SkipHooks)
	case ShapeSquash:
		err = s.squash(ctx, w, state, steps)
	}
	if err != nil || what == "" {
		return err
	}
	head, err := s.git.HeadOf(ctx, w)
	if err != nil {
		return err
	}
	return s.repository.UpdateUndo(ctx, w.SessionID, Undo{What: what, Before: state.Head, After: head})
}

// squash first commits what is not committed, so that hooks see the real content with
// the final message. The branch is never without its commits: a crash leaves one too many.
func (s *Service) squash(ctx context.Context, w worktree.Worktree, state State, steps Steps) error {
	head, message := state.Head, steps.Message
	if len(state.Files) > 0 {
		if err := s.git.CommitAll(ctx, w, steps.Message, steps.SkipHooks); err != nil {
			return err
		}
		var err error
		if head, err = s.git.HeadOf(ctx, w); err != nil {
			return err
		}
		if message, err = s.git.MessageOf(ctx, w, head); err != nil {
			return err
		}
	}
	oldest := state.Commits[len(state.Commits)-1]
	return s.git.Squash(ctx, w, head, oldest.Parents[0], message)
}

func (s *Service) push(ctx context.Context, w worktree.Worktree, state State, steps Steps) error {
	words := "Pushing"
	if steps.Push == PushForce {
		words = "Force pushing"
	}
	if err := s.begin(ctx, w, stepPush, words, state.Head); err != nil {
		return err
	}
	err := s.git.Push(ctx, w, steps.Expected.Origin, steps.Push == PushForce, steps.SkipHooks)
	var stopped *StoppedError
	if errors.As(err, &stopped) && stopped.OriginMoved {
		if fetchErr := s.git.Fetch(ctx, w); fetchErr != nil {
			s.logger.Warn("could not fetch what somebody else has pushed", "session", w.SessionID, "error", fetchErr)
		}
	}
	return err
}

// Undo takes back the last fold, squash, or new message, while origin does not have it.
// Files stay as they are, so newer edits are kept.
func (s *Service) Undo(ctx context.Context, sessionID string, expected Expected) (State, error) {
	return s.change(ctx, sessionID, func(state State) error {
		switch {
		case state.Head != expected.Head || state.Origin != expected.Origin:
			return ErrBranchChanged
		case state.Undoable == "":
			return impossible("There is nothing to undo.")
		}
		return nil
	}, func(ctx context.Context, w worktree.Worktree, state State) error {
		stored, err := s.repository.GetByID(ctx, sessionID)
		if err != nil {
			return err
		}
		if err := s.begin(ctx, w, stepRewrite, "Undoing", state.Head); err != nil {
			return err
		}
		if err := s.git.ResetTo(ctx, w, stored.Undo.Before); err != nil {
			return err
		}
		return s.repository.UpdateUndo(ctx, sessionID, Undo{})
	})
}

// BringIn puts what somebody else has pushed together with what is here. Nothing changes
// when both have changed the same lines.
func (s *Service) BringIn(ctx context.Context, sessionID string, expected Expected) (State, error) {
	return s.change(ctx, sessionID, func(state State) error {
		switch {
		case state.Blocked != "":
			return impossible("%s", state.Blocked)
		case state.Head != expected.Head || state.Origin != expected.Origin:
			return ErrBranchChanged
		case len(state.Theirs) == 0:
			return impossible("Nobody else has pushed.")
		case len(state.Files) > 0:
			return impossible("Commit your changes first.")
		}
		return nil
	}, func(ctx context.Context, w worktree.Worktree, state State) error {
		words := "Bringing in 1 commit"
		if n := len(state.Theirs); n > 1 {
			words = fmt.Sprintf("Bringing in %d commits", n)
		}
		if err := s.begin(ctx, w, StepBringIn, words, state.Head); err != nil {
			return err
		}
		if len(state.Replaced) == 0 {
			return named(s.git.RebaseOntoOrigin(ctx, w), state.Theirs)
		}
		// Ours replace what is on origin, so theirs go on top.
		var commits []string
		for _, commit := range slices.Backward(state.Theirs) {
			commits = append(commits, commit.SHA)
		}
		if err := s.git.CherryPick(ctx, w, commits); err != nil {
			return named(err, state.Theirs)
		}
		return s.repository.UpdateBroughtIn(ctx, sessionID, state.Origin)
	})
}

// named says whose commits are in conflict with ours.
func named(err error, theirs []Commit) error {
	var stopped *StoppedError
	if !errors.As(err, &stopped) || stopped.Problem.Kind != ProblemConflict {
		return err
	}
	var authors []string
	for _, commit := range theirs {
		if !slices.Contains(authors, commit.AuthorName) {
			authors = append(authors, commit.AuthorName)
		}
	}
	what := "commit"
	if len(theirs) > 1 {
		what = "commits"
	}
	stopped.Problem.Message = fmt.Sprintf("The %s by %s and yours change the same lines of %s. Nothing was changed. Put them together in a terminal.",
		what, strings.Join(authors, " and "), stopped.Problem.Message)
	return stopped
}
