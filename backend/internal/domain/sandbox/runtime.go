// Package sandbox runs one sandbox per session: it creates, starts, stops,
// rebuilds, and deletes them, and runs programs inside. What a sandbox is made of
// is behind Runtime.
package sandbox

import (
	"context"
	"errors"
	"io"
	"slices"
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
	// RemoveVolumes deletes the volumes that belong to one sandbox alone, once its last
	// generation is gone. Those that belong to the user stay.
	RemoveVolumes(ctx context.Context, owner, id string) error
	Inspect(ctx context.Context, ref Ref) (Facts, error)
	// List returns every sandbox of this owner, of any generation. Its facts may lack
	// what only Inspect finds out.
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
	// Sample measures a sandbox that runs. One that shares this computer's memory and
	// network has an empty Sample.
	Sample(ctx context.Context, ref Ref) (Sample, error)
	// Dial connects to a port that a program in the sandbox listens on. ctx covers the
	// connecting only. When nobody listens, the connection may just end.
	Dial(ctx context.Context, ref Ref, port int) (Connection, error)
}

// Errors of a Runtime.
var (
	ErrUnavailable = errors.New("sandbox: runtime not available")
	ErrNotFound    = errors.New("sandbox: not found")
	ErrNotRunning  = errors.New("sandbox: not running")
	ErrNoNetwork   = errors.New("sandbox: it has no network of its own")
)

// Ref names one sandbox.
type Ref struct {
	Owner      string // This Minke installation: a random ID in its database.
	ID         string // The sandbox's, not the session's.
	Generation int    // Raised by a rebuild, so old and new can exist together.
}

// Info is what Probe found.
type Info struct {
	Name     string // For people, such as "This computer".
	Instance string // This daemon or host. Another one's "not found" means nothing.
}

// RuntimeName names a Runtime. A sandbox keeps the one it was created with. A session can move
// to another sandbox.
type RuntimeName string

// The runtimes.
const (
	RuntimeHost   RuntimeName = "host" // Restricts nothing.
	RuntimeDocker RuntimeName = "docker"
	// RuntimeMicroVM is a small virtual machine, in which the agent has a Docker of its own.
	RuntimeMicroVM RuntimeName = "microvm"
)

// Isolated is false when programs can do whatever the user can.
func (n RuntimeName) Isolated() bool { return n != RuntimeHost }

// Spec is fixed when a sandbox is created. A change takes a new sandbox.
type Spec struct {
	Dir string // Where programs start: the session's folder.
	Env []string

	// The rest is for runtimes that isolate.

	Image string
	// ImageArchive is a file with the Image, when that is on this computer only.
	ImageArchive string
	User         User   // Who programs run as, so that new files belong to the person.
	Home         string // The user's home, in the sandbox's own files.
	MemoryMB     int
	CPUs         int
	Mounts       []Mount
	// Skills are the skills and agents that settings name, which Mounts also hold. A start does not make
	// a sandbox again for a change of them: the user is asked to rebuild instead.
	Skills []ListedSkill
	Checks []Check // Run once in new files, before setup.
}

// ListedSkill is a skill, or an agent, that a setting names, as it is mounted.
type ListedSkill struct {
	Name string // What the CLI calls it.
	// Agent says that it is an agent file, and not a skill's folder.
	Agent bool
	// Slug names the folder that holds the skill's own folder, for people. It is the add-dir's
	// name, and the CLI shows it when two skills have one name.
	Slug   string
	Source string // The skill's real folder on this computer, or the agent's real file.
	Target string // Where it is in the sandbox.
}

// withoutSkills is the Spec without what is only about skills.
func (s Spec) withoutSkills() Spec {
	s.Skills = nil
	s.Mounts = slices.DeleteFunc(slices.Clone(s.Mounts), func(m Mount) bool { return m.Listed })
	if len(s.Mounts) == 0 {
		s.Mounts = nil // So that no mounts is one thing, to reflect.DeepEqual.
	}
	return s
}

// keepingSkillsOf is the Spec with the skills of a sandbox that exists, which cannot change
// its mounts.
func (s Spec) keepingSkillsOf(made Spec) Spec {
	var mounts []Mount
	put := false
	place := func() {
		if !put {
			put = true
			for _, m := range made.Mounts {
				if m.Listed {
					mounts = append(mounts, m)
				}
			}
		}
	}
	for _, m := range s.Mounts {
		if m.Listed {
			place() // Where the new ones were.
			continue
		}
		mounts = append(mounts, m)
	}
	place()
	s.Mounts, s.Skills = mounts, slices.Clone(made.Skills)
	return s
}

// SkillsDiffer says whether two Specs have other skills, or the same in another order,
// which decides which one wins a name.
func SkillsDiffer(a, b Spec) bool { return !slices.Equal(a.Skills, b.Skills) }

// User is a user of the host, by number.
type User struct{ UID, GID int }

// Mount shows a folder or file of the host in the sandbox.
type Mount struct {
	Purpose  string // For people, such as "Conversations".
	Source   string // Absolute, or the name of a volume.
	Target   string
	ReadOnly bool
	// File says which file is at Source, when replacing it matters: a running sandbox keeps
	// the old one. It is not what the file holds.
	File string
	// Volume means that the runtime keeps the files, and that they outlive the
	// sandbox. It belongs to the user, or to the sandbox where a runtime cannot share it.
	Volume bool
	// Listed says that the mount is for a skill or an agent that a setting names. A start does
	// not change them in a sandbox that exists.
	//
	// The name in a stored record stays "Skill": rows made before agents have it, and reading
	// them as unlisted would make the next start replace the sandbox.
	Listed bool `json:"Skill"`
	// DiskGB makes a volume a disk of this size, which only one sandbox at a time can use.
	DiskGB int
}

// Check is a program that has to succeed in every usable image.
type Check struct {
	Args    []string
	Missing string // What is wrong otherwise, in a sentence for people.
}

// Facts is one look, read back from the runtime and not from the Spec.
type Facts struct {
	Ref   Ref
	State State
	Boot  string // One run of the sandbox.
	Layer string // The files that setup wrote to.
	Name  string // What people find it by in the runtime. May be empty.

	StartedAt time.Time
	EndedAt   time.Time
	// OutOfMemory means that it ended because it reached its limit.
	OutOfMemory bool
}

// Sample is one measurement.
type Sample struct {
	MemoryUsed int64 // In bytes.
	Listening  []int // Ports that Dial can reach.
	// DockerProblem says why a VM has no Docker of its own.
	DockerProblem string
}

// Connection is a connection to a server in a sandbox.
type Connection interface {
	io.ReadWriteCloser
	CloseWrite() error // Says that nothing more comes. Answers still do.
}

// State is what the runtime says about a sandbox.
type State string

// The states a Runtime reports.
const (
	StatePartial State = "partial" // Left by a Create that did not finish.
	StateStopped State = "stopped"
	StateRunning State = "running"
	// StateMustStop is one in which programs may still run, but which cannot be used: its Stop
	// was cut off, or somebody else has started it. Only a Stop leads on.
	StateMustStop State = "must_stop"
)

// ProcessID names one program in a sandbox. The caller chooses it.
type ProcessID string

// Command is a program to run.
type Command struct {
	// Args may be empty with a Terminal. Then it is the sandbox's interactive shell, which
	// starts in the sandbox's Dir if its own is gone.
	Args []string
	Env  []string // Added to the sandbox's.
	Dir  string   // Empty: the sandbox's.
	// Terminal gives the program a terminal of this size. All that it writes is then in
	// Stdout, and Stderr is empty. Closing Stdin does nothing: a terminal has no end.
	Terminal *TerminalSize
}

// TerminalSize is in characters.
type TerminalSize struct{ Columns, Rows uint16 }

// ErrNoTerminal means that a program was started without one.
var ErrNoTerminal = errors.New("sandbox: the program has no terminal")

// ErrInputNotRead means that a program with a terminal does not read what is typed, and that
// there is no more room for it. The rest is dropped.
var ErrInputNotRead = errors.New("the program does not read what is typed, so the rest was dropped")

// ErrEarlierInputNotRead is the same for what was typed before. The input that gets this error
// was typed.
var ErrEarlierInputNotRead = errors.New("the program did not read what was typed before, so that was dropped")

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
	// Resize changes the size of the program's terminal, or returns ErrNoTerminal.
	Resize(ctx context.Context, size TerminalSize) error
	// Folder is where the program itself is now, not what it has started.
	Folder(ctx context.Context) (string, error)
	// RunsCommand says whether something else than the program, a shell, has its terminal:
	// a command that it runs, and not one in the background or suspended.
	RunsCommand(ctx context.Context) (bool, error)
}
