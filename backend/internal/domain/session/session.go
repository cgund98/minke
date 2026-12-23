// Package session keeps the sessions: a project to work in, a sandbox around it,
// and an agent. It joins the sandbox engine and the agent runner, which do not
// know each other.
package session

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"sync"
	"time"

	"github.com/cgund98/minke/backend/internal/domain/project"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

// Session is an agent's work in a project.
type Session struct {
	ID        string
	ProjectID string
	Name      string // Used once per project, whatever its case.
	// Folder is where the agent works: for now, the project's own. Absolute. It
	// belongs to the user: Minke never deletes it.
	Folder    string
	Archived  bool
	Deleting  bool // Its deletion has begun, and can only be finished.
	CreatedAt time.Time
}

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

// Sandboxes is the sandbox engine.
type Sandboxes interface {
	Create(ctx context.Context, id string) error
	Do(ctx context.Context, id string, kind sandbox.CommandKind) error
	Status(id string) (sandbox.Status, error)
}

// Agents is the agent runner.
type Agents interface {
	AddSession(id string)
	RemoveSession(ctx context.Context, id string) error
	PrepareSandboxStop(ctx context.Context, id string) error
}

const (
	// deleteTimeout is for the end of the agent and of everything in the sandbox.
	deleteTimeout = 30 * time.Second
	// repairTimeout is for all deletions that a start finishes. The app waits for it.
	repairTimeout = 3 * time.Second
)

var validID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Service adds, changes, and deletes sessions, and stops their sandboxes.
type Service struct {
	repository Repository
	projects   Projects
	folders    project.FolderChecker
	sandboxes  Sandboxes
	agents     Agents
	logger     *slog.Logger

	// changing lets one session be added or deleted at a time. Both are rare and
	// short.
	changing sync.Mutex
}

// NewService returns a Service.
func NewService(repository Repository, projects Projects, folders project.FolderChecker, sandboxes Sandboxes, agents Agents, logger *slog.Logger) *Service {
	return &Service{repository: repository, projects: projects, folders: folders, sandboxes: sandboxes, agents: agents, logger: logger}
}

// Repair finishes deletions that were cut off, and gives a sandbox to each session
// that lost its own: a crash can come between the two rows. A session that cannot be
// repaired does not keep the others from starting. Call it after the sandbox engine
// has started, and before the agent runner.
func (s *Service) Repair(ctx context.Context) error {
	sessions, err := s.repository.List(ctx)
	if err != nil {
		return err
	}
	deletions, cancel := context.WithTimeout(ctx, repairTimeout)
	defer cancel()
	for _, session := range sessions {
		if session.Deleting {
			err = s.deleteSandboxAndSession(deletions, session.ID)
		} else {
			err = s.ensureSandbox(ctx, session.ID)
		}
		if err != nil {
			s.logger.Error("could not repair a session", "session", session.ID, "error", err)
		}
	}
	return ctx.Err()
}

func (s *Service) ensureSandbox(ctx context.Context, id string) error {
	status, err := s.sandboxes.Status(id)
	switch {
	case errors.Is(err, sandbox.ErrNoRecord):
		return s.sandboxes.Create(ctx, id)
	case err == nil && status.Phase == sandbox.PhaseDeleting:
		return sandbox.ErrDeleting // An earlier session's, which has the same ID.
	}
	return err
}

// Add registers a session in a project. Nothing starts yet: the first message
// starts the sandbox and the agent. Adding it again changes nothing.
func (s *Service) Add(ctx context.Context, id, projectID, name string) (Session, error) {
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
	if _, err := s.folders.CheckFolder(in.Folder); err != nil {
		return Session{}, err // It was there when the project was opened.
	}
	s.changing.Lock()
	defer s.changing.Unlock()
	stored, err := s.repository.Create(ctx, Session{ID: id, ProjectID: projectID, Name: name, CreatedAt: time.Now().UTC().Truncate(time.Millisecond)})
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
	if err := s.ensureSandbox(ctx, id); err != nil {
		return Session{}, err
	}
	s.agents.AddSession(id)
	return stored, nil
}

// Sessions returns all sessions, oldest first.
func (s *Service) Sessions(ctx context.Context) ([]Session, error) {
	return s.repository.List(ctx)
}

// Change renames a session, or moves it to or from the archive.
func (s *Service) Change(ctx context.Context, id string, changes Changes) (Session, error) {
	if changes.Name != nil {
		if err := checkRename(*changes.Name); err != nil {
			return Session{}, err
		}
	}
	return s.repository.Update(ctx, id, changes)
}

// Delete stops the agent, deletes the sandbox, and forgets the session. The folder
// and the CLI's transcripts stay. Once begun, it goes on also when ctx ends: a
// closed window must not leave half a session. When it fails halfway, it can be
// called again, and the next start finishes it.
func (s *Service) Delete(ctx context.Context, id string) error {
	s.changing.Lock()
	defer s.changing.Unlock()
	if _, err := s.repository.GetByID(ctx, id); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), deleteTimeout)
	defer cancel()
	if err := s.repository.MarkDeleting(ctx, id); err != nil {
		return err
	}
	if err := s.agents.RemoveSession(ctx, id); err != nil {
		return err
	}
	return s.deleteSandboxAndSession(ctx, id)
}

func (s *Service) deleteSandboxAndSession(ctx context.Context, id string) error {
	if err := s.sandboxes.Do(ctx, id, sandbox.CommandDelete); err != nil && !errors.Is(err, sandbox.ErrNoRecord) {
		return err
	}
	return s.repository.Delete(ctx, id)
}

// ControlSandbox sends a command of the user to the sandbox and waits for its
// result.
func (s *Service) ControlSandbox(ctx context.Context, id string, kind sandbox.CommandKind) error {
	if _, err := s.repository.GetByID(ctx, id); err != nil {
		return err
	}
	if kind == sandbox.CommandStop {
		// First the runner, so that no waiting message starts the sandbox again.
		if err := s.agents.PrepareSandboxStop(ctx, id); err != nil {
			return err
		}
	}
	return s.sandboxes.Do(ctx, id, kind)
}

// SandboxStatus says what the session's sandbox does.
func (s *Service) SandboxStatus(ctx context.Context, id string) (sandbox.Status, error) {
	if _, err := s.repository.GetByID(ctx, id); err != nil {
		return sandbox.Status{}, err
	}
	return s.sandboxes.Status(id)
}

// Workspace tells the sandbox engine about a session's folder.
type Workspace struct {
	repository Repository
	folders    project.FolderChecker
}

var _ sandbox.SessionWorkspace = (*Workspace)(nil)

// NewWorkspace returns a Workspace.
func NewWorkspace(repository Repository, folders project.FolderChecker) *Workspace {
	return &Workspace{repository: repository, folders: folders}
}

// EnsureFolder checks that the folder is still there. Minke did not create it, so
// it does not create it again.
func (w *Workspace) EnsureFolder(ctx context.Context, id string) error {
	session, err := w.repository.GetByID(ctx, id)
	if err != nil {
		return err
	}
	_, err = w.folders.CheckFolder(session.Folder)
	return err
}

// Plan returns the settings for a new sandbox. There are no setup commands yet.
func (w *Workspace) Plan(ctx context.Context, id string) (sandbox.Spec, []string, error) {
	session, err := w.repository.GetByID(ctx, id)
	return sandbox.Spec{Dir: session.Folder}, nil, err
}
