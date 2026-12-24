package sandbox

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/cgund98/minke/backend/internal/domain/events"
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
	// ChooseRuntime returns the runtime for a new sandbox.
	ChooseRuntime(ctx context.Context, id string) (RuntimeName, error)
	// Plan returns the current settings and setup commands, once the folder is there.
	// It is asked at every start, and the same settings give an equal answer.
	Plan(ctx context.Context, id string, runtime RuntimeName) (Spec, []string, error)
	// BeforeStart protects what a sandbox of this runtime could misuse in the folder. No
	// program runs in the sandbox yet.
	BeforeStart(ctx context.Context, id string, runtime RuntimeName) error
	// AfterStop takes that back. It is also asked when nothing was protected.
	AfterStop(ctx context.Context, id string, runtime RuntimeName) error
}

// Service finds the supervisor for a sandbox and holds nothing else. All that
// happens to a sandbox happens in its supervisor.
type Service struct {
	owner      string
	repository Repository
	workspace  SessionWorkspace
	backends   map[RuntimeName]*backend
	feed       *ChangeFeed
	bus        *events.Bus
	logger     *slog.Logger

	ctx        context.Context // Ends with ErrClosing. Owns every loop and monitor.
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
	Runtimes   map[RuntimeName]Runtime
	HostPorts  HostPorts   // May be nil: then servers in sandboxes cannot be reached.
	Events     *events.Bus // May be nil: then nobody hears of changes.
	Logger     *slog.Logger
}

// NewService returns a Service that has not started.
func NewService(opts Options) *Service {
	ctx, cancel := context.WithCancelCause(context.Background())
	backends := make(map[RuntimeName]*backend, len(opts.Runtimes))
	for name, runtime := range opts.Runtimes {
		backends[name] = &backend{
			name:      name,
			runtime:   runtime,
			processes: newProcesses(ctx, runtime, opts.HostPorts),
			recheck:   make(chan struct{}, 1),
		}
		if name == RuntimeMicroVM {
			backends[name].idleTimeout = idleVMTimeout
		}
	}
	return &Service{
		owner:       opts.Owner,
		repository:  opts.Repository,
		workspace:   opts.Workspace,
		backends:    backends,
		feed:        newChangeFeed(),
		bus:         opts.Events,
		logger:      opts.Logger,
		ctx:         ctx,
		cancel:      cancel,
		supervisors: make(map[string]*supervisor),
	}
}

// Start loads the rows, starts a supervisor for each, and then the monitors, whose
// first resume is the recovery after a crash.
func (s *Service) Start(ctx context.Context) error {
	rows, err := s.repository.List(ctx)
	if err != nil {
		return err
	}
	if s.bus != nil {
		changes := s.feed.subscribe() // Before anything can change.
		s.background.Go(func() { s.publish(s.ctx, changes) })
	}
	for _, row := range rows {
		if _, err := s.supervise(row, false); err != nil {
			return err
		}
	}
	for _, backend := range s.backends {
		s.background.Go(func() { s.monitor(s.ctx, backend) })
	}
	return nil
}

// supervise starts the loop for a stored row. A new one has nothing to recover.
func (s *Service) supervise(row Record, isNew bool) (*supervisor, error) {
	backend := s.backends[row.Spec.Runtime]
	if backend == nil {
		return nil, fmt.Errorf("sandbox %s: there is no runtime %q", row.ID, row.Spec.Runtime)
	}
	created := &supervisor{
		id: row.ID, owner: s.owner, repository: s.repository, workspace: s.workspace,
		backend: backend, feed: s.feed, logger: s.logger,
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
	runtime, err := s.workspace.ChooseRuntime(ctx, id)
	if err != nil {
		return err
	}
	if s.backends[runtime] == nil {
		return fmt.Errorf("sandbox: there is no runtime %q", runtime)
	}
	row := Record{ID: id, Generation: 1, Spec: Spec{Runtime: runtime}}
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
	return supervisor.backend.processes.start(ctx, Ref{Owner: s.owner, ID: id, Generation: row.Generation}, process, command)
}

// Status is what the UI shows. It reads the last row and never waits for the
// supervisor.
func (s *Service) Status(id string) (Status, error) {
	supervisor := s.find(id)
	if supervisor == nil {
		return Status{}, ErrNoRecord
	}
	return DeriveStatus(*supervisor.shown.Load(), supervisor.backend.Health()), nil
}

// Starting returns the IDs of the sandboxes that are being brought up, which can take long:
// they may pull an image, and run the project's setup.
func (s *Service) Starting() []string {
	var ids []string
	for _, supervisor := range s.all() {
		row := supervisor.shown.Load()
		if row.Operation == nil || row.DeletedAt != nil {
			continue
		}
		switch row.Operation.Kind {
		case CommandStart, CommandRetry, CommandRestart, CommandRebuild:
			ids = append(ids, supervisor.id)
		default:
		}
	}
	slices.Sort(ids)
	return ids
}

// Runtimes says for each runtime whether it can be used.
func (s *Service) Runtimes() map[RuntimeName]Health {
	all := make(map[RuntimeName]Health, len(s.backends))
	for name, backend := range s.backends {
		all[name] = backend.Health()
	}
	return all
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

// allOf returns the supervisors of the sandboxes that a runtime holds.
func (s *Service) allOf(b *backend) []*supervisor {
	return slices.DeleteFunc(s.all(), func(supervisor *supervisor) bool { return supervisor.backend != b })
}
