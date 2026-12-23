package session

import (
	"context"
	"log/slog"

	"github.com/cgund98/minke/backend/internal/domain/project"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

// world is everything around the Service. It notes the calls that change
// something, in order, and fails those that are in failing.
type world struct {
	sessions  map[string]Session
	sandboxes map[string]sandbox.Status
	calls     []string
	failing   map[string]error

	whenAgentRemoved func()
}

// repository is the world's sessions.
type repository struct{ *world }

// projects are "work", "other", and "gone", whose folder is missing.
type projects struct{}

func (projects) GetByID(_ context.Context, id string) (project.Project, error) {
	folder, ok := map[string]string{"work": "/work", "other": "/other", "gone": "/missing"}[id]
	if !ok {
		return project.Project{}, project.ErrNotFound
	}
	return project.Project{ID: id, Folder: folder}, nil
}

func newWorld() *world {
	return &world{sessions: map[string]Session{}, sandboxes: map[string]sandbox.Status{}, failing: map[string]error{}}
}

func (w *world) service() *Service {
	return NewService(repository{w}, projects{}, w, w, w, slog.New(slog.DiscardHandler))
}

func (w *world) call(name string) error {
	w.calls = append(w.calls, name)
	return w.failing[name]
}

func (w repository) List(context.Context) (all []Session, err error) {
	for _, s := range w.sessions {
		all = append(all, s)
	}
	return all, nil
}

func (w repository) GetByID(_ context.Context, id string) (Session, error) {
	if s, ok := w.sessions[id]; ok {
		return s, nil
	}
	return Session{}, ErrNotFound
}

func (w repository) Create(_ context.Context, s Session) (Session, error) {
	if stored, ok := w.sessions[s.ID]; ok {
		return stored, nil
	}
	w.sessions[s.ID] = s
	return s, w.call("create session")
}

func (w repository) Update(_ context.Context, id string, changes Changes) (Session, error) {
	s, ok := w.sessions[id]
	if !ok {
		return Session{}, ErrNotFound
	}
	if changes.Name != nil {
		s.Name = *changes.Name
	}
	if changes.Archived != nil {
		s.Archived = *changes.Archived
	}
	w.sessions[id] = s
	return s, nil
}

func (w repository) MarkDeleting(_ context.Context, id string) error {
	s := w.sessions[id]
	s.Deleting = true
	w.sessions[id] = s
	return w.call("mark deleting")
}

func (w repository) Delete(_ context.Context, id string) error {
	if err := w.call("delete session"); err != nil {
		return err
	}
	delete(w.sessions, id)
	return nil
}

func (w *world) CheckFolder(path string) (string, error) {
	if path == "/missing" {
		return "", &project.UnusableFolderError{Message: "It is missing."}
	}
	return path, nil
}

func (w *world) Create(_ context.Context, id string) error {
	if err := w.call("create sandbox"); err != nil {
		return err
	}
	w.sandboxes[id] = sandbox.Status{Phase: sandbox.PhaseStopped}
	return nil
}

func (w *world) Do(ctx context.Context, id string, kind sandbox.CommandKind) error {
	if err := w.call("sandbox " + string(kind)); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if _, ok := w.sandboxes[id]; !ok {
		return sandbox.ErrNoRecord
	}
	if kind == sandbox.CommandDelete {
		delete(w.sandboxes, id)
	}
	return nil
}

func (w *world) Status(id string) (sandbox.Status, error) {
	if status, ok := w.sandboxes[id]; ok {
		return status, nil
	}
	return sandbox.Status{}, sandbox.ErrNoRecord
}

func (w *world) AddSession(string) { _ = w.call("add agent") }

func (w *world) RemoveSession(context.Context, string) error {
	if w.whenAgentRemoved != nil {
		w.whenAgentRemoved()
	}
	return w.call("remove agent")
}

func (w *world) PrepareSandboxStop(context.Context, string) error { return w.call("hold messages") }
