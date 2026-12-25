package worktree

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/cgund98/minke/backend/internal/domain/events"
	"github.com/cgund98/minke/backend/internal/domain/project"
)

const (
	// createTimeout is for the checkout of a large repository.
	createTimeout = 10 * time.Minute
	// storeTimeout is for what must still be stored when a job was cut off.
	storeTimeout = 2 * time.Second
)

// Service owns the worktrees of all sessions. Creating and restoring one are jobs: one
// at a time for each session, which go on when the caller leaves.
type Service struct {
	repository Repository
	git        Git
	bus        *events.Bus
	logger     *slog.Logger
	// stopSandbox ends all programs in a worktree that is gone.
	stopSandbox func(ctx context.Context, sessionID string) error

	ctx        context.Context // Ends when Minke closes. Owns every goroutine.
	cancel     context.CancelFunc
	background sync.WaitGroup

	mu        sync.Mutex // Guards what follows. Never held during I/O or a wait.
	closing   bool
	jobs      map[string]*job
	overviews map[string]Overview
	glances   map[string]Glance // As watch last saw it, and has done what follows.
}

// job is work on one worktree. err is set before done closes.
type job struct {
	cancel context.CancelFunc
	done   chan struct{}
	err    error
}

// NewService returns a Service that has not started.
func NewService(repository Repository, git Git, bus *events.Bus, logger *slog.Logger) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{
		repository: repository, git: git, bus: bus, logger: logger, ctx: ctx, cancel: cancel,
		jobs: map[string]*job{}, overviews: map[string]Overview{}, glances: map[string]Glance{},
	}
}

// Start goes on with what an earlier Minke did not finish, and looks after all
// worktrees from then on. It waits for neither.
func (s *Service) Start(ctx context.Context, stopSandbox func(ctx context.Context, sessionID string) error) error {
	s.stopSandbox = stopSandbox
	all, err := s.repository.List(ctx)
	if err != nil {
		return err
	}
	for _, w := range all {
		if unfinished(w) {
			s.startUnfinished(w.SessionID)
		}
	}
	s.background.Go(s.watch)
	return nil
}

// unfinished means that a job was cut off. One that failed waits for a person.
func unfinished(w Worktree) bool {
	return w.State == StateRestoring || w.State == StateCreating && w.Failure == ""
}

// Close ends the jobs. Git then takes a second at most. What was cut off is finished
// at the next start.
func (s *Service) Close() {
	s.mu.Lock()
	s.closing = true
	s.mu.Unlock()
	s.cancel()
	s.background.Wait()
}

// Branches returns the local branches of a project, and the default one.
func (s *Service) Branches(ctx context.Context, repository string) (names []string, byDefault string, err error) {
	return s.git.Branches(ctx, repository)
}

// Plan checks that a session can get a worktree with this name, and returns what to
// store before Create. It resolves the base branch, so that it can move meanwhile.
func (s *Service) Plan(ctx context.Context, sessionID, repository, name, baseBranch string) (Worktree, error) {
	if err := s.git.CheckBranchName(ctx, name); err != nil {
		return Worktree{}, err
	}
	commit, err := s.git.ResolveBranch(ctx, repository, baseBranch)
	if err != nil {
		return Worktree{}, err
	}
	inTheWay, err := s.git.FindBranchInTheWay(ctx, repository, name)
	if err != nil {
		return Worktree{}, err
	}
	if inTheWay != "" {
		return Worktree{}, fmt.Errorf("%w: %s", ErrBranchExists, inTheWay)
	}
	if err := s.git.PrepareFolders(ctx, repository); err != nil {
		return Worktree{}, err
	}
	w := Worktree{
		SessionID: sessionID, Repository: repository, Folder: FolderOf(repository, name), State: StateCreating,
		Branch: name, BaseBranch: baseBranch, BaseCommit: commit,
	}
	if s.git.Occupied(w.Folder) {
		return Worktree{}, &project.UnusableFolderError{Message: "Something is already at " + w.Folder + "."}
	}
	return w, nil
}

// StartCreating goes on with a worktree that is stored and not there yet. It does not
// wait, and does nothing when a job runs already.
func (s *Service) StartCreating(sessionID string) { s.startUnfinished(sessionID) }

func (s *Service) startUnfinished(sessionID string) *job {
	return s.startJob(sessionID, func(ctx context.Context) error { return s.finish(ctx, sessionID) })
}

// startJob returns the job that runs for the session, whether or not it is this one,
// or nil when Minke is closing.
func (s *Service) startJob(sessionID string, work func(context.Context) error) *job {
	s.mu.Lock()
	defer s.mu.Unlock()
	if running := s.jobs[sessionID]; running != nil {
		return running
	}
	if s.closing {
		return nil
	}
	ctx, cancel := context.WithTimeout(s.ctx, createTimeout)
	started := &job{cancel: cancel, done: make(chan struct{})}
	s.jobs[sessionID] = started
	s.background.Go(func() {
		defer cancel()
		started.err = work(ctx)
		s.mu.Lock()
		delete(s.jobs, sessionID)
		s.mu.Unlock()
		close(started.done)
	})
	return started
}

// finish creates a worktree, or adds it again from its branch.
func (s *Service) finish(ctx context.Context, sessionID string) error {
	w, err := s.repository.GetByID(ctx, sessionID)
	if err != nil {
		return err
	}
	var work func(context.Context, Worktree) (string, error)
	switch w.State {
	case StateCreating:
		work = s.git.Create
	case StateRestoring:
		work = s.git.AddFromBranch
	case StateCreated:
		return nil // Another job was faster.
	}
	s.setStatus(sessionID, Status{Condition: ConditionCreating})
	registration, err := work(ctx, w)
	if errors.Is(ctx.Err(), context.Canceled) {
		return ctx.Err() // Closing, or being deleted. It stays unfinished.
	}
	switch {
	case err == nil:
		w.Registration, w.Failure = registration, ""
		w.Restored = w.Restored || w.State == StateRestoring
		w.State = StateCreated
	case w.State == StateRestoring:
		w.State, w.Failure = StateCreated, textOf(err) // As before, so it is still missing.
	default:
		w.Failure = textOf(err)
	}
	storeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storeTimeout)
	defer cancel()
	if storeErr := s.repository.UpdateState(storeCtx, w); storeErr != nil {
		return errors.Join(err, storeErr)
	}
	if err != nil {
		s.logger.Warn("could not create a worktree", "session", sessionID, "error", err)
	}
	status, inspectErr := s.inspect(storeCtx, w)
	if err == nil && inspectErr == nil && status.Condition != ConditionReady {
		return &ConditionError{Status: status}
	}
	if w.State == StateCreating {
		return &ConditionError{Status: status}
	}
	return errors.Join(err, inspectErr)
}

func textOf(err error) string {
	var refused *RefusedError
	switch {
	case errors.As(err, &refused):
		return refused.Text()
	case errors.Is(err, context.DeadlineExceeded):
		return "Git did not finish in time."
	}
	return err.Error()
}

// Ensure returns when the worktree can be used. It waits for a job that runs, and
// tries again what has failed. It does not bring back what was deleted: that is for a
// person to decide.
func (s *Service) Ensure(ctx context.Context, sessionID string) error {
	for {
		s.mu.Lock()
		running, closing := s.jobs[sessionID], s.closing
		s.mu.Unlock()
		if closing {
			<-ctx.Done() // Or this would look like a failure of the session.
			return ctx.Err()
		}
		if running == nil {
			w, err := s.repository.GetByID(ctx, sessionID)
			if err != nil {
				return err
			}
			switch w.State {
			case StateCreated:
				status, err := s.inspect(ctx, w)
				if err == nil && status.Condition != ConditionReady {
					err = &ConditionError{Status: status}
				}
				return err
			case StateCreating, StateRestoring:
				if running = s.startUnfinished(sessionID); running == nil {
					continue
				}
			}
		}
		select {
		case <-running.done:
		case <-ctx.Done():
			return ctx.Err()
		}
		if running.err != nil && !errors.Is(running.err, context.Canceled) {
			return running.err
		}
	}
}

// Check looks at the worktree with Git, and returns its status.
func (s *Service) Check(ctx context.Context, sessionID string) (Worktree, Status, error) {
	w, err := s.repository.GetByID(ctx, sessionID)
	if err != nil {
		return Worktree{}, Status{}, err
	}
	if w.Deleting {
		return Worktree{}, Status{}, ErrDeleting
	}
	status, err := s.inspect(ctx, w)
	return w, status, err
}

// LastKnown returns what is stored and was last found out, without asking Git. The
// worktree may be gone since a few seconds.
func (s *Service) LastKnown(ctx context.Context, sessionID string) (Worktree, Status, error) {
	w, err := s.repository.GetByID(ctx, sessionID)
	if err != nil {
		return Worktree{}, Status{}, err
	}
	return w, s.Overview(w).Status, nil
}

// inspect finds the status of a worktree, and tells everybody when it is new.
func (s *Service) inspect(ctx context.Context, w Worktree) (Status, error) {
	if w.State != StateCreated {
		status := storedStatus(w)
		s.setStatus(w.SessionID, status)
		return status, nil
	}
	facts, err := s.git.Inspect(ctx, w)
	if err != nil {
		return Status{}, err
	}
	status := statusOf(facts)
	if status.Condition == ConditionMissing {
		status.Failure = w.Failure // Why it could not be restored.
	}
	s.setStatus(w.SessionID, status)
	return status, nil
}

// storedStatus is what follows from the row alone.
func storedStatus(w Worktree) Status {
	switch {
	case w.State == StateCreating && w.Failure != "":
		return Status{Condition: ConditionCreateFailed, Failure: w.Failure}
	case w.State == StateCreating, w.State == StateRestoring:
		return Status{Condition: ConditionCreating}
	}
	return Status{Condition: ConditionReady}
}

// Overview returns what was last found out about a worktree. It never waits.
func (s *Service) Overview(w Worktree) Overview {
	s.mu.Lock()
	defer s.mu.Unlock()
	if known, ok := s.overviews[w.SessionID]; ok {
		return known
	}
	return Overview{Status: storedStatus(w)}
}

// CheckProjectFolder looks whether the project's folder is still there, for a session that
// works in it.
func (s *Service) CheckProjectFolder(f ProjectFolder) Status {
	status := s.glanceAt(f).projectFolderStatus()
	s.setStatus(f.SessionID, status)
	return status
}

func (s *Service) glanceAt(f ProjectFolder) Glance {
	return s.git.Glance(Worktree{Repository: f.Folder, Folder: f.Folder})
}

// ProjectFolderOverview returns what was last found out about the folder. It never waits.
func (s *Service) ProjectFolderOverview(sessionID string) Overview {
	s.mu.Lock()
	defer s.mu.Unlock()
	if known, ok := s.overviews[sessionID]; ok {
		return known
	}
	return Overview{Status: Status{Condition: ConditionReady}}
}

func (s *Service) setStatus(sessionID string, status Status) {
	s.change(sessionID, func(overview *Overview) { overview.Status = status })
}

// SetSummary stores what a list of sessions shows about the branch.
func (s *Service) SetSummary(sessionID string, summary Summary) {
	s.change(sessionID, func(overview *Overview) { overview.Summary = &summary })
}

// change publishes under the lock, so that no window gets an older state last. Publish
// never waits.
func (s *Service) change(sessionID string, apply func(*Overview)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	before, known := s.overviews[sessionID]
	after := before
	apply(&after)
	if known && before.Status == after.Status && sameSummary(before.Summary, after.Summary) {
		return
	}
	s.overviews[sessionID] = after
	s.bus.Publish(NewChanged(sessionID, after))
}

func sameSummary(a, b *Summary) bool {
	return a == b || a != nil && b != nil && *a == *b
}

// Restore brings a worktree back if that is possible without overwriting anything, and
// returns its status then. The caller has stopped the sandbox. Calling it for one that
// is ready does nothing.
func (s *Service) Restore(ctx context.Context, sessionID string) (Status, error) {
	started := s.startJob(sessionID, func(ctx context.Context) error { return s.restore(ctx, sessionID) })
	if started == nil {
		return Status{}, ErrClosing
	}
	select {
	case <-started.done:
	case <-ctx.Done():
		return Status{}, ctx.Err()
	}
	if err := started.err; err != nil && !errors.As(err, new(*RefusedError)) && !errors.As(err, new(*ConditionError)) {
		return Status{}, err
	}
	_, status, err := s.Check(ctx, sessionID)
	return status, err
}

func (s *Service) restore(ctx context.Context, sessionID string) error {
	w, err := s.repository.GetByID(ctx, sessionID)
	if err != nil {
		return err
	}
	switch w.State {
	case StateCreating, StateRestoring:
		return s.finish(ctx, sessionID)
	case StateCreated:
	}
	facts, err := s.git.Inspect(ctx, w)
	if err != nil {
		return err
	}
	w.Failure = ""
	switch restoreActionOf(facts) {
	case restoreNothing:
		return s.repository.UpdateState(ctx, w)
	case restoreGitFile:
		err = s.git.WriteGitFile(w)
	case restoreFromIndex:
		err = s.git.RestoreFromIndex(ctx, w)
		w.Restored = err == nil || w.Restored
	case restoreFromBranch:
		w.State = StateRestoring // An unfinished one is finished at the next start.
		if err := s.repository.UpdateState(ctx, w); err != nil {
			return err
		}
		return s.finish(ctx, sessionID)
	case restoreRefusedMoved:
		err = &RefusedError{Reason: "The worktree was moved to " + facts.MovedTo + ". Move it back with Git."}
	case restoreRefusedUsed:
		err = &RefusedError{Reason: "The branch " + w.Branch + " is checked out in " + facts.BranchUsedAt + "."}
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return ctx.Err()
	}
	if err != nil {
		w.Failure = textOf(err)
	}
	return errors.Join(err, s.repository.UpdateState(ctx, w))
}

// CheckRemoval returns a LossesError when RemovalRemove would lose something.
func (s *Service) CheckRemoval(ctx context.Context, w Worktree, removal Removal) error {
	if removal != RemovalRemove || w.State != StateCreated {
		return nil
	}
	facts, err := s.git.Inspect(ctx, w)
	if err != nil {
		return err
	}
	switch conditionOf(facts) {
	case ConditionDisconnected:
		if err := s.git.WriteGitFile(w); err != nil {
			return err
		}
	case ConditionReady:
	case ConditionMissing:
		return s.checkSetAside(ctx, w)
	case ConditionCreating, ConditionCreateFailed, ConditionProjectMissing, ConditionUnrecognized:
		return nil // Remove does not touch what is there.
	}
	return asLosses(s.git.CountLosses(ctx, w))
}

// checkSetAside returns a LossesError when changes of a worktree that is gone are still in
// the repository. Once Remove has moved the folder aside, they were checked with the rest.
func (s *Service) checkSetAside(ctx context.Context, w Worktree) error {
	if s.git.Occupied(w.AsideFolder()) {
		return nil
	}
	return asLosses(s.git.CountSetAside(ctx, w))
}

func asLosses(losses Losses, err error) error {
	if err == nil && losses.Any() {
		return &LossesError{Losses: losses}
	}
	return err
}

// Remove ends the session's job, and deletes its worktree. Only what Minke has made is
// deleted: anything else in its place stays, and so do the branch and its commits. The
// caller has stopped everything that runs in it. Calling it again goes on with what was cut
// off.
//
// It returns a *LossesError when RemovalRemove would lose something, and a *ConditionError
// when the repository is not at its place.
func (s *Service) Remove(ctx context.Context, w Worktree, removal Removal) error {
	s.mu.Lock()
	running := s.jobs[w.SessionID]
	s.mu.Unlock()
	if running != nil {
		running.cancel()
		select {
		case <-running.done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	defer s.Forget(w.SessionID)
	stored, err := s.repository.GetByID(ctx, w.SessionID)
	if err != nil {
		return err
	}
	w = stored // The job may have finished just now.
	if removal == RemovalKeep {
		if !s.git.Glance(w).RepositoryPresent {
			return nil
		}
		return s.git.LeaveAside(ctx, w)
	}
	facts, err := s.git.Inspect(ctx, w)
	if err != nil {
		return err
	}
	if !facts.RepositoryPresent {
		return &ConditionError{Status: Status{Condition: ConditionProjectMissing}}
	}
	if w.State != StateCreated {
		return s.git.Remove(ctx, w, true) // Nobody has worked in it.
	}
	switch conditionOf(facts) {
	case ConditionMissing: // Its folder may be aside.
		if removal == RemovalRemove {
			if err := s.checkSetAside(ctx, w); err != nil {
				return err
			}
		}
	case ConditionDisconnected:
		if err := s.git.WriteGitFile(w); err != nil {
			return err
		}
	case ConditionReady:
	case ConditionUnrecognized:
		if !s.git.Occupied(w.AsideFolder()) {
			return nil
		}
	case ConditionCreating, ConditionCreateFailed, ConditionProjectMissing:
	}
	return s.git.Remove(ctx, w, removal == RemovalDiscard)
}

// Forget drops what is remembered about a session.
func (s *Service) Forget(sessionID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.overviews, sessionID)
	delete(s.glances, sessionID)
}

// restoredNote is what the agent is told once after a restore. It remembers edits that
// may no longer exist.
const restoredNote = "The worktree was restored from the branch. Changes that were not committed may be missing. Look at the files before you go on."

// Note returns what the agent has to know before it goes on, or "".
func (s *Service) Note(ctx context.Context, sessionID string) (string, error) {
	w, err := s.repository.GetByID(ctx, sessionID)
	if errors.Is(err, ErrNoWorktree) {
		return "", nil
	}
	if err != nil || !w.Restored {
		return "", err
	}
	return restoredNote, nil
}

// NoteDelivered means that the agent has the note.
func (s *Service) NoteDelivered(ctx context.Context, sessionID string) error {
	return s.repository.ClearRestored(ctx, sessionID)
}
