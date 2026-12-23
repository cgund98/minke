// Package sandbox runs one sandbox per session: it creates, starts, stops,
// rebuilds, and deletes them, and runs programs inside. What a sandbox is made of
// is behind Runtime.
package sandbox

import (
	"context"
	"errors"
	"io"
	"time"
)

// Runtime is what each kind of sandbox implements. It holds no policy: the
// Service decides when, the Runtime how.
//
// Rules for every method:
//   - The caller chooses the Ref first, so a crash cannot lose a sandbox.
//   - Repeating a call after an unknown outcome is safe.
//   - ErrNotFound means that the runtime answered, and said no. Whatever kept it
//     from answering is ErrUnavailable.
//   - Only what carries Ref.Owner is seen or touched.
type Runtime interface {
	// Probe asks who answers.
	Probe(ctx context.Context) (Info, error)
	// Create makes a stopped sandbox. It clears a partial one with the same Ref
	// first.
	Create(ctx context.Context, ref Ref, spec Spec) error
	// Start makes a stopped sandbox ready to run programs.
	Start(ctx context.Context, ref Ref) error
	// Stop ends every process, by force after grace, and keeps the files.
	Stop(ctx context.Context, ref Ref, grace time.Duration) error
	// Remove deletes the sandbox, never a mounted folder. Removing what is absent
	// succeeds.
	Remove(ctx context.Context, ref Ref) error
	Inspect(ctx context.Context, ref Ref) (Facts, error)
	// List returns every sandbox of this owner, of any generation.
	List(ctx context.Context, owner string) ([]Facts, error)
	// Watch calls look when a sandbox may have changed, until ctx ends or the
	// connection breaks. It is a hint: the caller always inspects.
	Watch(ctx context.Context, look func(id string)) error
	// Exec starts a program and marks it, and all it starts, with id. ctx covers
	// the start, not the program's life.
	Exec(ctx context.Context, ref Ref, id ProcessID, command Command) (Stream, error)
	// KillProcesses ends the processes marked with id, or every marked one when id
	// is empty, with all they started: by force after grace. It returns when they
	// are gone.
	KillProcesses(ctx context.Context, ref Ref, id ProcessID, grace time.Duration) error
}

// Errors of a Runtime.
var (
	ErrUnavailable = errors.New("sandbox: runtime not available")
	ErrNotFound    = errors.New("sandbox: not found")
	ErrNotRunning  = errors.New("sandbox: not running")
)

// Ref names one sandbox.
type Ref struct {
	Owner      string // This Minke installation: a random ID in its database.
	ID         string // The session's ID.
	Generation int    // Raised by a rebuild, so old and new can exist together.
}

// Info is what Probe found.
type Info struct {
	Name     string // For people, such as "This computer".
	Instance string // This daemon or host. Another one's "not found" means nothing.
	// Isolated is false when programs can do whatever the user can.
	Isolated bool
}

// Spec is fixed when a sandbox is created. A change takes a rebuild.
type Spec struct {
	Dir string // Where programs start: the session's folder.
	Env []string
}

// Facts is one look, read back from the runtime and not from the Spec.
type Facts struct {
	Ref   Ref
	State State
	Boot  string // One run of the sandbox.
	Layer string // The files that setup wrote to.

	StartedAt time.Time
	EndedAt   time.Time
}

// State is what the runtime says about a sandbox.
type State string

// The states a Runtime reports.
const (
	StatePartial State = "partial" // Left by a Create that did not finish.
	StateStopped State = "stopped"
	StateRunning State = "running"
)

// ProcessID names one program in a sandbox. The caller chooses it.
type ProcessID string

// Command is a program to run.
type Command struct {
	Args []string
	Env  []string // Added to the sandbox's.
	Dir  string   // Empty: the sandbox's.
}

// Stream is a running program. Both outputs have to be read, or it blocks.
type Stream interface {
	Stdin() io.WriteCloser
	Stdout() io.Reader
	Stderr() io.Reader
	// Wait returns when the program itself has ended; what it started may go on
	// and hold the outputs open. An error means that how it ended is unknown.
	Wait() (exitCode int, err error)
	// Close lets go of the outputs. It does not end the program.
	Close() error
}
