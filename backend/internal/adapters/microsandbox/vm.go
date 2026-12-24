package microsandbox

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cgund98/minke/backend/internal/adapters/guest"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

const (
	// holderTimeout is how long a holder may take to end once its VM has stopped.
	holderTimeout   = 5 * time.Second
	stopOthersGrace = time.Second
	// forceTimeout is how long minke-guest tries force once the grace is over.
	forceTimeout = 5 * time.Second
	// dockerTimeout is more than minke-guest waits for Docker.
	dockerTimeout = 15 * time.Second
	// maxConnections is well below the 128 clients with which msb can no longer stop a VM.
	maxConnections = 64
	// otherBootCode is what minke-guest ends with when the VM is not in the boot that the
	// command was for.
	otherBootCode = 75
	bootVariable  = "MINKE_BOOT"
)

// vm is what this Minke knows of a VM.
type vm struct {
	name string
	id   string // The session's.
	// changing is held for writing while the VM starts or stops, and for reading while a
	// program starts: msb exec would start a VM that has stopped.
	changing sync.RWMutex

	mu      sync.Mutex
	running *run
}

// run is one boot of a VM, with its holder.
type run struct {
	boot      string
	user      string // "501:20"
	startedAt time.Time
	// dockerProblem says why the VM has no Docker. Set before the run is shown.
	dockerProblem string
	connections   chan struct{} // Holds one for each.

	holder  *exec.Cmd
	input   io.Closer
	message *limitedBuffer // Of the holder. Read it after ended.
	ended   chan struct{}  // Closed once the holder has ended.
	// stopping ends before the VM does, so that no start of a program holds up the stop.
	stopping context.Context
	stop     context.CancelFunc

	streamsMu sync.Mutex
	streams   map[*stream]sandbox.ProcessID
}

// remember keeps a program's stream for KillProcesses, until forget is called.
func (in *run) remember(s *stream, id sandbox.ProcessID) (forget func()) {
	in.streamsMu.Lock()
	defer in.streamsMu.Unlock()
	if in.streams == nil {
		in.streams = map[*stream]sandbox.ProcessID{}
	}
	in.streams[s] = id
	return func() {
		in.streamsMu.Lock()
		defer in.streamsMu.Unlock()
		delete(in.streams, s)
	}
}

// expectEnds needs that the programs with this ID were ended.
func (in *run) expectEnds(id sandbox.ProcessID) {
	in.streamsMu.Lock()
	defer in.streamsMu.Unlock()
	for s, its := range in.streams {
		if id == "" || its == id {
			go s.expectEnd() // Ends with the stream, at the latest with the VM.
		}
	}
}

func (v *vm) current() *run {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.running
}

// use returns the current run, which does not end by Stop until release is called. ctx ends
// when somebody wants to stop the VM.
func (v *vm) use(ctx context.Context) (_ context.Context, _ *run, release func(), err error) {
	if !v.changing.TryRLock() { // It is starting or stopping.
		return nil, nil, nil, sandbox.ErrNotRunning
	}
	current := v.current()
	if current == nil || current.stopping.Err() != nil {
		v.changing.RUnlock()
		return nil, nil, nil, sandbox.ErrNotRunning
	}
	ctx, cancel := context.WithCancel(ctx)
	forget := context.AfterFunc(current.stopping, cancel)
	return ctx, current, func() { forget(); cancel(); v.changing.RUnlock() }, nil
}

// Start implements sandbox.Runtime.
func (r *Runtime) Start(ctx context.Context, ref sandbox.Ref) error {
	v := r.vm(ref)
	v.changing.Lock()
	defer v.changing.Unlock()
	found, err := r.find(ctx, ref)
	if err != nil {
		return err
	}
	if current := v.current(); current != nil && current.stopping.Err() == nil && found.Status == statusRunning {
		return nil
	}
	if found.Status != statusStopped { // Somebody else has started it, or it hangs.
		if err := r.force(ctx, v.name); err != nil {
			return err
		}
	}
	if _, err := r.helperFolder(); err != nil {
		return err
	}
	started, err := r.hold(ctx, v, found.Config.Labels[userLabel])
	if err != nil {
		return err
	}
	err = r.prepare(ctx, v.name, started, found)
	if err == nil {
		v.mu.Lock()
		v.running = started
		v.mu.Unlock()
		select {
		case <-started.ended: // Before it was shown, so nobody else takes it back.
			r.forget(v, started)
			err = errors.New("the VM ended while it started")
		default:
			return nil
		}
	}
	endCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanUpTimeout)
	defer cancel()
	return errors.Join(err, r.endRun(endCtx, v.name, started, 0))
}

var userAndGroup = regexp.MustCompile(`^[1-9][0-9]*:[0-9]+$`)

// hold starts the VM, and returns when its holder says that it is up.
func (r *Runtime) hold(ctx context.Context, v *vm, user string) (*run, error) {
	if !userAndGroup.MatchString(user) {
		return nil, fmt.Errorf("the VM's user is %q. Rebuild it", user)
	}
	holder := r.command("run", "--quiet", "--name", v.name, "--stream", "--", guest.Command, "hold", "--until-input-ends")
	started := &run{
		user: user, holder: holder, message: &limitedBuffer{limit: maxMessage},
		connections: make(chan struct{}, maxConnections), ended: make(chan struct{}),
	}
	holder.Stderr = started.message
	input, inputErr := holder.StdinPipe()
	// Not StdoutPipe: Wait would close it under the reader.
	output, outputWriter := io.Pipe()
	holder.Stdout = outputWriter
	if err := errors.Join(inputErr, holder.Start()); err != nil {
		return nil, fmt.Errorf("%w: %w", sandbox.ErrUnavailable, err)
	}
	started.input = input
	started.stopping, started.stop = context.WithCancel(context.Background())
	go func() { // Ends with the holder, which ends when its input does.
		_ = holder.Wait()
		_ = outputWriter.Close()
		started.stop()
		close(started.ended)
		r.forget(v, started)
		r.tellWatchers(v.id)
	}()

	first := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(io.LimitReader(output, 128)).ReadString('\n')
		first <- strings.TrimSpace(line)
		_, _ = io.Copy(io.Discard, output)
	}()
	fail := func(err error) (*run, error) {
		endCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanUpTimeout)
		defer cancel()
		return nil, errors.Join(err, r.endRun(endCtx, v.name, started, 0))
	}
	select {
	case started.boot = <-first:
	case <-ctx.Done():
		return fail(ctx.Err())
	case <-time.After(callTimeout):
		return fail(errors.New("the VM did not start in time"))
	}
	if started.boot == "" {
		<-started.ended // Its output has ended, so it has too.
		return nil, fmt.Errorf("the VM did not start: %w", translated(&exec.ExitError{ProcessState: holder.ProcessState}, started.message.String()))
	}
	started.startedAt = time.Now().UTC()
	return started, nil
}

func (r *Runtime) forget(v *vm, ended *run) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.running == ended {
		v.running = nil
	}
}

// prepare gives the VM's files to the user, and starts its Docker. Without Docker the VM can
// be used all the same, and Sample says why there is none.
func (r *Runtime) prepare(ctx context.Context, name string, started *run, found inspectedVM) error {
	home := ""
	for _, variable := range found.Config.Env {
		if variable.Key == "HOME" {
			home = variable.Value
		}
	}
	uid, gid, _ := strings.Cut(started.user, ":")
	args := []string{"prepare", uid, gid, home}
	for _, m := range found.Config.Mounts {
		if m.Type == "Named" && strings.HasPrefix(m.Guest, home+"/") {
			args = append(args, m.Guest)
		}
	}
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	if _, err := r.runGuest(callCtx, name, started, "0:0", args...); err != nil {
		return fmt.Errorf("prepare the VM: %w", err)
	}
	dockerCtx, cancelDocker := context.WithTimeout(ctx, dockerTimeout)
	defer cancelDocker()
	if _, err := r.runGuest(dockerCtx, name, started, "0:0", "start-docker", gid); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		started.dockerProblem = err.Error()
		r.logger.Warn("a VM has no Docker", "vm", name, "reason", err)
	}
	return nil
}

// guestArgs are the arguments of msb for minke-guest. Every command names its user, and the
// boot that it is for.
func guestArgs(name string, in *run, user string, args ...string) []string {
	return append([]string{
		"exec", "--quiet", "--stream", "--user", user, "--env", bootVariable + "=" + in.boot, name, "--", guest.Command,
	}, args...)
}

// runGuest runs minke-guest to its end, and returns what it printed.
func (r *Runtime) runGuest(ctx context.Context, name string, in *run, user string, args ...string) (string, error) {
	printed, err := r.callFor(ctx, guestArgs(name, in, user, args...)...)
	if err != nil {
		return "", in.explained(err)
	}
	return string(printed), nil
}

// explained turns the errors of a VM that has ended into ErrNotRunning.
func (in *run) explained(err error) error {
	var no *commandError
	if errors.As(err, &no) {
		if no.code == otherBootCode {
			return fmt.Errorf("%w: %w", sandbox.ErrNotRunning, err)
		}
		if strings.Contains(no.message, "exec session ended") {
			select { // The VM is going away under it, or the program was killed.
			case <-in.ended:
			case <-time.After(killedTimeout):
			}
		}
	}
	select {
	case <-in.ended:
		return fmt.Errorf("%w: %w", sandbox.ErrNotRunning, err)
	default:
	}
	if errors.Is(err, context.Canceled) && in.stopping.Err() != nil {
		return fmt.Errorf("%w: it is stopping", sandbox.ErrNotRunning)
	}
	return err
}

// Stop implements sandbox.Runtime.
func (r *Runtime) Stop(ctx context.Context, ref sandbox.Ref, grace time.Duration) error {
	v := r.vm(ref)
	if current := v.current(); current != nil {
		current.stop()
	}
	v.changing.Lock() // Soon: what held it has just been canceled.
	defer v.changing.Unlock()
	if current := v.current(); current != nil {
		if grace > 0 && current.dockerProblem == "" {
			// Its containers get the same grace. A database wants to put its files in order.
			dockerCtx, cancel := context.WithTimeout(ctx, grace+time.Second)
			_, _ = r.runGuest(dockerCtx, v.name, current, "0:0", "stop-docker", grace.String())
			cancel()
		}
		err := r.endRun(ctx, v.name, current, grace)
		select {
		case <-current.ended:
			r.forget(v, current)
		default: // The stop was cut off. Until its holder ends, the VM may run.
		}
		return err
	}
	found, err := r.find(ctx, ref)
	if err != nil || found.Status == statusStopped {
		return err
	}
	return r.force(ctx, v.name)
}

// endRun ends the VM and its holder. Whatever happens, the holder's input is closed, which
// ends the VM by itself.
func (r *Runtime) endRun(ctx context.Context, name string, current *run, grace time.Duration) error {
	current.stop()
	select {
	case <-current.ended:
		return nil
	default:
	}
	err := r.end(ctx, name, grace)
	_ = current.input.Close()
	select {
	case <-current.ended:
		return nil // Whatever msb said, nothing holds the VM any more.
	case <-time.After(holderTimeout):
		// Its VM notices, and ends too.
		_ = current.holder.Process.Kill()
		<-current.ended
	case <-ctx.Done(): // Such as when Minke closes. It ends by itself now.
		return errors.Join(err, ctx.Err())
	}
	return err
}

// end stops a VM, by force when it does not stop in time. It writes its files to the disk
// first, so it gets a second in any case.
func (r *Runtime) end(ctx context.Context, name string, grace time.Duration) error {
	seconds := max(1, int(math.Ceil(grace.Seconds())))
	_, err := r.call(ctx, "stop", "--quiet", "--timeout", strconv.Itoa(seconds), name)
	if err == nil || errors.Is(err, sandbox.ErrNotFound) || ctx.Err() != nil {
		return err
	}
	return r.force(ctx, name)
}

// KillProcesses implements sandbox.Runtime.
func (r *Runtime) KillProcesses(ctx context.Context, ref sandbox.Ref, id sandbox.ProcessID, grace time.Duration) error {
	v := r.vm(ref)
	ctx, current, release, err := v.use(ctx)
	if err != nil {
		return nil //nolint:nilerr // Nothing runs where nothing can.
	}
	defer release()
	callCtx, cancel := context.WithTimeout(ctx, grace+forceTimeout+callTimeout)
	defer cancel()
	_, err = r.runGuest(callCtx, v.name, current, current.user, "kill", string(id), grace.String())
	if errors.Is(err, sandbox.ErrNotRunning) {
		return nil
	}
	if err == nil {
		current.expectEnds(id)
	}
	return err
}
