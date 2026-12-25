// Package session keeps the sessions: a project to work in, a sandbox around it,
// and an agent. It joins the sandbox engine and the agent runner, which do not
// know each other.
package session

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/cgund98/minke/backend/internal/domain/db"
	"github.com/cgund98/minke/backend/internal/domain/project"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

// Session is an agent's work in a project.
type Session struct {
	ID        string
	ProjectID string
	Name      string // Used once per project, whatever its case.
	Archived  bool
	Deleting  bool // Its deletion has begun, and can only be finished.
	// Removal is what becomes of the worktree then.
	Removal   worktree.Removal
	CreatedAt time.Time
	Worktree  worktree.Worktree
}

// Folder is where the agent works.
func (s Session) Folder() string { return s.Worktree.Folder }

// Changes are what a person can change of a session. A nil field stays as it is.
type Changes struct {
	Name     *string
	Archived *bool
}

// Errors of the Service.
var (
	ErrNotFound     = errors.New("no such session")
	ErrOtherProject = errors.New("the session is in another project")
	ErrInvalidID    = errors.New("a session's ID has 1 to 64 letters, digits, dashes, or underscores")
	ErrNameTaken    = errors.New("another session in the project has this name")
)

// Projects finds the project of a new session.
type Projects interface {
	// GetByID returns project.ErrNotFound when there is none.
	GetByID(ctx context.Context, id string) (project.Project, error)
}

// Worktrees is the worktree.Service.
type Worktrees interface {
	Start(ctx context.Context, stopSandbox func(ctx context.Context, sessionID string) error) error
	Plan(ctx context.Context, sessionID, repository, name, baseBranch string) (worktree.Worktree, error)
	Branches(ctx context.Context, repository string) (names []string, byDefault string, err error)
	StartCreating(sessionID string)
	Ensure(ctx context.Context, sessionID string) error
	Check(ctx context.Context, sessionID string) (worktree.Worktree, worktree.Status, error)
	Restore(ctx context.Context, sessionID string) (worktree.Status, error)
	Overview(w worktree.Worktree) worktree.Overview
	CheckRemoval(ctx context.Context, w worktree.Worktree, removal worktree.Removal) error
	Remove(ctx context.Context, w worktree.Worktree, removal worktree.Removal) error
}

// Sandboxes is the sandbox engine.
type Sandboxes interface {
	// Create only stores a row, in the transaction of ctx.
	Create(ctx context.Context, sessionID string, runtime sandbox.RuntimeName) error
	Supervise(ctx context.Context, sessionID string) error
	Do(ctx context.Context, sessionID string, kind sandbox.CommandKind) error
	Switch(ctx context.Context, sessionID string, runtime sandbox.RuntimeName) error
	Status(sessionID string) (sandbox.Status, error)
	Details(ctx context.Context, sessionID string) (sandbox.Details, error)
}

// Agents is the agent runner.
type Agents interface {
	AddSession(id string)
	RemoveSession(ctx context.Context, id string) error
	PrepareSandboxStop(ctx context.Context, id string) error
	SandboxStarted(ctx context.Context, id string) error
}

// Attachments are the copies of files that people attached to messages.
type Attachments interface {
	DeleteAll(sessionID string) error
}

// AgentSettings are those that the agent of one session has to itself in its sandbox.
type AgentSettings interface {
	DeleteSettings(sessionID string) error
}

const (
	// stopTimeout is for the end of the agent and of everything in the sandbox.
	stopTimeout = 30 * time.Second
	// deleteTimeout is for the files too: a worktree may hold very many.
	deleteTimeout = 10 * time.Minute
)

var validID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Service adds, changes, and deletes sessions, and stops their sandboxes.
type Service struct {
	repository    Repository
	transactions  db.TransactionManager
	projects      Projects
	folders       project.FolderChecker
	configs       SandboxConfigs
	worktrees     Worktrees
	attachments   Attachments
	agentSettings AgentSettings
	turns         *worktree.Turns
	sandboxes     Sandboxes
	agents        Agents
	logger        *slog.Logger
	deleted       func(id string)

	// changing lets one session be added or deleted at a time. Both are rare and
	// short.
	changing sync.Mutex

	ctx       context.Context // Ends when Minke closes. Owns the deletions.
	cancel    context.CancelFunc
	deletions sync.WaitGroup
}

// Options is what a Service needs.
type Options struct {
	Repository    Repository
	Transactions  db.TransactionManager
	Projects      Projects
	Folders       project.FolderChecker
	Configs       SandboxConfigs
	Worktrees     Worktrees
	Attachments   Attachments
	AgentSettings AgentSettings
	Turns         *worktree.Turns
	Sandboxes     Sandboxes
	Agents        Agents
	Logger        *slog.Logger
}

// NewService returns a Service.
func NewService(opts Options) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{
		repository: opts.Repository, transactions: opts.Transactions, projects: opts.Projects, folders: opts.Folders, configs: opts.Configs, worktrees: opts.Worktrees, attachments: opts.Attachments, agentSettings: opts.AgentSettings, turns: opts.Turns,
		sandboxes: opts.Sandboxes, agents: opts.Agents, logger: opts.Logger, ctx: ctx, cancel: cancel, deleted: func(string) {},
	}
}

// WhenDeleted sets what to call when nothing runs in a deleted session any more. Call it
// before Repair.
func (s *Service) WhenDeleted(f func(id string)) { s.deleted = f }

// Close ends the deletions under way. The next start finishes them.
func (s *Service) Close() {
	s.cancel()
	s.changing.Lock() // No Delete can start another one after this.
	defer s.changing.Unlock()
	s.deletions.Wait()
}

// Repair goes on with deletions that were cut off. Call it after the sandbox engine has
// started, and before the agent runner.
func (s *Service) Repair(ctx context.Context) error {
	sessions, err := s.repository.List(ctx)
	if err != nil {
		return err
	}
	for _, session := range sessions {
		if session.Deleting {
			s.finishDeleting(session, func() {})
		}
	}
	return errors.Join(ctx.Err(), s.worktrees.Start(ctx, s.stopSandbox))
}

// stopSandbox ends everything that runs in a worktree. What is not there does not run.
func (s *Service) stopSandbox(ctx context.Context, id string) error {
	err := s.sandboxes.Do(ctx, id, sandbox.CommandStop)
	if errors.Is(err, sandbox.ErrNoRecord) || errors.Is(err, sandbox.ErrDeleting) {
		return nil
	}
	return err
}

// NewSession is what a person chooses for one.
type NewSession struct {
	ID         string
	ProjectID  string
	Name       string
	BaseBranch string
	Runtime    sandbox.RuntimeName // Where it works. Empty: where the project's settings say.
}

// Add registers a session in a project, and begins to create its worktree from a branch
// of the project. The first message starts the sandbox and the agent, which wait for
// it. Adding the session again changes nothing.
func (s *Service) Add(ctx context.Context, wanted NewSession) (Session, error) {
	id, projectID, name := wanted.ID, wanted.ProjectID, wanted.Name
	if !validID.MatchString(id) {
		return Session{}, ErrInvalidID
	}
	if err := checkNewName(name); err != nil {
		return Session{}, err
	}
	in, err := s.projects.GetByID(ctx, projectID)
	if err != nil {
		return Session{}, err
	}
	s.changing.Lock()
	defer s.changing.Unlock()
	stored, err := s.repository.GetByID(ctx, id)
	if errors.Is(err, ErrNotFound) {
		stored, err = s.create(ctx, in, wanted)
	}
	if err != nil {
		return Session{}, err
	}
	if stored.ProjectID != projectID {
		return Session{}, ErrOtherProject
	}
	if stored.Deleting {
		return Session{}, sandbox.ErrDeleting
	}
	// Also for a session that is known: the first try may have failed here.
	if err := s.sandboxes.Supervise(ctx, id); err != nil {
		return Session{}, err
	}
	s.worktrees.StartCreating(id)
	s.agents.AddSession(id)
	return stored, nil
}

// create stores the session with its sandbox. Neither is ever there alone.
func (s *Service) create(ctx context.Context, in project.Project, wanted NewSession) (stored Session, err error) {
	if _, err := s.folders.CheckFolder(in.Folder); err != nil {
		return Session{}, err // It was there when the project was opened.
	}
	// Now, while somebody looks, and not only when the sandbox starts.
	runtime := wanted.Runtime
	if runtime == "" || runtime.Isolated() { // Without isolation, the settings are not used.
		config, err := s.configs.ForRuntime(ctx, in, runtime)
		if err != nil {
			return Session{}, err
		}
		runtime = cmp.Or(runtime, config.Runtime)
	}
	// First, because a session with this name has a branch with it too.
	if err := s.checkNameFree(ctx, in.ID, wanted.Name); err != nil {
		return Session{}, err
	}
	planned, err := s.worktrees.Plan(ctx, wanted.ID, in.Folder, wanted.Name, wanted.BaseBranch)
	if errors.Is(err, worktree.ErrBranchName) {
		return Session{}, &NameError{"Git can't use that name. Try letters, numbers and hyphens."}
	}
	if err != nil {
		return Session{}, err
	}
	err = s.transactions.WithTransaction(ctx, func(ctx context.Context) error {
		stored, err = s.repository.Create(ctx, Session{
			ID: wanted.ID, ProjectID: in.ID, Name: wanted.Name, CreatedAt: time.Now().UTC().Truncate(time.Millisecond), Worktree: planned,
		})
		if err != nil {
			return err
		}
		return s.sandboxes.Create(ctx, wanted.ID, runtime)
	})
	return stored, err
}

func (s *Service) checkNameFree(ctx context.Context, projectID, name string) error {
	sessions, err := s.repository.List(ctx)
	if err != nil {
		return err
	}
	for _, other := range sessions {
		if other.ProjectID == projectID && (strings.EqualFold(other.Name, name) || strings.EqualFold(other.Worktree.Branch, name)) {
			return ErrNameTaken
		}
	}
	return nil
}

// Branches returns the local branches of a project, and which one a new session starts
// from by default.
func (s *Service) Branches(ctx context.Context, projectID string) (names []string, byDefault string, err error) {
	in, err := s.projects.GetByID(ctx, projectID)
	if err != nil {
		return nil, "", err
	}
	if _, err := s.folders.CheckFolder(in.Folder); err != nil {
		return nil, "", err
	}
	return s.worktrees.Branches(ctx, in.Folder)
}

// Listed is a session with what is known about its worktree.
type Listed struct {
	Session
	Overview worktree.Overview
	Runtime  sandbox.RuntimeName // Of its sandbox. Empty when there is none.
}

// Sessions returns all sessions, oldest first, without those being deleted.
func (s *Service) Sessions(ctx context.Context) ([]Listed, error) {
	sessions, err := s.repository.List(ctx)
	if err != nil {
		return nil, err
	}
	var listed []Listed
	for _, session := range sessions {
		if !session.Deleting {
			listed = append(listed, s.Describe(session))
		}
	}
	return listed, nil
}

// Describe adds what is known about the worktree and the sandbox. It never waits.
func (s *Service) Describe(session Session) Listed {
	status, err := s.sandboxes.Status(session.ID)
	listed := Listed{Session: session, Overview: s.worktrees.Overview(session.Worktree)}
	if err == nil {
		listed.Runtime = status.Runtime
	}
	return listed
}

// get returns ErrNotFound also for a session that is being deleted.
func (s *Service) get(ctx context.Context, id string) (Session, error) {
	session, err := s.repository.GetByID(ctx, id)
	if err == nil && session.Deleting {
		err = ErrNotFound
	}
	return session, err
}

// CheckExists returns ErrNotFound also for a session that is being deleted.
func (s *Service) CheckExists(ctx context.Context, id string) error {
	_, err := s.get(ctx, id)
	return err
}

// Change renames a session, or moves it to or from the archive.
func (s *Service) Change(ctx context.Context, id string, changes Changes) (Session, error) {
	if changes.Name != nil {
		if err := checkRename(*changes.Name); err != nil {
			return Session{}, err
		}
	}
	if _, err := s.get(ctx, id); err != nil {
		return Session{}, err
	}
	return s.repository.Update(ctx, id, changes)
}

// RestoreWorktree brings back a worktree that was deleted, as far as that is possible,
// and returns what is true then.
func (s *Service) RestoreWorktree(ctx context.Context, id string) (Listed, error) {
	session, err := s.get(ctx, id)
	if err != nil {
		return Listed{}, err
	}
	unblock, ok := s.turns.Block(id)
	if !ok {
		return Listed{}, worktree.ErrInUse
	}
	defer unblock()
	_, status, err := s.worktrees.Check(ctx, id)
	if err != nil {
		return Listed{}, err
	}
	if status.Condition != worktree.ConditionReady {
		if session.Worktree.State == worktree.StateCreated {
			// Something may still run where the folder went.
			if err := s.stopSandbox(ctx, id); err != nil {
				return Listed{}, err
			}
		}
		if _, err := s.worktrees.Restore(ctx, id); err != nil {
			return Listed{}, err
		}
	}
	return s.Describe(session), nil
}

// Delete forgets a session, with its attachments and its agent's settings. The branch and
// the conversations stay. With
// worktree.RemovalRemove, it returns a *worktree.LossesError and changes nothing when
// something would be lost.
//
// It returns once the agent has stopped and the deletion is noted. The files go in the
// background, and the next start finishes what was cut off. Once begun, it goes on also
// when ctx ends: a closed window must not leave half a session.
func (s *Service) Delete(ctx context.Context, id string, removal worktree.Removal) error {
	s.changing.Lock()
	defer s.changing.Unlock()
	if s.ctx.Err() != nil {
		return sandbox.ErrClosing
	}
	session, err := s.get(ctx, id)
	if err != nil {
		return err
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
	if err := s.worktrees.CheckRemoval(ctx, session.Worktree, removal); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), stopTimeout)
	defer cancel()
	if removal == worktree.RemovalRemove {
		// Again, once nothing can write any more.
		if err := s.agents.PrepareSandboxStop(ctx, id); err != nil {
			return err
		}
		if err := s.stopSandbox(ctx, id); err != nil {
			return err
		}
		if err := s.worktrees.CheckRemoval(ctx, session.Worktree, removal); err != nil {
			return err
		}
	}
	if err := s.repository.MarkDeleting(ctx, id, removal); err != nil {
		return err
	}
	session.Deleting, session.Removal = true, removal
	begun = true
	defer s.finishDeleting(session, unblock)
	if err := s.agents.RemoveSession(ctx, id); err != nil {
		s.logger.Error("could not stop the agent of a deleted session", "session", id, "error", err)
	}
	return nil
}

// finishDeleting deletes in the background what is left of a session, and then calls
// done.
func (s *Service) finishDeleting(session Session, done func()) {
	s.deletions.Go(func() {
		defer done()
		ctx, cancel := context.WithTimeout(s.ctx, deleteTimeout)
		defer cancel()
		if err := s.deleteEverything(ctx, session); err != nil {
			s.logger.Error("could not finish deleting a session; the next start tries again", "session", session.ID, "error", err)
		}
	})
}

func (s *Service) deleteEverything(ctx context.Context, session Session) error {
	if err := s.sandboxes.Do(ctx, session.ID, sandbox.CommandDelete); err != nil && !errors.Is(err, sandbox.ErrNoRecord) {
		return err
	}
	s.deleted(session.ID)
	err := s.worktrees.Remove(ctx, session.Worktree, session.Removal)
	var refused *worktree.RefusedError
	if errors.As(err, &refused) {
		// Such as a file that appeared in the last moment. It is the person's now.
		s.logger.Warn("left the worktree of a deleted session", "session", session.ID, "folder", session.Worktree.Folder, "reason", refused.Reason)
		err = nil
	}
	if err != nil {
		return err
	}
	if err := errors.Join(s.attachments.DeleteAll(session.ID), s.agentSettings.DeleteSettings(session.ID)); err != nil {
		return err
	}
	return s.repository.Delete(ctx, session.ID)
}

// ControlSandbox sends a command of the user to the sandbox and waits for its
// result.
func (s *Service) ControlSandbox(ctx context.Context, id string, kind sandbox.CommandKind) error {
	if _, err := s.get(ctx, id); err != nil {
		return err
	}
	if kind == sandbox.CommandStop {
		// First the runner, so that no waiting message starts the sandbox again.
		if err := s.agents.PrepareSandboxStop(ctx, id); err != nil {
			return err
		}
	}
	if err := s.sandboxes.Do(ctx, id, kind); err != nil || kind == sandbox.CommandStop {
		return err
	}
	return s.agents.SandboxStarted(ctx, id)
}

// SwitchError says why the session still has the sandbox that it had.
type SwitchError struct{ cause error }

func (e *SwitchError) Error() string {
	var failure *sandbox.Failure
	if errors.As(e.cause, &failure) {
		return failure.Message
	}
	return e.cause.Error()
}

func (e *SwitchError) Unwrap() error { return e.cause }

// SwitchSandbox gives the session a sandbox of another runtime, and waits until it runs. The
// worktree and the conversation stay. It returns a *SwitchError when the session could not
// be moved. Any other error is of the new sandbox.
func (s *Service) SwitchSandbox(ctx context.Context, id string, runtime sandbox.RuntimeName) error {
	session, err := s.get(ctx, id)
	if err != nil {
		return err
	}
	in, err := s.projects.GetByID(ctx, session.ProjectID)
	if err != nil {
		return err
	}
	// First, so that what cannot work interrupts nobody.
	if runtime.Isolated() {
		if _, err := s.configs.ForRuntime(ctx, in, runtime); err != nil {
			return err
		}
	}
	if err := s.sandboxes.Switch(ctx, id, runtime); err != nil {
		if status, statusErr := s.sandboxes.Status(id); statusErr == nil && status.Runtime != runtime {
			return &SwitchError{cause: err}
		}
		return err
	}
	return s.agents.SandboxStarted(ctx, id)
}

// SandboxStatus says what the session's sandbox does.
func (s *Service) SandboxStatus(ctx context.Context, id string) (sandbox.Status, error) {
	if _, err := s.get(ctx, id); err != nil {
		return sandbox.Status{}, err
	}
	return s.sandboxes.Status(id)
}
