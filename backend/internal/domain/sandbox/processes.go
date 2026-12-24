package sandbox

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"time"
)

// ErrNotOpen means that the sandbox is stopped, stopping, or not yet cleared of
// an earlier Minke's processes.
var ErrNotOpen = errors.New("sandbox: not open for processes")

// Processes runs programs inside sandboxes. Programs end with the API.
//
// Only a supervisor's job opens and closes a sandbox. Starting and talking to a
// program goes straight here: typing is not a command to the sandbox.
type Processes struct {
	runtime   Runtime
	hostPorts HostPorts       // Nil in tests without ports.
	closing   context.Context // Ends when Minke closes, and gives up every start.

	mu   sync.Mutex // Never held during a Runtime call.
	open map[Ref]*openSandbox

	forwarding sync.Mutex       // Held for a whole forward. Always taken before mu.
	usedBefore map[usedPort]int // The number outside, so that a link stays the same.
}

type openSandbox struct {
	boot     string
	running  int              // Programs that settings wait for, also those being started. Guarded by Processes.mu.
	starting sync.WaitGroup   // Add only under Processes.mu, while it is in the map.
	ports    map[int]HostPort // By the number inside. Guarded by Processes.mu.
}

func newProcesses(closing context.Context, runtime Runtime, hostPorts HostPorts) *Processes {
	return &Processes{
		closing: closing, runtime: runtime, hostPorts: hostPorts, open: make(map[Ref]*openSandbox), usedBefore: make(map[usedPort]int),
	}
}

// openFor lets programs start in a running sandbox. It first ends those of an
// earlier Minke, or a leftover install would fight the next one. Opening the same
// boot twice does nothing.
func (p *Processes) openFor(ctx context.Context, ref Ref, boot string) error {
	p.mu.Lock()
	known := p.open[ref]
	p.mu.Unlock()
	if known != nil && known.boot == boot {
		return nil
	}
	if err := p.runtime.KillProcesses(ctx, ref, "", 0); err != nil {
		return err
	}
	p.mu.Lock()
	old := p.open[ref].takePorts()
	p.open[ref] = &openSandbox{boot: boot, ports: make(map[int]HostPort)}
	p.mu.Unlock()
	closePorts(old)
	return nil
}

// takePorts returns the ports to close, once.
func (o *openSandbox) takePorts() []HostPort {
	if o == nil {
		return nil
	}
	ports := slices.Collect(maps.Values(o.ports))
	clear(o.ports)
	return ports
}

// dropPorts closes the ports of a sandbox that has ended by itself.
func (p *Processes) dropPorts(ref Ref) {
	p.mu.Lock()
	ports := p.open[ref].takePorts()
	p.mu.Unlock()
	closePorts(ports)
}

// busy says whether a program runs that changed settings have to wait for. Those with a
// terminal do not count: a shell that somebody forgot would hold the settings back forever.
func (p *Processes) busy(ref Ref) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.open[ref] != nil && p.open[ref].running > 0
}

// close refuses new programs, waits for starts under way, and ends the rest.
func (p *Processes) close(ctx context.Context, ref Ref, grace time.Duration) error {
	p.mu.Lock()
	known := p.open[ref]
	delete(p.open, ref) // From here on nobody adds to known.starting or known.ports.
	ports := known.takePorts()
	p.mu.Unlock()
	closePorts(ports)
	if known == nil {
		return nil
	}
	select {
	case <-waitFor(&known.starting): // Each start ends within callTimeout.
	case <-ctx.Done(): // Such as when Minke closes. The next start of the sandbox ends what is left.
		return ctx.Err()
	}
	return p.runtime.KillProcesses(ctx, ref, "", grace)
}

// start runs a program. The caller has to read both of its outputs.
func (p *Processes) start(ctx context.Context, ref Ref, id ProcessID, command Command) (*Process, error) {
	p.mu.Lock()
	known := p.open[ref]
	if known == nil {
		p.mu.Unlock()
		return nil, ErrNotOpen
	}
	// In the same critical section as the check, so close either refuses this
	// program or waits for it.
	known.starting.Add(1)
	counted := 1
	if command.Terminal != nil {
		counted = 0
		command.Env = append(slices.Clip(command.Env), "TERM=xterm-256color", "COLORTERM=truecolor")
	}
	known.running += counted
	p.mu.Unlock()
	ended := func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		known.running -= counted
	}
	defer known.starting.Done()

	// Not the caller's cancellation: a start that is dropped halfway leaves a
	// process that nobody knows.
	startCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), callTimeout)
	defer cancel()
	defer context.AfterFunc(p.closing, cancel)()
	stream, err := p.runtime.Exec(startCtx, ref, id, command)
	if err != nil {
		ended()
		return nil, err
	}
	process := &Process{Stream: stream, processes: p, sandbox: known, ref: ref, id: id, done: make(chan struct{})}
	go func() { // Ends with the program, which every Stop ends.
		process.exitCode, process.exitErr = stream.Wait()
		ended()
		close(process.done)
	}()
	return process, nil
}

// Process is a program that runs in a sandbox.
type Process struct {
	Stream
	processes *Processes
	sandbox   *openSandbox
	ref       Ref
	id        ProcessID

	done     chan struct{} // Closed once the two fields below are set.
	exitCode int
	exitErr  error
}

// Done closes when the program itself has ended.
func (p *Process) Done() <-chan struct{} { return p.done }

// Wait returns how the program ended.
func (p *Process) Wait() (int, error) {
	<-p.done
	return p.exitCode, p.exitErr
}

// Kill ends the program and everything it started, by force after grace.
func (p *Process) Kill(ctx context.Context, grace time.Duration) error {
	return p.processes.runtime.KillProcesses(ctx, p.ref, p.id, grace)
}

// SandboxStopped says whether the run of the sandbox in which it started is over, or
// about to be.
func (p *Process) SandboxStopped() bool {
	p.processes.mu.Lock()
	defer p.processes.mu.Unlock()
	return p.processes.open[p.ref] != p.sandbox
}
