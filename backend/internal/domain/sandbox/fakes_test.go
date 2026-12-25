package sandbox

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/events"
)

// fakeRuntime is a daemon in memory. A test may make any call wait or fail.
type fakeRuntime struct {
	runsCommand atomic.Bool // Every shell.
	mu          sync.Mutex
	instance    string
	sandboxes   map[Ref]Facts
	boots       int
	kills       []string
	commands    []string
	specs       map[Ref]Spec
	sample      Sample
	// volumesRemoved has the sessions whose volumes are gone.
	volumesRemoved []string
	dial           func() (Connection, error)
	// before runs ahead of each call, with the method's name.
	before func(ctx context.Context, method string) error
	// exit decides how a command ends. The default succeeds at once.
	exit func(command string) (output string, code int, wait <-chan struct{})
}

func newFakeRuntime() *fakeRuntime {
	return &fakeRuntime{instance: "one", sandboxes: map[Ref]Facts{}, specs: map[Ref]Spec{}}
}

func (f *fakeRuntime) call(ctx context.Context, method string) error {
	f.mu.Lock()
	before := f.before
	f.mu.Unlock()
	if before != nil {
		return before(ctx, method)
	}
	return nil
}

func (f *fakeRuntime) setBefore(before func(ctx context.Context, method string) error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.before = before
}

func (f *fakeRuntime) refs() []Ref {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.SortedFunc(maps.Keys(f.sandboxes), func(a, b Ref) int { return a.Generation - b.Generation })
}

func (f *fakeRuntime) Sample(ctx context.Context, _ Ref) (Sample, error) {
	if err := f.call(ctx, "sample"); err != nil {
		return Sample{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sample, nil
}

func (f *fakeRuntime) Dial(context.Context, Ref, int) (Connection, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.dial == nil {
		return nil, ErrNotRunning
	}
	return f.dial()
}

func (f *fakeRuntime) setDial(dial func() (Connection, error)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dial = dial
}

func (f *fakeRuntime) RemoveVolumes(ctx context.Context, _, id string) error {
	if err := f.call(ctx, "RemoveVolumes"); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.volumesRemoved = append(f.volumesRemoved, id)
	return nil
}

func (f *fakeRuntime) listen(ports ...int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sample = Sample{MemoryUsed: 5 << 20, Listening: ports}
}

func (f *fakeRuntime) ran() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.commands)
}

func (f *fakeRuntime) Probe(ctx context.Context) (Info, error) {
	if err := f.call(ctx, "Probe"); err != nil {
		return Info{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return Info{Name: "fake", Instance: f.instance}, nil
}

func (f *fakeRuntime) Create(ctx context.Context, ref Ref, spec Spec) error {
	if err := f.call(ctx, "Create"); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.specs[ref] = spec
	f.sandboxes[ref] = Facts{Ref: ref, State: StateStopped, Layer: fmt.Sprint("layer", ref.Generation)}
	return nil
}

func (f *fakeRuntime) Start(ctx context.Context, ref Ref) error {
	if err := f.call(ctx, "Start"); err != nil {
		return err
	}
	return f.change(ref, func(facts *Facts) {
		f.boots++
		facts.State, facts.Boot = StateRunning, fmt.Sprint("boot", f.boots)
	})
}

func (f *fakeRuntime) Stop(ctx context.Context, ref Ref, _ time.Duration) error {
	if err := f.call(ctx, "Stop"); err != nil {
		return err
	}
	return f.change(ref, func(facts *Facts) { facts.State = StateStopped })
}

func (f *fakeRuntime) change(ref Ref, change func(*Facts)) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	facts, ok := f.sandboxes[ref]
	if !ok {
		return ErrNotFound
	}
	change(&facts)
	f.sandboxes[ref] = facts
	return nil
}

func (f *fakeRuntime) Remove(ctx context.Context, ref Ref) error {
	if err := f.call(ctx, "Remove"); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.sandboxes, ref)
	return nil
}

func (f *fakeRuntime) Inspect(ctx context.Context, ref Ref) (Facts, error) {
	if err := f.call(ctx, "Inspect"); err != nil {
		return Facts{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	facts, ok := f.sandboxes[ref]
	if !ok {
		return Facts{}, ErrNotFound
	}
	return facts, nil
}

func (f *fakeRuntime) List(ctx context.Context, owner string) ([]Facts, error) {
	if err := f.call(ctx, "List"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var all []Facts
	for ref, facts := range f.sandboxes {
		if ref.Owner == owner {
			all = append(all, facts)
		}
	}
	return all, nil
}

func (f *fakeRuntime) Watch(ctx context.Context, _ func(string)) error {
	<-ctx.Done()
	return ctx.Err()
}

func (f *fakeRuntime) Exec(ctx context.Context, _ Ref, _ ProcessID, command Command) (Stream, error) {
	if err := f.call(ctx, "Exec"); err != nil {
		return nil, err
	}
	line := "shell"
	if len(command.Args) > 0 {
		line = command.Args[len(command.Args)-1]
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.commands = append(f.commands, line)
	stream := &fakeStream{runsCommand: &f.runsCommand}
	if f.exit != nil {
		stream.output, stream.code, stream.wait = f.exit(line)
	}
	return stream, nil
}

func (f *fakeRuntime) KillProcesses(ctx context.Context, _ Ref, id ProcessID, _ time.Duration) error {
	if err := f.call(ctx, "KillProcesses"); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.kills = append(f.kills, string(id))
	return nil
}

type fakeStream struct {
	output string
	code   int
	wait   <-chan struct{}

	runsCommand *atomic.Bool
}

func (s *fakeStream) Stdin() io.WriteCloser { return noInput{} }
func (s *fakeStream) Stdout() io.Reader     { return strings.NewReader(s.output) }
func (s *fakeStream) Stderr() io.Reader     { return strings.NewReader("") }
func (s *fakeStream) Close() error          { return nil }

func (s *fakeStream) Resize(context.Context, TerminalSize) error { return nil }
func (s *fakeStream) Folder(context.Context) (string, error)     { return "/work", nil }
func (s *fakeStream) RunsCommand(context.Context) (bool, error)  { return s.runsCommand.Load(), nil }

type noInput struct{}

func (noInput) Write(data []byte) (int, error) { return len(data), nil }
func (noInput) Close() error                   { return nil }

func (s *fakeStream) Wait() (int, error) {
	if s.wait != nil {
		<-s.wait
	}
	return s.code, nil
}

// fakeRepository keeps rows in memory, and outlives a Service as a database does.
type fakeRepository struct {
	mu   sync.Mutex
	rows map[string]Record // By the session's ID.
}

func (f *fakeRepository) List(context.Context) ([]Record, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Collect(maps.Values(f.rows)), nil
}

func (f *fakeRepository) GetBySessionID(_ context.Context, sessionID string) (Record, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	row, ok := f.rows[sessionID]
	if !ok {
		return Record{}, ErrNoRecord
	}
	return row, nil
}

func (f *fakeRepository) Create(ctx context.Context, r Record) error { return f.Update(ctx, r) }

func (f *fakeRepository) Update(_ context.Context, r Record) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rows[r.SessionID] = r
	return nil
}

func (f *fakeRepository) DeleteBySessionID(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.rows, id)
	return nil
}

func (f *fakeRepository) row(id string) Record {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.rows[id]
}

// world is what a Service works on. It is the SessionWorkspace too, whose answers a test
// changes with configure.
type world struct {
	runtime    *fakeRuntime
	other      *fakeRuntime // To which a session can switch.
	repository *fakeRepository

	mu      sync.Mutex
	name    RuntimeName // Of runtime.
	spec    Spec
	setup   []string
	planErr error
	// protected has each call of BeforeStart, as true, and AfterStop.
	protected  []bool
	protectErr error
	moves      []RuntimeName // To where a conversation was moved.
	moveErr    error

	hostPorts HostPorts
	bus       *events.Bus
}

func (w *world) EnsureFolder(context.Context, string) error { return nil }

func (w *world) MoveConversation(_ context.Context, _ string, _, to RuntimeName) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.moves = append(w.moves, to)
	return w.moveErr
}

// otherName is the runtime that name is not.
func (w *world) otherName() RuntimeName {
	if w.name == RuntimeMicroVM {
		return RuntimeDocker
	}
	return RuntimeMicroVM
}

// add gives the session "s" a sandbox.
func (w *world) add(t *testing.T, service *Service) {
	t.Helper()
	require.NoError(t, service.Create(t.Context(), "s", w.name))
	require.NoError(t, service.Supervise(t.Context(), "s"))
}

// ref is that of the session's sandbox.
func (w *world) ref() Ref {
	row := w.repository.row("s")
	return Ref{Owner: "me", ID: row.ID, Generation: row.Generation}
}

func (w *world) Plan(context.Context, string, RuntimeName) (Spec, []string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.spec, w.setup, w.planErr
}

func (w *world) BeforeStart(context.Context, string, RuntimeName) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.protected = append(w.protected, true)
	w.runtime.mu.Lock()
	defer w.runtime.mu.Unlock()
	for _, facts := range w.runtime.sandboxes {
		if facts.State == StateMustStop {
			w.protectErr = errors.New("something still runs in the folder")
		}
	}
	return w.protectErr
}

func (w *world) AfterStop(context.Context, string, RuntimeName) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.protected = append(w.protected, false)
	return nil
}

// isProtected says what the engine asked for last.
func (w *world) isProtected() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.protected) > 0 && w.protected[len(w.protected)-1]
}

func (w *world) configure(change func(w *world)) {
	w.mu.Lock()
	defer w.mu.Unlock()
	change(w)
}

func newWorld(setup ...string) *world {
	return &world{
		runtime: newFakeRuntime(), other: newFakeRuntime(), repository: &fakeRepository{rows: map[string]Record{}},
		name: RuntimeDocker, spec: Spec{Dir: "/work"}, setup: setup,
	}
}

// start returns a running Service on this world, as after a start of the API.
func (w *world) start(t *testing.T) *Service {
	t.Helper()
	service := NewService(Options{
		Owner: "me", Repository: w.repository, Runtimes: map[RuntimeName]Runtime{w.name: w.runtime, w.otherName(): w.other},
		Workspace: w, HostPorts: w.hostPorts, Events: w.bus, Logger: slog.New(slog.DiscardHandler),
	})
	require.NoError(t, service.Start(t.Context()))
	return service
}

// crash ends a Service without any cleaning up.
func crash(service *Service) {
	service.cancel(ErrClosing)
	service.background.Wait()
}

// phase returns the state once all is quiet. Before the first probe, which runs in the
// background, it would be PhaseUnavailable.
func phase(t *testing.T, service *Service) Phase {
	t.Helper()
	synctest.Wait()
	status, err := service.Status("s")
	require.NoError(t, err)
	return status.Phase
}
