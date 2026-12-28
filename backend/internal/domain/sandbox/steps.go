package sandbox

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
	"sync"
	"time"
)

// Everything here runs inside a supervisor's one job, which owns s.row meanwhile.
// ctx ends when a later command replaces this one (ErrReplaced) or Minke closes
// (ErrClosing).

// perform records the command, takes the steps, and settles. The runtime is for CommandSwitch.
func (s *supervisor) perform(ctx context.Context, kind CommandKind, cause StopCause, runtime RuntimeName) error {
	if kind == commandResume {
		kind = s.unfinished()
	}
	if kind == commandLook {
		err := s.lookAround(ctx, cause)
		if err == nil {
			s.markRecovered()
			if s.row.running() && s.backend().idleTimeout > 0 && s.backend().processes.closeIdle(ctx, s.ref(), s.backend().idleTimeout) {
				return s.stopIdle(ctx)
			}
		}
		s.suspectIf(ctx, err)
		return err
	}
	if kind != CommandDelete && s.row.DeletedAt != nil {
		return ErrDeleting
	}
	if kind == CommandSwitch && runtime == s.row.Runtime {
		kind = CommandStart // Whoever waits for a switch expects a sandbox that runs.
	}
	if kind == CommandStart && DeriveStatus(s.row, s.backend().Health()).Phase == PhaseRunning {
		// The usual case for a message, without showing "Starting" each time. If it
		// does not run after all, or its settings are old, the full way does the rest.
		if s.lookAround(ctx, CauseOutside) == nil && s.row.running() && s.hasCurrentSettings(ctx) {
			s.backend().processes.touch(s.ref())
			return nil
		}
	}

	// The command is in the row before its first effect.
	s.row.Operation = &Operation{ID: rand.Text(), Kind: kind, Since: now()}
	if kind == CommandSwitch {
		s.row.Operation.NextID = newID()
	}
	if kind == CommandDelete && s.row.DeletedAt == nil {
		at := now()
		s.row.DeletedAt = &at
	}
	err := s.save(ctx)
	switch {
	case err != nil:
	case kind == CommandSwitch:
		err = s.switchTo(ctx, runtime)
	default:
		err = s.sameInstance(ctx)
	}
	if errors.Is(err, ErrOtherInstance) && (kind == CommandRebuild || kind == CommandDelete) {
		err = s.moveHere(ctx)
	}
	if err == nil {
		err = s.steps(ctx, kind)
	}
	if err == nil {
		s.markRecovered()
	}
	return s.settle(ctx, kind, cause, err)
}

// stopIdle stops a sandbox that is closed to new programs already. The next message starts
// it again.
func (s *supervisor) stopIdle(ctx context.Context) error {
	s.logger.Info("stopping a sandbox that nobody uses", "session", s.sessionID)
	s.row.Operation = &Operation{ID: rand.Text(), Kind: CommandStop, Since: now()}
	err := s.save(ctx)
	if err == nil {
		err = s.halt(ctx)
	}
	s.row.StopCause = CauseIdle
	return s.settle(ctx, CommandStop, CauseIdle, err)
}

// unfinished says what a crash or an outage cut off. What tears down is finished;
// what builds is marked, and waits for the user.
func (s *supervisor) unfinished() CommandKind {
	switch op := s.row.Operation; {
	case s.row.DeletedAt != nil:
		return CommandDelete
	case op == nil:
	case op.Kind == CommandStop:
		return CommandStop
	default:
		s.row.Operation = nil
		s.row.Failure = &Failure{Stage: op.Stage, Message: "interrupted", Interrupted: true, At: now()}
	}
	return commandLook
}

func (s *supervisor) steps(ctx context.Context, kind CommandKind) error {
	switch kind {
	case CommandStop:
		return s.halt(ctx)
	case CommandDelete:
		if err := s.halt(ctx); err != nil {
			return err
		}
		if err := s.removeAllBut(ctx, 0); err != nil { // Also a half-finished rebuild's.
			return err
		}
		return s.backend().runtime.RemoveVolumes(ctx, s.owner, s.row.ID)
	case CommandRestart:
		if err := s.halt(ctx); err != nil {
			return err
		}
	case CommandRebuild:
		if err := s.rebuild(ctx); err != nil {
			return err
		}
	case CommandRetry:
		s.row.Failure = nil
	}
	return s.bringUp(ctx)
}

// bringUp looks before each step, so running it again resumes. It returns nil
// only when the sandbox runs and its setup is done.
func (s *supervisor) bringUp(ctx context.Context) error {
	if err := s.enter(ctx, StageFolder); err != nil {
		return err
	}
	if err := s.workspace.EnsureFolder(ctx, s.sessionID); err != nil {
		return err
	}
	if err := s.enter(ctx, StageSandbox); err != nil {
		return err
	}
	if err := s.applySettings(ctx); err != nil {
		return err
	}
	if err := s.removeAllBut(ctx, s.row.Generation); err != nil {
		return err
	}
	ref := s.ref()
	facts, err := s.backend().runtime.Inspect(ctx, ref)
	if err == nil && facts.State == StateMustStop { // BeforeStart needs a folder that nobody uses.
		if err := s.backend().runtime.Stop(ctx, ref, 0); err != nil {
			return err
		}
		if facts, err = s.backend().runtime.Inspect(ctx, ref); err == nil && facts.State == StateMustStop {
			return notUsable(errors.New("the sandbox does not stop. Try again"))
		}
	}
	if errors.Is(err, ErrNotFound) || err == nil && facts.State == StatePartial {
		err = notUsable(s.backend().runtime.Create(ctx, ref, s.row.Spec))
	}
	if err != nil {
		return err
	}
	if facts.State != StateRunning {
		if err := s.workspace.BeforeStart(ctx, s.sessionID, s.row.Runtime); err != nil {
			return err
		}
		if err := s.backend().runtime.Start(ctx, ref); err != nil {
			return notUsable(err)
		}
		if facts, err = s.backend().runtime.Inspect(ctx, ref); err != nil {
			return err
		}
	}
	s.row.Seen, s.row.StopCause = &facts, ""
	// Programs can start from here on, also when setup fails.
	if err := s.backend().processes.openFor(ctx, ref, facts.Boot); err != nil {
		return err
	}
	s.backend().processes.touch(ref)
	s.markRecovered()
	if err := s.check(ctx); err != nil {
		return err
	}
	return s.setUp(ctx)
}

// notUsable makes a Failure of what the runtime refused, such as an image that does
// not exist. An outage, and a command that was given up, stay what they are.
func notUsable(err error) error {
	if err == nil || errors.Is(err, ErrUnavailable) || errors.Is(err, ErrNotFound) ||
		errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return &Failure{Stage: StageSandbox, Message: err.Error(), At: now(), cause: err}
}

// hasCurrentSettings is false also when they cannot be read. The full way then says
// why.
func (s *supervisor) hasCurrentSettings(ctx context.Context) bool {
	if s.backend().processes.busy(s.ref()) {
		return true // See applySettings.
	}
	if s.row.Failure != nil {
		return false // The last try to apply them did not work.
	}
	spec, setup, err := s.workspace.Plan(ctx, s.sessionID, s.row.Runtime)
	return err == nil && s.madeWith(spec, setup)
}

func (s *supervisor) madeWith(spec Spec, setup []string) bool {
	spec.ImageArchive = s.row.Spec.ImageArchive // The same image can come from another file.
	// Skills are left out: a change of them waits for a rebuild that the user asks for.
	return reflect.DeepEqual(spec.withoutSkills(), s.row.Spec.withoutSkills()) && slices.Equal(setup, s.row.Setup)
}

// withoutFiles leaves out which files are mounted.
func withoutFiles(spec Spec) Spec {
	spec.ImageArchive = ""
	spec.Mounts = slices.Clone(spec.Mounts)
	for i := range spec.Mounts {
		spec.Mounts[i].File = ""
	}
	return spec
}

// applySettings reads the settings again. When they have changed, a new sandbox takes
// the place of the old one. One in which a program runs is left alone: the settings
// wait for the next start, or a rebuild.
func (s *supervisor) applySettings(ctx context.Context) error {
	if s.row.running() && s.backend().processes.busy(s.ref()) {
		return nil
	}
	spec, setup, err := s.workspace.Plan(ctx, s.sessionID, s.row.Runtime)
	switch {
	case err != nil:
		return err
	case s.madeWith(spec, setup):
		return nil
	case s.row.Spec.Dir == "": // The first start.
		s.row.Spec, s.row.Setup = spec, setup
		return s.save(ctx)
	case reflect.DeepEqual(withoutFiles(spec.withoutSkills()), withoutFiles(s.row.Spec.withoutSkills())) && slices.Equal(setup, s.row.Setup):
		// A start mounts the new file. The sandbox itself can stay, and so do its skills.
		if err := s.halt(ctx); err != nil {
			return err
		}
		s.row.Spec = spec.keepingSkillsOf(s.row.Spec)
		return s.save(ctx)
	}
	s.logger.Info("the settings of a sandbox have changed; making a new one", "session", s.sessionID)
	return s.replaceSandbox(ctx, spec, setup)
}

// check finds out once whether the image has what is needed, so that a miss is one
// clear failure, and not a strange one later.
func (s *supervisor) check(ctx context.Context) error {
	if len(s.row.Spec.Checks) == 0 || s.row.CheckedLayer == s.row.Seen.Layer {
		return nil
	}
	if err := s.enter(ctx, StageCheck); err != nil {
		return err
	}
	for n, check := range s.row.Spec.Checks {
		id := ProcessID(fmt.Sprintf("check-%s-%d", s.row.Operation.ID, n))
		code, log, err := s.runToEnd(ctx, id, Command{Args: check.Args})
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		if err != nil {
			return &Failure{Stage: StageCheck, Message: err.Error(), Interrupted: true, At: now(), cause: err}
		}
		if code != 0 {
			return &Failure{Stage: StageCheck, ExitCode: code, Message: check.Missing, Log: log, At: now()}
		}
	}
	s.row.CheckedLayer = s.row.Seen.Layer // Saved by the next enter, or by settle.
	return nil
}

// setUp runs the commands that have not succeeded in these files.
func (s *supervisor) setUp(ctx context.Context) error {
	if s.row.SetupLayer != s.row.Seen.Layer { // A new sandbox, or one that keeps nothing.
		s.row.SetupLayer, s.row.SetupDone, s.row.Failure = s.row.Seen.Layer, 0, nil
	}
	if f := s.row.Failure; f != nil && f.Stage == StageSetup && !f.Interrupted {
		return f // Only Try again runs a failed command again; a message does not.
	}
	for s.row.SetupDone < len(s.row.Setup) {
		if err := s.enter(ctx, StageSetup); err != nil {
			return err
		}
		n := s.row.SetupDone
		id := ProcessID(fmt.Sprintf("setup-%s-%d", s.row.Operation.ID, n))
		code, log, err := s.runToEnd(ctx, id, Command{Args: []string{"/bin/sh", "-c", s.row.Setup[n]}})
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		if err != nil || code != 0 {
			failure := &Failure{
				Stage: StageSetup, Command: n, ExitCode: code, Message: s.row.Setup[n], Log: log, At: now(),
			}
			if err != nil {
				failure.Message, failure.Interrupted = err.Error(), true
			}
			return failure
		}
		s.row.SetupDone++ // Saved by the next enter, or by settle.
	}
	return nil
}

// runToEnd runs a program and waits. If ctx ends first the whole process tree
// goes, or the next command would share the sandbox with half an install.
func (s *supervisor) runToEnd(ctx context.Context, id ProcessID, command Command) (int, string, error) {
	process, err := s.backend().processes.start(ctx, s.ref(), id, command)
	if err != nil {
		return 0, "", err
	}
	log := &logTail{}
	var copying sync.WaitGroup
	copying.Go(func() { _, _ = io.Copy(log, process.Stdout()) })
	copying.Go(func() { _, _ = io.Copy(log, process.Stderr()) })
	defer func() {
		// Something the command left running may hold the outputs open, so closing
		// them is what ends the copies.
		_ = process.Close()
		copying.Wait()
	}()

	select {
	case <-process.Done():
	case <-ctx.Done():
		own, cancel := context.WithTimeout(context.WithoutCancel(ctx), settleTimeout)
		defer cancel()
		return 0, "", errors.Join(context.Cause(ctx), process.Kill(own, settleTimeout/2))
	}
	code, err := process.Wait()
	select { // Usually everything is read at once.
	case <-waitFor(&copying):
	case <-time.After(drainTimeout):
	}
	return code, log.String(), err
}

func waitFor(group *sync.WaitGroup) <-chan struct{} {
	done := make(chan struct{})
	go func() { group.Wait(); close(done) }()
	return done
}

// rebuild makes a new sandbox with the current settings, also when they are the same.
func (s *supervisor) rebuild(ctx context.Context) error {
	if s.row.Spec.Dir == "" {
		return nil // There is none yet. The way up makes the first.
	}
	if err := s.enter(ctx, StageFolder); err != nil {
		return err
	}
	if err := s.workspace.EnsureFolder(ctx, s.sessionID); err != nil {
		return err
	}
	if err := s.enter(ctx, StageSandbox); err != nil {
		return err
	}
	spec, setup, err := s.workspace.Plan(ctx, s.sessionID, s.row.Runtime)
	if err != nil {
		return err
	}
	return s.replaceSandbox(ctx, spec, setup)
}

// replaceSandbox creates the new sandbox while the old one still works, so a
// failure costs nothing. One save moves from old to new; bringUp then removes the
// old one, also after a crash.
func (s *supervisor) replaceSandbox(ctx context.Context, spec Spec, setup []string) error {
	if err := s.removeAllBut(ctx, s.row.Generation); err != nil { // An earlier attempt's.
		return err
	}
	next := s.ref()
	next.Generation++
	if err := s.backend().runtime.Create(ctx, next, spec); err != nil {
		return notUsable(err)
	}
	if err := s.halt(ctx); err != nil {
		return err
	}
	s.row.Generation, s.row.Spec, s.row.Setup = next.Generation, spec, setup
	s.row.SetupLayer, s.row.SetupDone, s.row.Failure = "", 0, nil
	return s.save(ctx)
}

// switchTo gives the session a new sandbox of another runtime. It is made while the old one
// still works, so a failure costs nothing. One save moves from old to new. What a crash
// leaves of either has an ID that no session has, so the monitor removes it.
func (s *supervisor) switchTo(ctx context.Context, runtime RuntimeName) error {
	if err := s.enter(ctx, StageFolder); err != nil {
		return err
	}
	if err := s.workspace.EnsureFolder(ctx, s.sessionID); err != nil {
		return err
	}
	if err := s.enter(ctx, StageSandbox); err != nil {
		return err
	}
	spec, setup, err := s.workspace.Plan(ctx, s.sessionID, runtime)
	if err != nil {
		return err
	}
	next := s.backends[runtime]
	info, err := next.runtime.Probe(ctx)
	if err != nil {
		return err
	}
	old, before := s.backend(), s.row
	ref := Ref{Owner: s.owner, ID: s.row.Operation.NextID, Generation: 1}
	err = notUsable(next.runtime.Create(ctx, ref, spec))
	if err == nil {
		err = s.letGo(ctx)
	}
	if err == nil {
		if err = s.workspace.MoveConversation(ctx, s.sessionID, before.Runtime, runtime); err != nil && ctx.Err() == nil {
			err = &Failure{Stage: StageSandbox, Message: "The conversation could not be moved: " + err.Error(), At: now(), cause: err}
		}
	}
	if err == nil {
		before = s.row
		s.row = Record{
			ID: ref.ID, SessionID: s.sessionID, Runtime: runtime, Instance: info.Instance, Generation: ref.Generation,
			Spec: spec, Setup: setup, Operation: s.row.Operation,
		}
		if err = s.save(ctx); err != nil {
			s.row = before
		}
	}
	if err != nil {
		s.discard(ctx, next, ref.ID)
		return err
	}
	s.logger.Info("moved a session to another sandbox", "session", s.sessionID, "from", before.Runtime, "to", runtime)
	s.discard(ctx, old, before.ID)
	return nil
}

// letGo stops the sandbox for good. One whose runtime does not answer is given up: that may
// be why the user moves the session away. The monitor removes it once the runtime is back.
func (s *supervisor) letGo(ctx context.Context) error {
	err := s.sameInstance(ctx)
	if err == nil {
		err = s.halt(ctx)
	}
	if !errors.Is(err, ErrUnavailable) || ctx.Err() != nil {
		return err
	}
	_ = s.backend().processes.close(ctx, s.ref(), 0) // Nothing may start in it when it comes back.
	s.releaseFolder(ctx)
	return nil
}

// discard removes a sandbox that is not the session's, or not any more. What it cannot
// remove, the monitor does when it has looked again.
func (s *supervisor) discard(ctx context.Context, from *backend, id string) {
	if ctx.Err() != nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), settleTimeout)
		defer cancel()
	}
	err := s.remove(ctx, from, id, 0)
	if err == nil {
		err = from.runtime.RemoveVolumes(ctx, s.owner, id)
	}
	if err != nil {
		s.logger.Warn("could not remove a sandbox that no session has; trying again later", "session", s.sessionID, "error", err)
		from.suspect()
	}
}

// halt closes the sandbox to new programs first, so none starts in what is about
// to stop.
func (s *supervisor) halt(ctx context.Context) error {
	s.row.StopCause = CauseAsked
	closeErr := s.backend().processes.close(ctx, s.ref(), stopGrace)
	if err := s.backend().runtime.Stop(ctx, s.ref(), stopGrace); !errors.Is(err, ErrNotFound) {
		err = errors.Join(err, closeErr)
		if err != nil {
			return err
		}
	}
	s.releaseFolder(ctx)
	return nil
}

// releaseFolder is not worth a failure: a folder that stays protected can be used, and the
// next look tries again.
func (s *supervisor) releaseFolder(ctx context.Context) {
	if err := s.workspace.AfterStop(ctx, s.sessionID, s.row.Runtime); err != nil && ctx.Err() == nil {
		s.logger.Warn("could not take back the protection of a session's folder", "session", s.sessionID, "error", err)
	}
}

// removeAllBut asks the runtime what there is, instead of counting generations.
func (s *supervisor) removeAllBut(ctx context.Context, keep int) error {
	return s.remove(ctx, s.backend(), s.row.ID, keep)
}

// remove deletes every generation of a sandbox but one.
func (s *supervisor) remove(ctx context.Context, from *backend, id string, keep int) error {
	all, err := from.runtime.List(ctx, s.owner)
	for _, facts := range all {
		if facts.Ref.ID == id && facts.Ref.Generation != keep {
			err = errors.Join(err, from.runtime.Remove(ctx, facts.Ref))
		}
	}
	return err
}

// settle asks the runtime how things ended instead of assuming. Its context is
// its own: the job's may be the reason it ended.
func (s *supervisor) settle(ctx context.Context, kind CommandKind, cause StopCause, err error) error {
	why := context.Cause(ctx)
	own, cancel := context.WithTimeout(context.WithoutCancel(ctx), settleTimeout)
	defer cancel()

	if kind == CommandDelete && err == nil {
		if err = s.repository.DeleteBySessionID(own, s.sessionID); err == nil {
			s.deleted = true // The loop ends, and Status finds nothing.
			s.feed.changed(s.sessionID)
			return nil
		}
	}
	if lookErr := s.look(own, cause); lookErr != nil {
		s.logger.Warn("could not look at a sandbox", "session", s.sessionID, "error", lookErr)
	}

	tearingDown := kind == CommandStop || kind == CommandDelete
	cutOff := errors.Is(err, ErrUnavailable) || errors.Is(why, ErrClosing)
	keep := err != nil && tearingDown && cutOff && !errors.Is(why, ErrReplaced)
	stage := s.row.Operation.Stage
	stayed := kind == CommandSwitch && s.row.Operation.NextID != s.row.ID
	if !keep { // Kept, it is what the next resume finishes.
		s.row.Operation = nil
	}

	var failure *Failure
	switch {
	case err == nil && kind == CommandStop && s.row.Failure != nil && s.row.Failure.Stage == StageSetup:
		// Kept, or the next message would run the failed command again.
	case err == nil:
		s.row.Failure = nil
	case errors.Is(why, ErrReplaced):
		err = errors.Join(ErrReplaced, err) // The next command says what counts.
	case stayed:
		// The old sandbox has not failed. Whoever asked learns why it is still there.
		s.logger.Warn("could not move a session to another sandbox", "session", s.sessionID, "error", err)
	case errors.As(err, &failure):
		s.row.Failure = failure
	case !keep:
		s.row.Failure = &Failure{Stage: stage, Message: err.Error(), Interrupted: cutOff, At: now()}
	}
	if f := s.row.Failure; f != nil && err != nil && !stayed && !errors.Is(why, ErrReplaced) && !errors.Is(why, ErrClosing) {
		// Not the output, which is the user's.
		s.logger.Warn("a sandbox command did not work", "session", s.sessionID, "command", kind, "stage", f.Stage, "error", f.Message)
	}
	s.suspectIf(ctx, err)
	return errors.Join(err, s.save(own))
}

// suspectIf has the runtime probed again when it seems to be gone. Once it
// answers, every sandbox gets a resume.
func (s *supervisor) suspectIf(ctx context.Context, err error) {
	if ctx.Err() == nil && errors.Is(err, ErrUnavailable) && !errors.Is(err, ErrOtherInstance) {
		s.backend().suspect()
	}
}

// lookAround records what is true, and opens a sandbox whose boot is new to this
// API: after a crash, an outage, or a start from outside.
func (s *supervisor) lookAround(ctx context.Context, cause StopCause) error {
	if err := s.look(ctx, cause); err != nil {
		return err
	}
	if !reflect.DeepEqual(*s.shown.Load(), s.row) {
		if err := s.save(ctx); err != nil {
			return err
		}
	}
	if s.row.running() {
		return s.backend().processes.openFor(ctx, s.ref(), s.row.Seen.Boot)
	}
	s.backend().processes.dropPorts(s.ref())
	if s.row.Seen == nil || s.row.Seen.State != StateMustStop { // Programs may still run in that one.
		s.releaseFolder(ctx)
	}
	return nil
}

// look fills s.row.Seen. An error means that nothing was learned, and the row is
// unchanged.
func (s *supervisor) look(ctx context.Context, cause StopCause) error {
	was := s.row.running()
	facts, err := s.backend().runtime.Inspect(ctx, s.ref())
	switch {
	case errors.Is(err, ErrNotFound):
		// The most dangerous answer. Believe it only from the right daemon, asked
		// now: health may be seconds old.
		if err := s.sameInstance(ctx); err != nil {
			return err
		}
		s.row.Seen = nil
	case err != nil:
		return err
	default:
		s.row.Seen = &facts
	}
	switch {
	case s.row.running():
		s.row.StopCause = "" // Also after a stop that did not happen.
	case was && s.row.StopCause != CauseAsked:
		s.row.StopCause = cause
		if s.row.Seen != nil && s.row.Seen.OutOfMemory {
			s.row.StopCause = CauseMemory
		}
	}
	return nil
}

// sameInstance compares who answers with who holds the sandbox. The first command
// records it, before anything is created.
func (s *supervisor) sameInstance(ctx context.Context) error {
	info, err := s.backend().runtime.Probe(ctx)
	switch {
	case err != nil:
		return err
	case s.row.Instance == "":
		s.row.Instance = info.Instance
	case s.row.Instance != info.Instance:
		return ErrOtherInstance
	}
	return nil
}

// moveHere gives up the sandbox that another daemon has, which may never answer again,
// such as a Docker that was reset. Only that sandbox's own files are lost. If the daemon
// comes back, what it still has is removed there as an orphan, or by the next command.
func (s *supervisor) moveHere(ctx context.Context) error {
	info, err := s.backend().runtime.Probe(ctx)
	if err != nil {
		return err
	}
	s.logger.Info("giving up a sandbox that another daemon has", "session", s.sessionID)
	s.row.Instance, s.row.Seen, s.row.StopCause = info.Instance, nil, ""
	return s.save(ctx)
}

// enter records a stage before its work begins, and is where a replaced command
// notices. It makes a new Operation, because the shown row shares the old one.
func (s *supervisor) enter(ctx context.Context, stage Stage) error {
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	next := *s.row.Operation
	next.Stage, next.Since = stage, now()
	s.row.Operation = &next
	return s.save(ctx)
}

// logTail keeps the end of what is written to it.
type logTail struct {
	mu   sync.Mutex
	data []byte
}

const logTailBytes = 64 << 10

func (l *logTail) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.data = append(l.data, p...)
	if extra := len(l.data) - logTailBytes; extra > 0 {
		l.data = append(l.data[:0], l.data[extra:]...)
	}
	return len(p), nil
}

func (l *logTail) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return string(l.data)
}
