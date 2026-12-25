package sandbox

import (
	"fmt"
	"time"
)

// CommandKind is something to do to a sandbox.
type CommandKind string

// The commands. The last two are Minke's own.
const (
	commandNone    CommandKind = ""
	CommandStart   CommandKind = "start" // "Make it run", from wherever it is. Also creates.
	CommandRetry   CommandKind = "retry" // The same, and runs a failed setup command again.
	CommandStop    CommandKind = "stop"
	CommandRestart CommandKind = "restart"
	CommandRebuild CommandKind = "rebuild"
	// CommandSwitch gives the session a sandbox of another runtime, and brings it up.
	CommandSwitch CommandKind = "switch"
	CommandDelete CommandKind = "delete"
	// commandResume finds out what is true after a start of the API or an outage,
	// and finishes what was tearing down.
	commandResume CommandKind = "resume"
	commandLook   CommandKind = "look"
)

// Stage is a visible part of bringing a sandbox up.
type Stage string

// The stages, in order.
const (
	StageFolder  Stage = "folder"
	StageSandbox Stage = "sandbox"
	StageCheck   Stage = "check" // Whether the image has what is needed.
	StageSetup   Stage = "setup"
)

// StopCause is why a sandbox is not running.
type StopCause string

// The causes.
const (
	CauseAsked   StopCause = "asked"
	CauseOutside StopCause = "outside" // Something other than Minke ended it.
	CauseRuntime StopCause = "runtime" // The runtime went away under it.
	CauseMemory  StopCause = "out_of_memory"
	CauseIdle    StopCause = "idle" // Nobody has used it for a while.
)

// Record is the stored row. It is written before the runtime is called, so
// whatever the runtime holds, a row explains. What its pointers point to is never
// changed in place, because Status reads copies of the row.
type Record struct {
	// These have columns of their own. A session has one sandbox at a time, and another ID
	// means another sandbox.
	ID        string      `json:"-"`
	SessionID string      `json:"-"`
	Runtime   RuntimeName `json:"-"`

	Instance   string // Who holds the sandbox: Info.Instance.
	Generation int

	// Spec and Setup are what the sandbox was made with. They are empty until the first start.
	Spec  Spec
	Setup []string // Shell lines.
	// CheckedLayer is the files in which Spec.Checks have succeeded.
	CheckedLayer string
	SetupLayer   string // SetupDone counts for these files only.
	SetupDone    int

	Operation *Operation // Under way, or cut off by a crash.
	Seen      *Facts     // The last answer. Nil: there is no sandbox.
	StopCause StopCause
	Failure   *Failure // Of the last operation.
	DeletedAt *time.Time
}

// Operation is a command at work.
type Operation struct {
	ID    string
	Kind  CommandKind
	Stage Stage
	Since time.Time
	// NextID is that of the sandbox to which CommandSwitch moves the session. It is stored
	// before that sandbox is made, so that nobody takes it for one without a session.
	NextID string
}

// Failure says why an operation did not work. It is also the error a caller
// gets, so a command that joined another learns the same as the one that started.
type Failure struct {
	Stage       Stage
	Command     int // Index into Record.Setup.
	ExitCode    int
	Message     string
	Log         string // The end of the output.
	Interrupted bool   // Minke stopped halfway; nothing is known to be wrong.
	At          time.Time
	cause       error // Not stored.
}

func (f *Failure) Unwrap() error { return f.cause }

func (f *Failure) Error() string { return fmt.Sprintf("%s: %s", f.Stage, f.Message) }

func (r *Record) setupFinished() bool {
	return r.Seen != nil && r.SetupDone >= len(r.Setup) &&
		(len(r.Setup) == 0 || r.SetupLayer == r.Seen.Layer) &&
		(len(r.Spec.Checks) == 0 || r.CheckedLayer == r.Seen.Layer)
}

func (r *Record) running() bool { return r.Seen != nil && r.Seen.State == StateRunning }

type verdict int

const (
	runNow             verdict = iota
	joinRunning                // The one in the way does this already: share its result.
	waitForRunning             // Let it finish, then run.
	replaceRunning             // Cancel it, let it unwind, then run.
	refuseWhileDeleted         // Nothing outlives a delete.
)

// arbitrate is the whole conflict policy: the last accepted command wins, and
// nothing outlives a delete. have is the newest accepted command, at work or
// still queued.
func arbitrate(have, want CommandKind) verdict {
	switch {
	case have == commandNone:
		return runNow
	case have == commandLook:
		return replaceRunning // Nobody waits for a look, and what follows looks itself.
	case want == commandResume:
		return joinRunning // Whatever runs ends by looking.
	case have == CommandDelete && want != CommandDelete:
		return refuseWhileDeleted
	case have == CommandRebuild && want == CommandRebuild:
		return replaceRunning // The settings may have changed since.
	case have == CommandSwitch && want == CommandSwitch:
		return replaceRunning // It may be to another runtime.
	case have == want:
		return joinRunning
	case have == CommandStop, have == commandResume:
		return waitForRunning // Both are short.
	case want == CommandStart, want == CommandRetry:
		return joinRunning // Start, retry, restart, rebuild, and switch all end running.
	default:
		return replaceRunning
	}
}

// Phase is what the user sees of a sandbox.
type Phase string

// The phases.
const (
	PhaseUnavailable Phase = "unavailable"
	PhaseWorking     Phase = "working" // Status.Operation and Stage say on what.
	PhaseSettingUp   Phase = "setting_up"
	PhaseSetupFailed Phase = "setup_failed"
	PhaseFailed      Phase = "failed"
	PhaseRunning     Phase = "running"
	PhaseStopped     Phase = "stopped"
	PhaseDeleting    Phase = "deleting"
)

// Health is whether the runtime answers. It is one value for all sandboxes, so an
// outage is one problem and not one per session.
type Health struct {
	Up     bool
	Info   Info
	Reason string
	Since  time.Time
}

// Status is a sandbox as the user sees it.
type Status struct {
	SessionID string
	Phase     Phase
	Since     time.Time // Zero when unknown.
	Operation CommandKind
	Stage     Stage
	StopCause StopCause
	Failure   *Failure
	Runtime   RuntimeName
	// Elsewhere means that it is unavailable because another daemon answers than the one
	// that has it. A rebuild makes a new one here.
	Elsewhere bool
	// Reason says why it is unavailable.
	Reason string
}

// DeriveStatus alone decides what the user sees. It is never stored.
func DeriveStatus(r Record, h Health) Status {
	st := Status{SessionID: r.SessionID, Failure: r.Failure, StopCause: r.StopCause, Runtime: r.Runtime}
	is := func(p Phase, since time.Time) Status {
		st.Phase, st.Since = p, since
		return st
	}
	switch {
	case r.DeletedAt != nil:
		return is(PhaseDeleting, *r.DeletedAt)
	case !h.Up, r.Instance != "" && r.Instance != h.Info.Instance:
		st.Elsewhere, st.Reason = h.Up, h.Reason
		return is(PhaseUnavailable, h.Since)
	case r.Operation != nil:
		st.Operation, st.Stage = r.Operation.Kind, r.Operation.Stage
		if r.Operation.Stage == StageSetup {
			return is(PhaseSettingUp, r.Operation.Since)
		}
		return is(PhaseWorking, r.Operation.Since)
	case r.running() && !r.setupFinished():
		if r.Failure != nil {
			return is(PhaseSetupFailed, r.Failure.At)
		}
		return is(PhaseSetupFailed, r.Seen.StartedAt)
	case r.running():
		// With a Failure when a rebuild failed: the old sandbox still runs.
		return is(PhaseRunning, r.Seen.StartedAt)
	case r.Failure != nil && (r.Seen == nil || r.Failure.Stage != StageSetup):
		return is(PhaseFailed, r.Failure.At)
	case r.Seen != nil:
		return is(PhaseStopped, r.Seen.EndedAt)
	default: // Never created, or removed outside Minke. Start makes a new one.
		return is(PhaseStopped, time.Time{})
	}
}
