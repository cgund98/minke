package agent

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"sync"
	"time"

	"github.com/cgund98/minke/backend/internal/domain/keyedlocks"
)

// sandboxStopWait is how long a turn may take to end before its sandbox stops.
const sandboxStopWait = 2 * time.Second

// SupervisorService finds or starts a session's Supervisor, and stops every agent
// when Minke closes.
type SupervisorService struct {
	dependencies supervisorDependencies

	ctx        context.Context // Ends when Minke closes. Owns every loop.
	cancel     context.CancelFunc
	background sync.WaitGroup

	opening keyedlocks.Locks // A session is loaded once, however many ask.

	mu          sync.Mutex // Guards what follows. Never held during I/O or a wait.
	closing     bool
	supervisors map[string]*Supervisor
	removed     map[string]bool
}

// SupervisorOptions is what a SupervisorService needs.
type SupervisorOptions struct {
	Runtime    Runtime
	Repository Repository
	Sandbox    SessionSandbox
	Turns      WorktreeTurns
	Notes      WorktreeNotes
	Overview   *OverviewService
	Chats      ChatPublisher
	Logger     *slog.Logger
}

// NewSupervisorService returns a SupervisorService that has not started.
func NewSupervisorService(opts SupervisorOptions) *SupervisorService {
	ctx, cancel := context.WithCancel(context.Background())
	s := &SupervisorService{
		dependencies: supervisorDependencies{
			runtime: opts.Runtime, repository: opts.Repository, sandbox: opts.Sandbox,
			turns: opts.Turns, notes: opts.Notes,
			overview: opts.Overview, chats: opts.Chats, logger: opts.Logger,
		},
		ctx: ctx, cancel: cancel,
		supervisors: map[string]*Supervisor{}, removed: map[string]bool{},
	}
	opts.Overview.whenIssueSolved(s.lookAll)
	return s
}

// Start lists the sessions, and recovers those in which an earlier Minke left an
// agent. After a crash an agent does not stop by itself: it works on alone.
func (s *SupervisorService) Start(ctx context.Context) error {
	ids, err := s.dependencies.repository.ListSessionIDs(ctx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		stored, err := s.dependencies.repository.GetBySessionID(ctx, id)
		if err != nil {
			return err
		}
		s.dependencies.overview.setSummary(summarizeStored(id, stored))
		if stored.RunID != "" {
			if _, err := s.supervisor(ctx, id); err != nil {
				return err
			}
		}
	}
	s.background.Go(func() {
		s.dependencies.sandbox.WatchChanges(s.ctx, s.Look)
	})
	s.background.Go(func() { s.dependencies.overview.watchIssue(s.ctx) })
	return nil
}

// Close ends every agent and all goroutines. When ctx ends first, it returns, and
// the next start repairs the rest.
func (s *SupervisorService) Close(ctx context.Context) error {
	s.mu.Lock()
	s.closing = true
	s.mu.Unlock()
	s.cancel()
	done := make(chan struct{})
	go func() { s.background.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return errors.New("some agents did not stop in time")
	}
}

// AddSession puts a stored session on the list. One that is there stays as it is.
func (s *SupervisorService) AddSession(id string) {
	s.mu.Lock()
	delete(s.removed, id)
	s.mu.Unlock()
	s.dependencies.overview.addSummary(SessionSummary{ID: id, Status: StatusStopped, Since: wallClock()})
}

// EndSession stops the session's agent for good. The session stays on the list until
// ForgetSession.
func (s *SupervisorService) EndSession(ctx context.Context, id string) error {
	s.mu.Lock()
	s.removed[id] = true // No new Supervisor from here on.
	s.mu.Unlock()
	defer s.opening.Lock(id)()
	if supervisor := s.find(id); supervisor != nil {
		err := supervisor.do(ctx, func() error {
			supervisor.removed = true
			supervisor.close()
			return nil
		})
		if err != nil && !errors.Is(err, errSupervisorEnded) {
			return err
		}
		select {
		case <-supervisor.ended:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	s.dependencies.overview.endSummary(id)
	return nil
}

// ForgetSession takes a session off the list. The caller has deleted it from the
// repository.
func (s *SupervisorService) ForgetSession(id string) { s.dependencies.overview.removeSummary(id) }

// PrepareSandboxStop makes sure that no waiting message starts the sandbox again,
// and gives a running turn a moment to end. The caller then stops the sandbox.
func (s *SupervisorService) PrepareSandboxStop(ctx context.Context, id string) error {
	if err := s.Do(ctx, id, func(supervisor *Supervisor) error {
		supervisor.requested.Hold = HoldSandboxStopped
		supervisor.StopTurn(HoldSandboxStopped)
		return nil
	}); err != nil {
		return err
	}
	deadline := time.Now().Add(sandboxStopWait)
	for time.Now().Before(deadline) {
		running := false
		if err := s.Do(ctx, id, func(supervisor *Supervisor) error {
			running = supervisor.observed.TurnRunning
			return nil
		}); err != nil || !running {
			return err
		}
		select {
		case <-time.After(publishInterval):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

// SandboxStarted is for a sandbox that a person started. If nothing waits, the session is not
// stopped any more. A message that waits stays: whoever starts a sandbox, such as for a
// terminal, has not asked to send it.
func (s *SupervisorService) SandboxStarted(ctx context.Context, id string) error {
	return s.Do(ctx, id, func(supervisor *Supervisor) error {
		_, waiting := firstWaiting(supervisor.requested.Outbox)
		if supervisor.requested.Hold == HoldSandboxStopped && !waiting {
			supervisor.requested.Hold = HoldNone
		}
		return nil
	})
}

// ChatRows returns a session's chat once it was read.
func (s *SupervisorService) ChatRows(ctx context.Context, id string) (ListSnapshot[ChatRow], error) {
	for {
		supervisor, err := s.supervisor(ctx, id)
		if err != nil {
			return ListSnapshot[ChatRow]{}, err
		}
		select {
		case <-supervisor.loaded:
			return supervisor.list.Snapshot(), nil
		case <-supervisor.ended:
		case <-ctx.Done():
			return ListSnapshot[ChatRow]{}, ctx.Err()
		}
	}
}

// Do runs f on the loop of the session's Supervisor, so nothing changes while f looks
// and decides. f must not wait or do I/O, and must not keep the Supervisor.
func (s *SupervisorService) Do(ctx context.Context, id string, f func(*Supervisor) error) error {
	for {
		supervisor, err := s.supervisor(ctx, id)
		if err != nil {
			return err
		}
		err = supervisor.do(ctx, func() error {
			if supervisor.requested.Closing {
				return ErrClosing
			}
			return f(supervisor)
		})
		if !errors.Is(err, errSupervisorEnded) {
			return err
		}
	}
}

// supervisor returns the session's Supervisor, and starts one if there is none.
func (s *SupervisorService) supervisor(ctx context.Context, id string) (*Supervisor, error) {
	if found := s.find(id); found != nil {
		return found, nil
	}
	defer s.opening.Lock(id)()
	if found := s.find(id); found != nil {
		return found, nil
	}
	stored, err := s.dependencies.repository.GetBySessionID(ctx, id)
	if err != nil {
		return nil, err
	}
	created := newSupervisor(s.dependencies, id, stored)
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.closing:
		return nil, ErrClosing
	case s.removed[id]:
		return nil, ErrNoSession
	}
	s.supervisors[id] = created
	s.background.Go(func() {
		created.loop(s.ctx)
		s.mu.Lock()
		if s.supervisors[id] == created {
			delete(s.supervisors, id)
		}
		s.mu.Unlock()
		close(created.ended)
	})
	return created, nil
}

func (s *SupervisorService) find(id string) *Supervisor {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.supervisors[id]
}

// Look makes a session's Supervisor decide again, if it has one. It never waits.
func (s *SupervisorService) Look(id string) {
	if supervisor := s.find(id); supervisor != nil {
		supervisor.look()
	}
}

// lookAll makes every Supervisor decide again. It never waits.
func (s *SupervisorService) lookAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for supervisor := range maps.Values(s.supervisors) {
		supervisor.look()
	}
}
