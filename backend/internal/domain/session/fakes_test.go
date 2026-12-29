package session

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"sync"
	"testing"
	"time"

	"github.com/cgund98/minke/backend/internal/domain/events"
	"github.com/cgund98/minke/backend/internal/domain/project"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
	sandboxconfig "github.com/cgund98/minke/backend/internal/domain/sandbox/config"
	"github.com/cgund98/minke/backend/internal/domain/skill"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

// world is everything around the Service. It notes the calls that change
// something, in order, and fails those that are in failing.
type world struct {
	mu        sync.Mutex // Deletions run beside the test.
	sessions  map[string]Session
	sandboxes map[string]sandbox.Status
	calls     []string
	// preparedWithAgents is what the last Prepare was given.
	preparedWithAgents []skill.ListedAgent
	failing            map[string]error
	turns              *worktree.Turns

	bus     *events.Bus
	changes chan string // Sandboxes that have changed.
	down    bool        // What runs the sandboxes does not answer.
	// hold keeps the call with this name from returning, until it is closed or given up.
	hold map[string]chan struct{}

	status   worktree.Status
	looking  time.Duration     // How long each CheckRemoval takes.
	losses   []worktree.Losses // What each CheckRemoval finds, one after another.
	config   sandboxconfig.Config
	details  sandbox.Details
	switched bool // Also when "sandbox switch" fails.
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
	return &world{sessions: map[string]Session{}, sandboxes: map[string]sandbox.Status{}, failing: map[string]error{}, turns: worktree.NewTurns(), bus: events.NewBus(), changes: make(chan string), hold: map[string]chan struct{}{}}
}

// service returns a Service. It is closed at the end of the test.
func (w *world) service(t *testing.T) *Service {
	t.Helper()
	s := NewService(Options{
		Repository: repository{w}, Transactions: w, Projects: projects{}, Folders: w, Configs: w, Worktrees: worktrees{w}, Attachments: w, AgentSettings: w, Turns: w.turns, Sandboxes: w, Agents: w, Events: w.bus,
		Logger: slog.New(slog.DiscardHandler),
	})
	t.Cleanup(s.Close)
	return s
}

func (w *world) DeleteAll(string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.call("delete attachments")
}

func (w *world) DeleteSettings(string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.call("delete agent settings")
}

func (w *world) call(name string) error {
	w.calls = append(w.calls, name)
	return w.failing[name]
}

// slow is call for what can take long. It needs no lock.
func (w *world) slow(ctx context.Context, name string) error {
	w.mu.Lock()
	err, held := w.call(name), w.hold[name]
	w.mu.Unlock()
	if held != nil {
		select {
		case <-held:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return err
}

func (w *world) change(f func()) {
	w.mu.Lock()
	defer w.mu.Unlock()
	f()
}

// made returns the calls since the last time.
func (w *world) made() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	calls := w.calls
	w.calls = nil
	return calls
}

func (w *world) stored(id string) (Session, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	s, ok := w.sessions[id]
	return s, ok
}

func (w repository) List(context.Context) (all []Session, err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, s := range w.sessions {
		all = append(all, s)
	}
	return all, nil
}

func (w repository) GetByID(_ context.Context, id string) (Session, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if s, ok := w.sessions[id]; ok {
		return s, nil
	}
	return Session{}, ErrNotFound
}

func (w repository) Create(_ context.Context, s Session) (Session, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if stored, ok := w.sessions[s.ID]; ok {
		return stored, nil
	}
	w.sessions[s.ID] = s
	return s, w.call("create session")
}

func (w repository) Update(_ context.Context, id string, changes Changes) (Session, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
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

func (w repository) StartDeletion(_ context.Context, id string, phase DeletionPhase, removal worktree.Removal) (bool, error) {
	return w.setPhase(id, "start deletion", phase, removal, func(now DeletionPhase) bool { return now == DeletionNone })
}

func (w repository) StartRemoving(_ context.Context, id string, removal worktree.Removal) (bool, error) {
	return w.setPhase(id, "start removing", DeletionRemoving, removal, func(now DeletionPhase) bool { return now != DeletionNone })
}

func (w repository) CancelDeletion(_ context.Context, id string) (bool, error) {
	return w.setPhase(id, "cancel deletion", DeletionNone, worktree.RemovalNone, func(now DeletionPhase) bool { return now == DeletionStopping })
}

func (w repository) setPhase(id, name string, phase DeletionPhase, removal worktree.Removal, allowed func(DeletionPhase) bool) (bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	s, ok := w.sessions[id]
	if !ok || !allowed(s.DeletionPhase) {
		return false, nil
	}
	if err := w.call(name); err != nil {
		return false, err
	}
	s.DeletionPhase, s.Removal = phase, removal
	w.sessions[id] = s
	return true, nil
}

func (w repository) Delete(_ context.Context, id string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.call("delete session"); err != nil {
		return err
	}
	delete(w.sessions, id)
	return nil
}

// worktrees creates nothing. A name "taken" has a branch.
type worktrees struct{ *world }

func (w worktrees) Start(context.Context, func(context.Context, string) error) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.call("start worktrees")
}

func (w worktrees) Branches(_ context.Context, repository string) (names []string, byDefault string, err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return []string{"main"}, repository, nil
}

func (w worktrees) Plan(_ context.Context, id, repository, name, base string) (worktree.Worktree, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	switch {
	case name == "taken":
		return worktree.Worktree{}, worktree.ErrBranchExists
	case name == "HEAD":
		return worktree.Worktree{}, worktree.ErrBranchName
	case base != "main":
		return worktree.Worktree{}, worktree.ErrNoBaseBranch
	}
	return worktree.Worktree{
		SessionID: id, Repository: repository, Folder: worktree.FolderOf(repository, name),
		State: worktree.StateCreating, Branch: name, BaseBranch: base,
	}, nil
}

func (w worktrees) StartCreating(string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	_ = w.call("create worktree")
}

func (w worktrees) Ensure(context.Context, string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.call("ensure worktree")
}

func (w worktrees) Check(_ context.Context, id string) (worktree.Worktree, worktree.Status, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return *w.sessions[id].Worktree, w.status, nil
}

func (w worktrees) Restore(context.Context, string) (worktree.Status, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.status.Condition = worktree.ConditionReady
	return w.status, w.call("restore worktree")
}

func (w worktrees) Overview(worktree.Worktree) worktree.Overview {
	w.mu.Lock()
	defer w.mu.Unlock()
	return worktree.Overview{Status: w.status}
}

func (w worktrees) CheckProjectFolder(f worktree.ProjectFolder) worktree.Status {
	w.mu.Lock()
	defer w.mu.Unlock()
	_ = w.call("look at " + f.Folder)
	return w.status
}

func (w worktrees) ProjectFolderOverview(string) worktree.Overview {
	return w.Overview(worktree.Worktree{})
}

func (w worktrees) Forget(string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	_ = w.call("forget the folder")
}

func (w worktrees) LastKnown(ctx context.Context, id string) (worktree.Worktree, worktree.Status, error) {
	return w.Check(ctx, id)
}

func (w worktrees) CheckRemoval(ctx context.Context, _ worktree.Worktree, _ worktree.Removal) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(w.looking):
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.losses) == 0 {
		return nil
	}
	found := w.losses[0]
	w.losses = w.losses[1:]
	if found.Any() {
		return &worktree.LossesError{Losses: found}
	}
	return nil
}

func (w worktrees) Remove(ctx context.Context, _ worktree.Worktree, removal worktree.Removal) error {
	return w.slow(ctx, "worktree "+string(removal))
}

func (w *world) CheckFolder(path string) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if path == "/missing" {
		return "", &project.UnusableFolderError{Message: "It is missing."}
	}
	return path, nil
}

func (w *world) ForRuntime(context.Context, project.Project, sandbox.RuntimeName) (sandboxconfig.Config, error) {
	return w.config, w.failing["config"]
}

func (w *world) CopyMissing(from, to string, names []string) error {
	return w.call(fmt.Sprint("copy ", names, " from ", from, " to ", to))
}

func (w *world) CheckNoSecrets(context.Context, string) error { return w.failing["secrets"] }

func (w *world) Prepare(_ context.Context, sessionID, projectID string, mayShare bool, _ []skill.Listed, agents []skill.ListedAgent) (sandboxconfig.AgentNeeds, error) {
	w.preparedWithAgents = agents
	return sandboxconfig.AgentNeeds{Env: []string{"FOR=" + sessionID + "/" + projectID, fmt.Sprint("SHARED=", mayShare)}}, w.failing["prepare agent"]
}

func (w *world) LockGitFile(tree worktree.Worktree) error { return w.call("lock " + tree.Folder) }

func (w *world) UnlockGitFile(tree worktree.Worktree) (bool, error) {
	return true, w.call("unlock " + tree.Folder)
}

func (w *world) CopyConversation(_ context.Context, _ string, intoSandbox bool) error {
	return w.call(fmt.Sprint("copy conversation, into a sandbox: ", intoSandbox))
}

func (w *world) WithTransaction(ctx context.Context, fn func(ctx context.Context) error) error {
	w.mu.Lock()
	before := maps.Clone(w.sessions)
	w.mu.Unlock()
	err := fn(ctx)
	if err != nil {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.sessions = before
	}
	return err
}

func (w *world) Create(_ context.Context, id string, runtime sandbox.RuntimeName) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.call("create sandbox"); err != nil {
		return err
	}
	w.sandboxes[id] = sandbox.Status{Phase: sandbox.PhaseStopped, Runtime: runtime}
	return nil
}

func (w *world) Supervise(_ context.Context, id string) error {
	_, err := w.Status(id)
	return err
}

func (w *world) Switch(_ context.Context, id string, runtime sandbox.RuntimeName) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	err := w.call("sandbox switch")
	if err == nil || w.switched {
		w.sandboxes[id] = sandbox.Status{Phase: sandbox.PhaseRunning, Runtime: runtime}
	}
	return err
}

func (w *world) Do(ctx context.Context, id string, kind sandbox.CommandKind) error {
	if err := w.slow(ctx, "sandbox "+string(kind)); err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.down {
		return sandbox.ErrUnavailable
	}
	if _, ok := w.sandboxes[id]; !ok {
		return sandbox.ErrNoRecord
	}
	if kind == sandbox.CommandDelete {
		delete(w.sandboxes, id)
	}
	return nil
}

func (w *world) Runtimes() map[sandbox.RuntimeName]sandbox.Health {
	w.mu.Lock()
	defer w.mu.Unlock()
	return map[sandbox.RuntimeName]sandbox.Health{"": {Up: !w.down}}
}

func (w *world) WatchChanges(ctx context.Context, changed func(string)) {
	for {
		select {
		case <-ctx.Done():
			return
		case id := <-w.changes:
			changed(id)
		}
	}
}

func (w *world) Status(id string) (sandbox.Status, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if status, ok := w.sandboxes[id]; ok {
		return status, nil
	}
	return sandbox.Status{}, sandbox.ErrNoRecord
}

func (w *world) AddSession(string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	_ = w.call("add agent")
}

func (w *world) EndSession(ctx context.Context, _ string) error { return w.slow(ctx, "end agent") }

func (w *world) ForgetSession(string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	_ = w.call("forget agent")
}

func (w *world) Details(context.Context, string) (sandbox.Details, error) {
	return w.details, w.failing["details"]
}

func (w *world) PrepareSandboxStop(context.Context, string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.call("hold messages")
}

func (w *world) SandboxStarted(context.Context, string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.call("sandbox started")
}
