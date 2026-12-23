package sandbox

import (
	"context"
	"errors"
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
	runtime Runtime

	mu   sync.Mutex // Never held during a Runtime call.
	open map[Ref]*openSandbox
}

type openSandbox struct {
	boot     string
	starting sync.WaitGroup // Add only under Processes.mu, while it is in the map.
}

func newProcesses(runtime Runtime) *Processes {
	return &Processes{runtime: runtime, open: make(map[Ref]*openSandbox)}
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
	defer p.mu.Unlock()
	p.open[ref] = &openSandbox{boot: boot}
	return nil
}

// close refuses new programs, waits for starts under way, and ends the rest.
func (p *Processes) close(ctx context.Context, ref Ref, grace time.Duration) error {
	p.mu.Lock()
	known := p.open[ref]
	delete(p.open, ref) // From here on nobody adds to known.starting.
	p.mu.Unlock()
	if known == nil {
		return nil
	}
	known.starting.Wait() // Each start ends within callTimeout.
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
	p.mu.Unlock()
	defer known.starting.Done()

	// Not the caller's cancellation: a start that is dropped halfway leaves a
	// process that nobody knows.
	startCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), callTimeout)
	defer cancel()
	stream, err := p.runtime.Exec(startCtx, ref, id, command)
	if err != nil {
		return nil, err
	}
	process := &Process{Stream: stream, runtime: p.runtime, ref: ref, id: id, done: make(chan struct{})}
	go func() { // Ends with the program, which every Stop ends.
		process.exitCode, process.exitErr = stream.Wait()
		close(process.done)
	}()
	return process, nil
}

// Process is a program that runs in a sandbox.
type Process struct {
	Stream
	runtime Runtime
	ref     Ref
	id      ProcessID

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
	return p.runtime.KillProcesses(ctx, p.ref, p.id, grace)
}
