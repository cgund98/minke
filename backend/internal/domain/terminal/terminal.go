// Package terminal keeps the interactive shells of the sessions. A terminal is what a
// tab shows. It has one shell at a time, which lives as long as the tab, also while no
// window looks at it.
package terminal

import (
	"context"
	"errors"
	"time"

	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

const (
	// maxTerminals is per session. Each keeps output, and a connection to its shell.
	maxTerminals = 10
	// keptOutput is how much of a shell's output is there again when a tab comes back,
	// and how far a window may be behind. It can be twice as much until it is trimmed.
	keptOutput = 256 << 10
	// maxPiece is the most that a window gets at once.
	maxPiece = 64 << 10

	// drawTimeout is for a window that has output to draw, and says nothing.
	drawTimeout = 20 * time.Second
	// folderDelay gives a cd its time after somebody has pressed Enter.
	folderDelay   = time.Second
	folderTimeout = 5 * time.Second
	// closeGrace is what servers get to clean up when their tab is closed.
	closeGrace = time.Second
	// leftoverGrace is for what a shell left behind that ended by itself.
	leftoverGrace = 200 * time.Millisecond
	killTimeout   = 30 * time.Second
	// askTimeout is for whether a shell runs a command. Somebody waits to quit.
	askTimeout = time.Second
	// drainTimeout is for the last output of a shell that has ended.
	drainTimeout = 500 * time.Millisecond
)

// Errors of the Service.
var (
	// ErrNoShell means that the terminal is not known, or that its shell is another one
	// now, or has ended.
	ErrNoShell = errors.New("the terminal's shell has ended")
	ErrTooMany = errors.New("a session can have 10 terminals; close one first")
	ErrClosing = errors.New("terminal: Minke is closing")
)

// Shell is a program with a terminal that runs in a sandbox.
type Shell interface {
	sandbox.Stream
	// Done closes when the program itself has ended.
	Done() <-chan struct{}
	// Wait returns how it ended.
	Wait() (int, error)
	// Kill ends it and all that it started, by force after grace.
	Kill(ctx context.Context, grace time.Duration) error
	// SandboxStopped says whether the sandbox that it started in is over.
	SandboxStopped() bool
}

// Sandboxes starts shells.
type Sandboxes interface {
	StartShell(ctx context.Context, sessionID, shellID, folder string, size sandbox.TerminalSize) (Shell, error)
}

// Sessions says which sessions there are.
type Sessions interface {
	CheckExists(ctx context.Context, sessionID string) error
}

// Terminal is one terminal of a session.
type Terminal struct {
	ID     string // Chosen by the window.
	Number int    // The lowest that was free. People see it.
}

// EndReason is why a window gets no more output.
type EndReason string

// The reasons.
const (
	EndExited         EndReason = "exited"
	EndSandboxStopped EndReason = "sandbox_stopped"
	EndTakenOver      EndReason = "taken_over" // Another window shows the shell now.
	EndNotDrawn       EndReason = "not_drawn"  // The window has stopped to draw.
	EndGone           EndReason = "gone"       // There is no such shell.
)

// Piece is the next thing that a window gets: output, or one of the two marks.
type Piece struct {
	Output []byte
	// Position counts the shell's bytes up to the end of Output.
	Position int64
	// Replayed marks the end of what was there before the window came.
	Replayed bool
	End      *End
}

// End is the last piece.
type End struct {
	Reason   EndReason
	ExitCode *int // Nil when it is not known.
}

type engine struct{ *sandbox.Service }

// NewSandboxes returns the Sandboxes of the engine.
func NewSandboxes(service *sandbox.Service) Sandboxes { return engine{service} }

func (e engine) StartShell(ctx context.Context, sessionID, shellID, folder string, size sandbox.TerminalSize) (Shell, error) {
	started, err := e.StartProcess(ctx, sessionID, sandbox.ProcessID("shell-"+shellID), sandbox.Command{Dir: folder, Terminal: &size})
	if err != nil {
		return nil, err // Not started, which would make an interface that is not nil.
	}
	return started, nil
}
