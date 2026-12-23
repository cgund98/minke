package sandbox

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"
)

// Closing has to fit in closeTimeout, which is part of the API's 5 seconds: at
// most stopOnCloseTimeout for the stops, then settleTimeout for what is canceled.
const (
	callTimeout        = 30 * time.Second // Any runtime call that a caller does not limit.
	settleTimeout      = time.Second
	stopOnCloseTimeout = 2 * time.Second
	stopGrace          = time.Second
	drainTimeout       = 500 * time.Millisecond
)

// Errors of the Service.
var (
	ErrDeleting = errors.New("sandbox: being deleted")
	ErrReplaced = errors.New("sandbox: a later command replaced this one")
	ErrClosing  = errors.New("sandbox: Minke is closing")
	ErrNoRecord = errors.New("sandbox: no such sandbox")
)

// SessionWorkspace is what the engine needs from the sessions. The engine knows
// nothing of git or of agents.
type SessionWorkspace interface {
	// EnsureFolder returns when the session's folder is there.
	EnsureFolder(ctx context.Context, id string) error
	// Plan returns the current settings, for a new sandbox or a rebuild.
	Plan(ctx context.Context, id string) (Spec, []string, error)
}

// Service finds the supervisor for a sandbox and holds nothing else. All that
// happens to a sandbox happens in its supervisor.
type Service struct {
	owner      string
	repository Repository
	workspace  SessionWorkspace
	backend    *backend
	feed       *ChangeFeed
	logger     *slog.Logger

	ctx        context.Context // Ends with ErrClosing. Owns every loop and the monitor.
	cancel     context.CancelCauseFunc
	background sync.WaitGroup

	mu          sync.Mutex // Guards what follows. Never held during I/O or a wait.
	closing     bool
	supervisors map[string]*supervisor
}

// Options is what a Service needs.
type Options struct {
	Owner      string // This installation's ID.
	Repository Repository
	Workspace  SessionWorkspace
	Runtime    Runtime
	Logger     *slog.Logger
}

// NewService returns a Service that has not started.
func NewService(opts Options) *Service {
	ctx, cancel := context.WithCancelCause(context.Background())
	return &Service{
		owner:      opts.Owner,
		repository: opts.Repository,
		workspace:  opts.Workspace,
		backend: &backend{
			runtime:   opts.Runtime,
			processes: newProcesses(opts.Runtime),
			recheck:   make(chan struct{}, 1),
		},
		feed:        newChangeFeed(),
		logger:      opts.Logger,
		ctx:         ctx,
		cancel:      cancel,
		supervisors: make(map[string]*supervisor),
	}
}

// Start loads the rows, starts a supervisor for each, and then the monitor, whose
// first resume is the recovery after a crash.
func (s *Service) Start(ctx context.Context) error {
	rows, err := s.repository.List(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if _, err := s.supervise(row, false); err != nil {
			return err
		}
	}
	s.background.Go(func() { s.monitor(s.ctx) })
	return nil
}

// supervise starts the loop for a stored row. A new one has nothing to recover.
func (s *Service) supervise(row Record, isNew bool) (*supervisor, error) {
	created := &supervisor{
		id: row.ID, owner: s.owner, repository: s.repository, workspace: s.workspace,
		backend: s.backend, feed: s.feed, logger: s.logger,
		commands: make(chan acceptedCommand), hints: make(chan struct{}, 1),
		gone: make(chan struct{}), recovered: make(chan struct{}), row: row,
	}
	created.shown.Store(&row)
	if isNew {
		created.markRecovered()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return nil, ErrClosing
	}
	s.supervisors[row.ID] = created
	s.background.Go(func() {
		created.loop(s.ctx)
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.supervisors, row.ID)
	})
	return created, nil
}

// Create stores the row of a new sandbox. CommandStart makes it.
func (s *Service) Create(ctx context.Context, id string) error {
	spec, setup, err := s.workspace.Plan(ctx, id)
	if err != nil {
		return err
	}
	row := Record{ID: id, Generation: 1, Spec: spec, Setup: setup}
	if err := s.repository.Create(ctx, row); err != nil { // Refuses an ID that is taken.
		return err
	}
	_, err = s.supervise(row, true)
	return err
}

// Do sends a command from the user and waits for its result.
func (s *Service) Do(ctx context.Context, id string, kind CommandKind) error {
	supervisor, err := s.supervisor(id)
	if err != nil {
		return err
	}
	return supervisor.do(ctx, kind, CauseOutside)
}

// WaitRecovered returns when no process of an earlier Minke is left in a sandbox.
func (s *Service) WaitRecovered(ctx context.Context, id string) error {
	supervisor, err := s.supervisor(id)
	if err != nil {
		return err
	}
	select {
	case <-supervisor.recovered:
		return nil
	case <-supervisor.gone:
		return supervisor.goneErr
	case <-ctx.Done():
		return ctx.Err()
	}
}

// StartProcess runs a program in a running sandbox. The caller has to read both of
// its outputs.
func (s *Service) StartProcess(ctx context.Context, id string, process ProcessID, command Command) (*Process, error) {
	supervisor, err := s.supervisor(id)
	if err != nil {
		return nil, err
	}
	row := supervisor.shown.Load()
	return s.backend.processes.start(ctx, Ref{Owner: s.owner, ID: id, Generation: row.Generation}, process, command)
}

// Status is what the UI shows. It reads the last row and never waits for the
// supervisor.
func (s *Service) Status(id string) (Status, error) {
	supervisor := s.find(id)
	if supervisor == nil {
		return Status{}, ErrNoRecord
	}
	return DeriveStatus(*supervisor.shown.Load(), s.backend.Health()), nil
}

// Subscribe returns the IDs of sandboxes whose status changes from now on. The
// caller must close it.
func (s *Service) Subscribe() *ChangeSubscription { return s.feed.subscribe() }

// Close stops every sandbox and ends all goroutines. It takes about 3 seconds at
// most. What does not fit stays in its row, and the next start finishes it.
func (s *Service) Close(ctx context.Context) {
	s.mu.Lock()
	s.closing = true // No new supervisor, and no new command from outside.
	s.mu.Unlock()

	stopCtx, cancel := context.WithTimeout(ctx, stopOnCloseTimeout)
	var stops sync.WaitGroup
	for _, supervisor := range s.all() {
		if row := supervisor.shown.Load(); !row.running() && row.Operation == nil {
			continue // It keeps the reason why it is not running.
		}
		stops.Go(func() {
			if err := supervisor.do(stopCtx, CommandStop, CauseOutside); err != nil {
				s.logger.Warn("could not stop a sandbox", "sandbox", supervisor.id, "error", err)
			}
		})
	}
	stops.Wait()
	cancel()
	s.cancel(ErrClosing)
	s.background.Wait()
}

func (s *Service) supervisor(id string) (*supervisor, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return nil, ErrClosing
	}
	if found := s.supervisors[id]; found != nil {
		return found, nil
	}
	return nil, ErrNoRecord
}

func (s *Service) find(id string) *supervisor {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.supervisors[id]
}

func (s *Service) all() []*supervisor {
	s.mu.Lock()
	defer s.mu.Unlock()
	all := make([]*supervisor, 0, len(s.supervisors))
	for _, supervisor := range s.supervisors {
		all = append(all, supervisor)
	}
	return all
}

func (s *Service) ids() []string {
	all := s.all()
	ids := make([]string, len(all))
	for i, supervisor := range all {
		ids[i] = supervisor.id
	}
	return ids
}
