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

	"github.com/cgund98/minke/backend/internal/domain/keyedlocks"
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
	templates  Templates
	turns      *worktree.Turns
	logger     *slog.Logger
	pushed     func(sessionID string)
	rebased    func(sessionID string)

	ctx        context.Context // Ends when Minke closes. Owns every goroutine.
	cancel     context.CancelFunc
	background sync.WaitGroup

	origins keyedlocks.Locks // Held while something of origin is fetched or pushed.

	mu         sync.Mutex // Guards what follows. Never held during I/O or a wait.
	closing    bool
	busy       map[string]string
	problems   map[string]stoppedAt
	hostSaw    map[string]string // The last commit that was fetched because a host has it.
	refreshing map[string]bool   // True: once more, when the refresh under way is done.
	bases      map[string]baseLook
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
	Templates  Templates
	Turns      *worktree.Turns
	Logger     *slog.Logger
}

// NewService returns a Service.
func NewService(opts Options) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{
		repository: opts.Repository, worktrees: opts.Worktrees, git: opts.Git, agent: opts.Agent, sandboxes: opts.Sandboxes, templates: opts.Templates, turns: opts.Turns, logger: opts.Logger,
		ctx: ctx, cancel: cancel,
		busy: map[string]string{}, problems: map[string]stoppedAt{}, hostSaw: map[string]string{}, pushed: func(string) {}, rebased: func(string) {}, refreshing: map[string]bool{}, bases: map[string]baseLook{},
	}
}

// WhenPushed sets what to call after a push. The function may not wait. Call it before the
// first push.
func (s *Service) WhenPushed(f func(sessionID string)) { s.pushed = f }

// WhenSourceChanged sets what to call when a branch has another source branch, and nothing
// is left to push that would tell of it. The rest is as for WhenPushed.
func (s *Service) WhenSourceChanged(f func(sessionID string)) { s.rebased = f }

// Position returns where a branch is and was. It is much cheaper than Get.
func (s *Service) Position(ctx context.Context, sessionID string) (Position, error) {
	w, err := s.ready(ctx, sessionID)
	if err != nil {
		return Position{}, err
	}
	return s.git.Position(ctx, w)
}

// HostSaw tells that a review host has seen origin's branch at a commit. If somebody else
// has pushed it, it is fetched, so that people learn of it before their own push is
// refused. The lease of a push names its own commit, so no fetch weakens it.
//
// Each commit is fetched once. again tries one that has failed, for a person who waits: a
// fetch may make an SSH agent ask them something.
func (s *Service) HostSaw(sessionID, commit string, again bool) {
	s.mu.Lock()
	known := s.hostSaw[sessionID] == commit
	s.hostSaw[sessionID] = commit
	s.mu.Unlock()
	if known && !again {
		return
	}
	s.start(func() {
		if err := s.fetchSeen(s.ctx, sessionID, commit); err != nil && s.ctx.Err() == nil {
			s.logger.Info("could not fetch what somebody else has pushed", "session", sessionID, "error", err)
		}
	})
}

func (s *Service) fetchSeen(ctx context.Context, sessionID, commit string) error {
	ctx, cancel := context.WithTimeout(ctx, StepTimeout)
	defer cancel()
	defer s.origins.Lock(sessionID)() // A push moves the same ref.
	w, err := s.ready(ctx, sessionID)
	if err != nil {
		return err
	}
	position, err := s.git.Position(ctx, w)
	if err != nil {
		return err
	}
	if position.Origin == "" || position.Origin == commit || slices.Contains(position.Held, commit) {
		return nil // The host is still behind our own push, or it is no news by now.
	}
	if err := s.git.Fetch(ctx, w); err != nil {
		return err
	}
	s.Refresh(sessionID)
	return nil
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
	if err := s.mend(ctx, w, stored); err != nil {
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

// mend ends what a crash or a timeout has left of a step. A carry goes on, a rebase that was
// about to pause is canceled, and one that went on stays paused.
func (s *Service) mend(ctx context.Context, w worktree.Worktree, stored Stored) error {
	if err := s.git.CleanUp(ctx, w, stored.Step); err != nil {
		return err
	}
	switch stored.Step.Kind {
	case stepCarry:
		landed, left, err := s.git.FinishCarry(ctx, w, stored.Step.Carry)
		if err != nil || !landed {
			return err
		}
		if len(left) > 0 {
			s.logger.Warn("files were edited while a Git step was cut off, and stay as they are", "session", w.SessionID, "count", len(left))
		}
		return s.repository.UpdateRewritten(ctx, w.SessionID, stored.Step.Then)
	case stepPause:
		if stored.Paused == nil {
			return nil
		}
		err := s.abandon(ctx, w, *stored.Paused, false)
		var stopped *StoppedError
		if !errors.As(err, &stopped) {
			return err
		}
		state, err := s.read(ctx, w)
		if err == nil {
			s.setProblem(w, state, stopped.Problem)
		}
		return err
	}
	return nil
}

// setProblem says why a step was stopped, until something changes.
func (s *Service) setProblem(w worktree.Worktree, state State, problem Problem) State {
	s.mu.Lock()
	s.problems[w.SessionID] = stoppedAt{problem: problem, head: state.Head, files: state.Files}
	s.mu.Unlock()
	state.Problem = &problem
	s.worktrees.SetSummary(w.SessionID, state.summarize())
	return state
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
	s.start(func() {
		if err := s.noteLooked(s.ctx, sessionID); err != nil && s.ctx.Err() == nil && !hasNoBranch(err) {
			s.logger.Error("could not note that the agent looked at a conflict", "session", sessionID, "error", err)
		}
		s.Refresh(sessionID)
	})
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
	if err != nil && s.ctx.Err() == nil && !errors.As(err, &condition) && !hasNoBranch(err) && !errors.Is(err, worktree.ErrDeleting) {
		s.logger.Warn("could not read a branch", "session", sessionID, "error", err)
	}
}

// hasNoBranch is for work that no person asked for: there is nothing to do, and nothing wrong.
func hasNoBranch(err error) bool {
	return errors.Is(err, worktree.ErrNotFound) || errors.Is(err, worktree.ErrNoWorktree)
}

// Get reads the branch. It returns a *worktree.ConditionError when there is no worktree
// to read it in.
func (s *Service) Get(ctx context.Context, sessionID string) (State, error) {
	w, err := s.ready(ctx, sessionID)
	if err != nil {
		return State{}, err
	}
	state, err := s.read(ctx, w)
	if err != nil || !state.isEnded || state.Busy != "" {
		return state, err
	}
	settled, err := s.settle(ctx, sessionID)
	if errors.Is(err, errSettled) {
		return s.read(ctx, w)
	}
	if err != nil {
		if !errors.Is(err, worktree.ErrInUse) && ctx.Err() == nil {
			s.logger.Error("could not put changes back after a rebase", "session", sessionID, "error", err)
		}
		return state, nil // Blocked, and the next look tries again.
	}
	return settled, nil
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
	if stored.Paused != nil && snapshot.PausedAt == nil {
		state.isEnded = snapshot.howEnded(*stored.Paused) != endedElsewhere
		if state.PauseLost = !state.isEnded; state.PauseLost {
			state.Blocked += " Your uncommitted changes from before are in `" + s.git.SetAsideRef(w, stored.Paused.SetAside) + "`. Cancel to forget the rebase. They stay there."
		}
	}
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
	stepCarry   = "carry" // Files change with the branch.
	// stepPause is for a rebase that is about to pause, or is canceled.
	stepPause    = "pause"
	stepContinue = "continue"
	StepBringIn  = "bring_in"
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
	// Also while the agent works, no turn would help a session without a branch of its own.
	if _, _, err := s.worktrees.LastKnown(ctx, sessionID); err != nil {
		return State{}, err
	}
	end, ok := s.turns.TakeForGit(sessionID)
	if !ok {
		if _, err := s.ready(ctx, sessionID); errors.Is(err, worktree.ErrDeleting) {
			return State{}, err
		}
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
	var stopped *StoppedError
	if errors.As(workErr, &stopped) {
		// Until its problem is noted, or a reader would think that all is well.
		defer s.setBusy(w.SessionID, "")
	} else {
		s.setBusy(w.SessionID, "")
	}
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
	if workErr != nil && !errors.As(workErr, &stopped) {
		// Nobody knows how far it got, such as on a full disk.
		if err := s.cleanUp(context.WithoutCancel(ctx), w); err != nil {
			return State{}, errors.Join(workErr, err)
		}
	}
	storeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storeTimeout)
	defer cancel()
	if err := s.repository.UpdateStep(storeCtx, w.SessionID, UnfinishedStep{}); err != nil {
		return State{}, errors.Join(workErr, err)
	}
	if workErr != nil && stopped == nil {
		return State{}, workErr
	}
	if w, err = s.ready(context.WithoutCancel(ctx), w.SessionID); err != nil { // Its source branch may be another one.
		return State{}, err
	}
	after, err := s.read(context.WithoutCancel(ctx), w)
	after.Busy = ""
	if err == nil && after.Base != state.Base && after.Origin == after.Head {
		s.rebased(w.SessionID)
	}
	if err != nil || stopped == nil || stopped.OriginMoved && len(after.Theirs) > 0 {
		return after, err // Theirs says it better than any output.
	}
	s.logger.Info("a Git step was stopped", "session", w.SessionID, "kind", stopped.Problem.Kind)
	return s.setProblem(w, after, stopped.Problem), nil
}

func (s *Service) cleanUp(ctx context.Context, w worktree.Worktree) error {
	ctx, cancel := context.WithTimeout(ctx, repairTimeout)
	defer cancel()
	stored, err := s.repository.GetByID(ctx, w.SessionID)
	if err != nil || stored.Step.Kind == "" {
		return err
	}
	return s.mend(ctx, w, stored)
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
	return s.note(ctx, w, UnfinishedStep{Kind: kind, Head: head})
}

func (s *Service) note(ctx context.Context, w worktree.Worktree, step UnfinishedStep) error {
	step.Began = time.Now()
	return s.repository.UpdateStep(ctx, w.SessionID, step)
}

func (s *Service) reshape(ctx context.Context, w worktree.Worktree, state State, steps Steps) error {
	kind, words, what := stepRewrite, "Squashing", undoSquash
	switch steps.Shape {
	case ShapeCommit:
		kind, words, what = stepCommit, "Committing", ""
	case ShapeFold:
		words, what = "Committing", undoFold
	case ShapeReword:
		words, what = "Saving the message", undoMessage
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
	return s.repository.UpdateUndo(ctx, w.SessionID, Undo{What: what, Before: state.Head, After: head, Origin: state.Origin})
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
	defer s.origins.Lock(w.SessionID)()
	err := s.git.Push(ctx, w, steps.Expected.Origin, steps.Push == PushForce, steps.SkipHooks)
	var stopped *StoppedError
	if errors.As(err, &stopped) && stopped.OriginMoved {
		if fetchErr := s.git.Fetch(ctx, w); fetchErr != nil {
			s.logger.Warn("could not fetch what somebody else has pushed", "session", w.SessionID, "error", fetchErr)
		}
	}
	if err == nil {
		s.pushed(w.SessionID)
	}
	return err
}

// Undo takes back the last change to commits, until something is pushed. Newer edits to files
// are kept.
func (s *Service) Undo(ctx context.Context, sessionID string, expected Expected) (State, error) {
	return s.change(ctx, sessionID, func(state State) error {
		switch {
		case state.Head != expected.Head || state.Origin != expected.Origin:
			return ErrBranchChanged
		case state.Undoable == nil:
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
		if undo := stored.Undo; undo.Carry {
			return s.land(ctx, w, state.Head, undo.Before, false, Rewritten{
				BaseBranch: undo.BaseBranch, BaseCommit: undo.BaseCommit, Retarget: undo.BaseBranch != "" && undo.BaseBranch != w.BaseBranch,
			})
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
		case state.closed() != "":
			return impossible("%s", state.closed())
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
