package session

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/cgund98/minke/backend/internal/domain/sandbox"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

// DeletionPhase is how far a deletion is, as it is stored. A crash changes nothing about it:
// every step can be done again.
type DeletionPhase string

// The phases.
const (
	DeletionNone DeletionPhase = ""
	// DeletionStopping ends the agent and the sandbox, and then looks once more for changes.
	// Nothing is deleted yet, so there is a way back.
	DeletionStopping DeletionPhase = "stopping"
	// DeletionRemoving means that something may be gone already.
	DeletionRemoving DeletionPhase = "removing"
)

// DeletionState is what a deletion is doing.
type DeletionState string

// The states.
const (
	// DeletionWorking goes on by itself, also after a failure or two.
	DeletionWorking DeletionState = "working"
	// DeletionWaiting is until Docker, or what runs VMs, answers again.
	DeletionWaiting DeletionState = "waiting"
	// DeletionNeedsYou has a Problem that a person can solve.
	DeletionNeedsYou DeletionState = "needs_you"
)

// ProblemKind is what keeps a session from being deleted.
type ProblemKind string

// The kinds.
const (
	ProblemChanges        ProblemKind = "changes" // Would be lost.
	ProblemProjectMissing ProblemKind = "project_missing"
	ProblemSandbox        ProblemKind = "sandbox"
	ProblemWorktree       ProblemKind = "worktree"
	ProblemFiles          ProblemKind = "files" // Minke's own, about the session.
)

// Deletion is what is known about a session's deletion. It is not stored: the next start
// finds the same problem again, or that it is solved.
type Deletion struct {
	State     DeletionState
	CanCancel bool // Nothing is deleted yet, and no step runs.
	Problem   *DeletionProblem
}

// DeletionProblem is why a deletion does not go on.
type DeletionProblem struct {
	Kind    ProblemKind
	Message string // For people.
	Folder  string // What is left, and where. Empty when that is not the problem.
	Losses  worktree.Losses
}

// Errors of deletions.
var (
	// ErrDeleting is for every change to a session that is being deleted.
	ErrDeleting = worktree.ErrDeleting
	// ErrNotCancelable means that something may be deleted already, or that a step runs.
	ErrNotCancelable = errors.New("the deletion cannot be canceled now")
)

const (
	// stopTimeout is for the end of the agent and of everything in the sandbox.
	stopTimeout = 30 * time.Second
	// lookTimeout is for Git, which looks through all files and has a limit of its own.
	lookTimeout = 2 * time.Minute
	// deleteTimeout is for the files too: a worktree may hold very many.
	deleteTimeout = 10 * time.Minute
	// slowPause is between tries that are not likely to help.
	slowPause = 5 * time.Minute
	// changePause lets a sandbox settle that has just changed.
	changePause = time.Second
)

// shortPauses follow the first failures, of which nobody is told.
var shortPauses = []time.Duration{5 * time.Second, 30 * time.Second}

// deletion is the job that deletes one session.
type deletion struct {
	id      string
	unblock func()        // Lets the agent and Git work in the worktree again.
	asked   chan struct{} // Holds one: try again now.
	changed chan struct{} // Holds one: the sandbox is not what it was.

	// acting is held by whoever changes what is stored: the job during a try, and a request
	// only when no try runs.
	acting sync.Mutex
	ended  bool // Guarded by acting. The session is gone, or is an ordinary one again.

	shown Deletion // Guarded by the Service's mu.
}

func signal(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

// Delete forgets a session, with its attachments and its agent's settings. The branch and
// the conversations stay. With worktree.RemovalRemove, it returns a *worktree.LossesError and
// changes nothing when something would be lost. The folder of a project is never touched,
// whatever removal says.
//
// It returns once the deletion is stored. A job does the rest, and the next start goes on
// with it. For a session in deletion, it tries again now, and a removal that asks for less
// care than the stored one replaces that. It returns a *worktree.LossesError when that would
// lose more than the person was asked about, and ErrInUse when it is too late to keep a
// worktree that a step may be deleting.
func (s *Service) Delete(ctx context.Context, id string, removal worktree.Removal) error {
	session, err := s.repository.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if session.Deleting() {
		return s.deleteAgain(ctx, id, removal)
	}
	unblock, ok := s.turns.Block(id)
	if !ok {
		return worktree.ErrInUse // Such as a push. Nobody wants to lose half of it.
	}
	begun := false
	defer func() {
		if !begun {
			unblock()
		}
	}()
	if err := s.checkRemoval(ctx, session, removal); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	phase := DeletionRemoving
	if removal == worktree.RemovalRemove && session.Worktree != nil {
		phase = DeletionStopping
	}
	s.changing.Lock()
	defer s.changing.Unlock()
	if s.ctx.Err() != nil {
		return sandbox.ErrClosing
	}
	stored, err := s.repository.StartDeletion(context.WithoutCancel(ctx), id, phase, removal)
	if err != nil {
		return err
	}
	if !stored {
		return ErrNotFound
	}
	begun = true
	d := s.addDeletion(id, unblock)
	s.show(d, Deletion{State: DeletionWorking})
	s.jobs.Go(func() { s.runDeletion(d) })
	return nil
}

func (s *Service) deleteAgain(ctx context.Context, id string, removal worktree.Removal) error {
	s.changing.Lock() // Or it could be stored, but have no job yet.
	d := s.findDeletion(id)
	s.changing.Unlock()
	if d != nil {
		if !d.acting.TryLock() { // A step runs. If it finds a problem, it asks.
			return s.refuseToKeep(ctx, id, removal)
		}
		defer d.acting.Unlock()
	}
	session, err := s.repository.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if d == nil || d.ended {
		return ErrDeleting // It was canceled just now, or Minke is closing.
	}
	if removal == worktree.RemovalDiscard {
		if err := s.askAgain(ctx, d, session); err != nil {
			return err
		}
	}
	if carelessness(removal) > carelessness(session.Removal) {
		if _, err := s.repository.StartRemoving(context.WithoutCancel(ctx), id, removal); err != nil {
			return err
		}
	}
	s.show(d, Deletion{State: DeletionWorking})
	signal(d.asked)
	return nil
}

// refuseToKeep does not promise to leave a folder that is being deleted.
func (s *Service) refuseToKeep(ctx context.Context, id string, removal worktree.Removal) error {
	if removal != worktree.RemovalKeep {
		return nil
	}
	session, err := s.repository.GetByID(ctx, id)
	if err == nil && session.Worktree != nil && session.Removal != worktree.RemovalKeep {
		return worktree.ErrInUse
	}
	return err
}

// askAgain looks for changes that came after the person was asked about others, which may be
// days ago. The caller holds acting.
func (s *Service) askAgain(ctx context.Context, d *deletion, session Session) error {
	shown := s.deletionOf(d.id)
	if shown == nil || shown.Problem == nil || shown.Problem.Kind != ProblemChanges {
		return nil
	}
	err := s.checkRemoval(ctx, session, worktree.RemovalRemove)
	var losses *worktree.LossesError
	if !errors.As(err, &losses) {
		return err
	}
	if losses.Losses == shown.Problem.Losses {
		return nil
	}
	next, problem := *shown, *shown.Problem
	problem.Losses = losses.Losses
	next.Problem = &problem
	s.show(d, next)
	return err
}

// carelessness orders what may become of a worktree. A request never makes a deletion ask
// again about what a person has decided.
func carelessness(removal worktree.Removal) int {
	return slices.Index([]worktree.Removal{worktree.RemovalRemove, worktree.RemovalDiscard, worktree.RemovalKeep}, removal)
}

// CancelDeletion makes it an ordinary session again. Its sandbox stays stopped, and its
// messages wait. It returns ErrNotCancelable once something may be deleted.
func (s *Service) CancelDeletion(ctx context.Context, id string) error {
	if _, err := s.repository.GetByID(ctx, id); err != nil {
		return err
	}
	d := s.findDeletion(id)
	if d == nil || !d.acting.TryLock() {
		return ErrNotCancelable
	}
	defer d.acting.Unlock()
	if d.ended {
		return ErrNotCancelable
	}
	ctx = context.WithoutCancel(ctx)
	canceled, err := s.repository.CancelDeletion(ctx, id)
	if err != nil {
		return err
	}
	if !canceled {
		return ErrNotCancelable
	}
	if err := s.sandboxes.Supervise(ctx, id); err != nil {
		s.logger.Error("could not take care of a sandbox", "session", id, "error", err)
	}
	s.worktrees.StartCreating(id) // It does nothing for one that is finished.
	s.endDeletion(d, true)
	return nil
}

// ResumeDeletions goes on with the deletions that Repair has found. Call it once all that
// they delete from has started.
func (s *Service) ResumeDeletions() {
	s.changing.Lock()
	defer s.changing.Unlock()
	if s.ctx.Err() != nil {
		return
	}
	s.jobs.Go(func() {
		s.sandboxes.WatchChanges(s.ctx, func(id string) {
			if d := s.findDeletion(id); d != nil {
				signal(d.changed)
			}
		})
	})
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range s.deletions {
		s.jobs.Go(func() { s.runDeletion(d) })
	}
}

func (s *Service) addDeletion(id string, unblock func()) *deletion {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := &deletion{
		id: id, unblock: unblock, asked: make(chan struct{}, 1), changed: make(chan struct{}, 1),
		shown: Deletion{State: DeletionWorking},
	}
	s.deletions[id] = d
	return d
}

func (s *Service) findDeletion(id string) *deletion {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.deletions[id]
}

// deletionOf returns what to show, or nil for an ordinary session.
func (s *Service) deletionOf(id string) *Deletion {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d := s.deletions[id]; d != nil {
		return new(d.shown)
	}
	return nil
}

// show tells everybody. The lock keeps the events in order.
func (s *Service) show(d *deletion, now Deletion) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d.shown = now
	s.events.Publish(NewDeletionChanged(d.id, &now))
}

// endDeletion needs acting.
func (s *Service) endDeletion(d *deletion, canceled bool) {
	d.ended = true
	signal(d.asked) // The job ends, if it waits.
	s.mu.Lock()
	delete(s.deletions, d.id)
	if canceled { // Otherwise the session is gone, which the overview tells.
		s.events.Publish(NewDeletionChanged(d.id, nil))
	}
	s.mu.Unlock()
	d.unblock()
}

// failedStep is why a try has ended.
type failedStep struct {
	step    string // For the log, and to count.
	problem DeletionProblem
	err     error
}

// runDeletion tries until the session is gone, the deletion is canceled, or Minke closes.
func (s *Service) runDeletion(d *deletion) {
	failures, failing := 0, ""
	for s.ctx.Err() == nil {
		d.acting.Lock()
		if d.ended {
			d.acting.Unlock()
			return
		}
		drain(d.asked)
		drain(d.changed)
		if s.deletionOf(d.id).State != DeletionWorking {
			s.show(d, Deletion{State: DeletionWorking})
		}
		phase, failed := s.tryDeletion(d)
		if failed == nil || s.ctx.Err() != nil || errors.Is(failed.err, sandbox.ErrClosing) {
			d.acting.Unlock()
			return
		}
		s.logger.Warn("could not go on deleting a session", "session", d.id, "step", failed.step, "error", failed.err)

		next := Deletion{State: DeletionNeedsYou, CanCancel: phase == DeletionStopping, Problem: &failed.problem}
		pause, whenChanged := slowPause, false
		switch {
		case errors.Is(failed.err, sandbox.ErrUnavailable):
			next.State, next.Problem, whenChanged = DeletionWaiting, nil, true
		case failed.problem.Kind == ProblemChanges:
			pause = 0 // Only a person can say.
		case failed.problem.Kind == ProblemProjectMissing:
		default:
			if failing != failed.step {
				failures, failing = 0, failed.step
			}
			if failures < len(shortPauses) {
				next.State, next.Problem, pause = DeletionWorking, nil, shortPauses[failures]
			}
			failures++
		}
		s.show(d, next)
		d.acting.Unlock()
		s.waitForNextTry(d, pause, whenChanged)
	}
}

func drain(c chan struct{}) {
	select {
	case <-c:
	default:
	}
}

// waitForNextTry returns after the pause, if there is one, or when somebody asks. With
// whenChanged, it also returns when what runs the sandbox answers again.
func (s *Service) waitForNextTry(d *deletion, pause time.Duration, whenChanged bool) {
	timer := time.NewTimer(pause)
	defer timer.Stop()
	over := timer.C
	if pause == 0 {
		over = nil
	}
	var changed chan struct{}
	if whenChanged {
		changed = d.changed
	}
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-d.asked:
			return
		case <-over:
			return
		case <-changed:
			if s.sandboxCanAnswer(d.id) {
				changed = nil
				timer.Reset(changePause)
			}
		}
	}
}

func (s *Service) sandboxCanAnswer(id string) bool {
	status, err := s.sandboxes.Status(id)
	return err != nil || s.sandboxes.Runtimes()[status.Runtime].Up
}

// tryDeletion does all that is left to do. It returns nil when nothing is, and the phase that
// it has reached.
func (s *Service) tryDeletion(d *deletion) (DeletionPhase, *failedStep) {
	session, err := s.repository.GetByID(s.ctx, d.id)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return DeletionRemoving, ownFiles("read the session", err)
	}
	if err == nil && session.DeletionPhase == DeletionStopping {
		if failed := s.stopForDeletion(session); failed != nil {
			return DeletionStopping, failed
		}
	}
	if err == nil {
		if failed := s.deleteEverything(session); failed != nil {
			return DeletionRemoving, failed
		}
	}
	s.agents.ForgetSession(d.id) // After the row is gone: this makes every window read the list.
	s.endDeletion(d, false)
	return DeletionRemoving, nil
}

func (s *Service) stopForDeletion(session Session) *failedStep {
	ctx, cancel := context.WithTimeout(s.ctx, stopTimeout)
	defer cancel()
	if err := s.agents.PrepareSandboxStop(ctx, session.ID); err != nil {
		return ofSandbox("hold the messages", err)
	}
	// What another Docker has cannot be stopped from here. Deleting it gives it up.
	if err := s.stopSandbox(ctx, session.ID); err != nil && !errors.Is(err, sandbox.ErrOtherInstance) {
		return ofSandbox("stop the sandbox", err)
	}
	ctx, cancelLook := context.WithTimeout(s.ctx, lookTimeout)
	defer cancelLook()
	// Again, now that nothing can write any more.
	if err := s.checkRemoval(ctx, session, session.Removal); err != nil {
		return ofWorktree("look for changes", session.Folder(), err)
	}
	if _, err := s.repository.StartRemoving(ctx, session.ID, session.Removal); err != nil {
		return ownFiles("store the phase", err)
	}
	return nil
}

func (s *Service) deleteEverything(session Session) *failedStep {
	ctx, cancel := context.WithTimeout(s.ctx, deleteTimeout)
	defer cancel()
	id := session.ID
	if err := s.agents.EndSession(ctx, id); err != nil {
		return ofSandbox("end the agent", err)
	}
	// Before the worktree: only a deleted sandbox refuses every later start.
	if err := s.sandboxes.Do(ctx, id, sandbox.CommandDelete); err != nil && !errors.Is(err, sandbox.ErrNoRecord) {
		return ofSandbox("delete the sandbox", err)
	}
	s.deleted(id)
	err := s.removeWorktree(ctx, session)
	var refused *worktree.RefusedError
	if session.Removal == worktree.RemovalKeep && errors.As(err, &refused) {
		// The person has taken the folder over, and Git's own list is no reason to ask again.
		s.logger.Warn("left the worktree of a deleted session in Git's list", "session", id, "reason", refused.Reason)
		err = nil
	}
	if err != nil {
		return ofWorktree("delete the worktree", session.Folder(), err)
	}
	if err := errors.Join(s.attachments.DeleteAll(id), s.agentSettings.DeleteSettings(id)); err != nil {
		return ownFiles("delete the session's files", err)
	}
	if err := s.repository.Delete(ctx, id); err != nil {
		return ownFiles("forget the session", err)
	}
	return nil
}

// checkRemoval finds nothing to lose in a project's folder, because nothing there is deleted.
func (s *Service) checkRemoval(ctx context.Context, session Session, removal worktree.Removal) error {
	if session.Worktree == nil {
		return nil
	}
	return s.worktrees.CheckRemoval(ctx, *session.Worktree, removal)
}

func (s *Service) removeWorktree(ctx context.Context, session Session) error {
	if session.Worktree == nil { // The folder is the user's.
		s.worktrees.Forget(session.ID)
		return nil
	}
	return s.worktrees.Remove(ctx, *session.Worktree, session.Removal)
}

func ofSandbox(step string, err error) *failedStep {
	return &failedStep{step, DeletionProblem{Kind: ProblemSandbox, Message: messageOf(err)}, err}
}

func ownFiles(step string, err error) *failedStep {
	return &failedStep{step, DeletionProblem{Kind: ProblemFiles, Message: messageOf(err)}, err}
}

func ofWorktree(step, folder string, err error) *failedStep {
	problem := DeletionProblem{Kind: ProblemWorktree, Message: messageOf(err), Folder: folder}
	var losses *worktree.LossesError
	var condition *worktree.ConditionError
	var leftover *worktree.LeftoverError
	var refused *worktree.RefusedError
	switch {
	case errors.As(err, &losses):
		problem.Kind, problem.Losses = ProblemChanges, losses.Losses
	case errors.As(err, &condition) && condition.Status.Condition == worktree.ConditionProjectMissing:
		problem.Kind = ProblemProjectMissing
	case errors.As(err, &refused):
		problem.Message = refused.Text()
	}
	if errors.As(err, &leftover) {
		problem.Folder = leftover.Folder
	}
	return &failedStep{step, problem, err}
}

func messageOf(err error) string {
	var failure *sandbox.Failure
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "It took too long."
	case errors.As(err, &failure):
		return failure.Message
	}
	return err.Error()
}
