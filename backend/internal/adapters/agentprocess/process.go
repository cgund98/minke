// Package agentprocess runs agent CLIs in the sandboxes of their sessions. It is
// where the agent runner meets the sandbox engine: neither knows the other.
package agentprocess

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

const (
	killGrace = 200 * time.Millisecond
	// keptErrorOutput is how much of the error output an error can show.
	keptErrorOutput = 4 << 10
)

// Command is a program to run in a session's sandbox.
type Command struct {
	Args []string
	Env  []string // Added to the sandbox's.
}

// Process is a program that runs in a sandbox.
type Process interface {
	Stdin() io.WriteCloser
	// Stdout ends when the program has ended, also if something that it started
	// goes on.
	Stdout() io.Reader
	// ErrorOutput is the end of what it wrote to its error output.
	ErrorOutput() string
	// Done is closed when the program has ended.
	Done() <-chan struct{}
	// Kill ends the program and everything it started, and returns when that is
	// gone. It may be called again, and after the end.
	Kill(ctx context.Context) error
}

// Starter starts programs in sandboxes.
type Starter interface {
	Start(ctx context.Context, sessionID, runID string, command Command) (Process, error)
	// StopLeftovers returns when nothing of an earlier Minke runs in the session.
	StopLeftovers(ctx context.Context, sessionID string) error
}

// Processes is the Starter over the sandbox engine.
type Processes struct {
	engine *sandbox.Service
	logger *slog.Logger
}

var _ Starter = (*Processes)(nil)

// NewProcesses returns a Starter for the engine's sandboxes.
func NewProcesses(engine *sandbox.Service, logger *slog.Logger) *Processes {
	return &Processes{engine: engine, logger: logger}
}

// StopLeftovers waits for the engine, which does that when it recovers.
func (p *Processes) StopLeftovers(ctx context.Context, sessionID string) error {
	return p.engine.WaitRecovered(ctx, sessionID)
}

// Start runs a program in the session's sandbox, which has to be running.
func (p *Processes) Start(ctx context.Context, sessionID, runID string, command Command) (Process, error) {
	started, err := p.engine.StartProcess(ctx, sessionID, sandbox.ProcessID(runID), sandbox.Command{Args: command.Args, Env: command.Env})
	if err != nil {
		return nil, err
	}
	logger := p.logger.With("session", sessionID, "run", runID)
	process := &process{Process: started, logger: logger}
	go process.readErrorOutput() // Ends with the output.
	go func() {                  // Ends with the program.
		<-started.Done()
		// What it has started holds the outputs open. They end with it.
		if err := process.Kill(context.Background()); err != nil {
			logger.Error("could not stop what the agent had started", "error", err)
			_ = started.Close() // Or its reader would wait forever.
		}
	}()
	return process, nil
}

type process struct {
	*sandbox.Process
	logger *slog.Logger

	mu   sync.Mutex
	tail string
}

func (p *process) readErrorOutput() {
	reader := bufio.NewReader(p.Stderr())
	for {
		line, err := reader.ReadString('\n')
		if text := strings.TrimSpace(line); text != "" {
			// Not at a higher level: a CLI can say much here, and little of it matters.
			p.logger.Debug("agent error output", "line", text[:min(len(text), 500)])
			p.mu.Lock()
			p.tail += line
			p.tail = p.tail[max(0, len(p.tail)-keptErrorOutput):]
			p.mu.Unlock()
		}
		if err != nil {
			return
		}
	}
}

func (p *process) ErrorOutput() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return strings.TrimSpace(strings.ToValidUTF8(p.tail, ""))
}

func (p *process) Kill(ctx context.Context) error { return p.Process.Kill(ctx, killGrace) }
