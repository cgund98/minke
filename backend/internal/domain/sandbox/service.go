package sandbox

import (
	"context"
	"crypto/rand"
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
	EnsureFolder(ctx context.Context, sessionID string) error
	// Plan returns the current settings and setup commands, once the folder is there.
	// It is asked at every start, and the same settings give an equal answer.
	Plan(ctx context.Context, sessionID string, runtime RuntimeName) (Spec, []string, error)
	// BeforeStart protects what a sandbox of this runtime could misuse in the folder. No
	// program runs in the sandbox yet.
	BeforeStart(ctx context.Context, sessionID string, runtime RuntimeName) error
	// AfterStop takes that back. It is also asked when nothing was protected.
	AfterStop(ctx context.Context, sessionID string, runtime RuntimeName) error
	// MoveConversation makes the session's conversation known where agents of the other
	// runtime look for it. Nothing runs in either sandbox.
	MoveConversation(ctx context.Context, sessionID string, from, to RuntimeName) error
}

// Service finds the supervisor for a session's sandbox and holds nothing else. All that
// happens to a sandbox happens in its supervisor. Callers name the session: which sandbox it
// has is the engine's business.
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
	supervisors map[string]*supervisor // By the session's ID.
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
	if err := s.checkRuntime(row.Runtime); err != nil {
		return nil, fmt.Errorf("the sandbox of session %s: %w", row.SessionID, err)
	}
	if op := row.Operation; op != nil && op.Kind == CommandSwitch && op.NextID != row.ID {
		// Cut off by a crash, before the session had moved. The old sandbox is as it was, and
		// the monitor removes the new one, which nobody knows any more.
		row.Operation = nil
	}
	created := &supervisor{
		sessionID: row.SessionID, owner: s.owner, repository: s.repository, workspace: s.workspace,
		backends: s.backends, feed: s.feed, logger: s.logger,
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
	if known := s.supervisors[row.SessionID]; known != nil {
		return known, nil
	}
	s.supervisors[row.SessionID] = created
	s.background.Go(func() {
		created.loop(s.ctx)
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.supervisors, row.SessionID)
	})
	return created, nil
}

func (s *Service) checkRuntime(name RuntimeName) error {
	if s.backends[name] == nil {
		return fmt.Errorf("sandbox: there is no runtime %q", name)
	}
	return nil
}

// Create stores the row of a session's sandbox, and nothing else, so that it can be in one
// transaction with the session. Call Supervise after that.
func (s *Service) Create(ctx context.Context, sessionID string, runtime RuntimeName) error {
	if err := s.checkRuntime(runtime); err != nil {
		return err
	}
	return s.repository.Create(ctx, Record{ID: newID(), SessionID: sessionID, Runtime: runtime, Generation: 1})
}

// Supervise takes care of a sandbox from Create. CommandStart makes it. Calling it again
// changes nothing.
func (s *Service) Supervise(ctx context.Context, sessionID string) error {
	if s.find(sessionID) != nil {
		return nil
	}
	row, err := s.repository.GetBySessionID(ctx, sessionID)
	if err != nil {
		return err
	}
	_, err = s.supervise(row, true)
	return err
}

// Do sends a command from the user and waits for its result.
func (s *Service) Do(ctx context.Context, sessionID string, kind CommandKind) error {
	supervisor, err := s.supervisor(sessionID)
	if err != nil {
		return err
	}
	return supervisor.do(ctx, kind, CauseOutside)
}

// Switch gives the session a sandbox of another runtime in place of the one it has, brings
// it up, and waits for the result. Until the new one is made, the old one works. After an
// error, Status says which of them the session has.
func (s *Service) Switch(ctx context.Context, sessionID string, runtime RuntimeName) error {
	if err := s.checkRuntime(runtime); err != nil {
		return err
	}
	supervisor, err := s.supervisor(sessionID)
	if err != nil {
		return err
	}
	return supervisor.send(ctx, acceptedCommand{kind: CommandSwitch, cause: CauseOutside, runtime: runtime})
}

// WaitRecovered returns when no process of an earlier Minke is left in a sandbox.
func (s *Service) WaitRecovered(ctx context.Context, sessionID string) error {
	supervisor, err := s.supervisor(sessionID)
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
func (s *Service) StartProcess(ctx context.Context, sessionID string, process ProcessID, command Command) (*Process, error) {
	supervisor, err := s.supervisor(sessionID)
	if err != nil {
		return nil, err
	}
	row := supervisor.shown.Load()
	return s.backends[row.Runtime].processes.start(ctx, Ref{Owner: s.owner, ID: row.ID, Generation: row.Generation}, process, command)
}

// Status is what the UI shows. It reads the last row and never waits for the
// supervisor.
func (s *Service) Status(sessionID string) (Status, error) {
	supervisor := s.find(sessionID)
	if supervisor == nil {
		return Status{}, ErrNoRecord
	}
	row := *supervisor.shown.Load()
	return DeriveStatus(row, s.backends[row.Runtime].Health()), nil
}

// Skills returns the skills that the session's sandbox was made with, in the order in which
// the settings named them. Reading it never waits.
func (s *Service) Skills(sessionID string) []ListedSkill {
	supervisor := s.find(sessionID)
	if supervisor == nil {
		return nil
	}
	return slices.Clone(supervisor.shown.Load().Spec.Skills)
}

// Starting returns the IDs of the sessions whose sandboxes are being brought up, which can take long:
// they may pull an image, and run the project's setup.
func (s *Service) Starting() []string {
	var ids []string
	for _, supervisor := range s.all() {
		row := supervisor.shown.Load()
		if row.Operation == nil || row.DeletedAt != nil {
			continue
		}
		switch row.Operation.Kind {
		case CommandStart, CommandRetry, CommandRestart, CommandRebuild, CommandSwitch:
			ids = append(ids, supervisor.sessionID)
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

// Subscribe returns the IDs of the sessions whose sandbox changes from now on. The
// caller must close it.
func (s *Service) Subscribe() *ChangeSubscription { return s.feed.subscribe() }

// WatchChanges passes on which sandboxes have changed, until ctx ends.
func (s *Service) WatchChanges(ctx context.Context, changed func(id string)) {
	changes := s.Subscribe()
	defer changes.Close()
	for {
		select {
		case <-ctx.Done():
			return
		case <-changes.Wake():
			for _, id := range changes.Take() {
				changed(id)
			}
		}
	}
}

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
				s.logger.Warn("could not stop a sandbox", "session", supervisor.sessionID, "error", err)
			}
		})
	}
	stops.Wait()
	cancel()
	s.cancel(ErrClosing)
	s.background.Wait()
}

func (s *Service) supervisor(sessionID string) (*supervisor, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return nil, ErrClosing
	}
	if found := s.supervisors[sessionID]; found != nil {
		return found, nil
	}
	return nil, ErrNoRecord
}

func (s *Service) find(sessionID string) *supervisor {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.supervisors[sessionID]
}

// knows says whether a session has this sandbox, or is about to get it.
func (s *Service) knows(sandboxID string) bool { return s.findByID(sandboxID) != nil }

func (s *Service) findByID(sandboxID string) *supervisor {
	for _, supervisor := range s.all() {
		row := supervisor.shown.Load()
		if row.ID == sandboxID || row.Operation != nil && row.Operation.NextID == sandboxID {
			return supervisor
		}
	}
	return nil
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
	return slices.DeleteFunc(s.all(), func(supervisor *supervisor) bool { return supervisor.shown.Load().Runtime != b.name })
}

// newID returns a random UUID, version 4.
func newID() string {
	var id [16]byte
	_, _ = rand.Read(id[:]) // It never fails.
	id[6], id[8] = id[6]&0x0f|0x40, id[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:])
}
