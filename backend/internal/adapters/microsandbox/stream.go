package microsandbox

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cgund98/minke/backend/internal/adapters/guest"
	"github.com/cgund98/minke/backend/internal/adapters/guest/programoutput"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

// Exec implements sandbox.Runtime.
func (r *Runtime) Exec(ctx context.Context, ref sandbox.Ref, id sandbox.ProcessID, command sandbox.Command) (sandbox.Stream, error) {
	if len(command.Args) == 0 && command.Terminal == nil {
		return nil, errors.New("microsandbox: no program to run")
	}
	v := r.vm(ref)
	ctx, current, release, err := v.use(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	started, err := startStream(r.command(execArgs(v.name, current, id, command)...), command.Terminal != nil)
	if err != nil {
		return nil, err
	}
	started.askGuest = func(ctx context.Context, question string, args ...string) (string, error) {
		// As for any command: msb would start a VM that has stopped.
		ctx, now, release, err := v.use(ctx)
		if err != nil {
			return "", err
		}
		defer release()
		if now != current {
			return "", sandbox.ErrNotRunning
		}
		ctx, cancel := context.WithTimeout(ctx, callTimeout)
		defer cancel()
		return r.runGuest(ctx, v.name, current, current.user, append([]string{question, string(id)}, args...)...)
	}
	forget := current.remember(started, id)
	select {
	case <-started.begun:
		go func() { <-started.over; forget() }() // At the latest with the VM.
		return started, nil
	case <-started.over:
		if started.hasBegun() { // And has ended since.
			forget()
			return started, nil
		}
		err = started.failure() // Without a word from minke-guest.
	case <-ctx.Done():
		err = ctx.Err()
	}
	started.abandon()
	forget()
	return nil, current.explained(err)
}

// execArgs are for minke-guest as root, which starts the program as the person's user.
func execArgs(name string, in *run, id sandbox.ProcessID, command sandbox.Command) []string {
	uid, gid, _ := strings.Cut(in.user, ":")
	var options []string
	for _, variable := range command.Env {
		options = append(options, "--env", variable)
	}
	program, reported := command.Args, []string{"run-reported"}
	if len(program) == 0 { // The folder may be gone, so minke-guest looks for itself.
		program = []string{guest.Command, "shell", command.Dir}
	} else if command.Dir != "" {
		options = append(options, "--workdir", command.Dir)
	}
	if command.Terminal != nil {
		reported = append(reported, "--terminal="+sizeText(*command.Terminal))
	}
	reported = append(reported, uid, gid, string(id))
	args := guestArgs(name, in, "0:0", append(reported, program...)...)
	return slices.Insert(args, 1, options...)
}

// stream is one program in a VM. One goroutine reads what minke-guest reports. It ends with
// msb, which ends when the program's outputs do, or with the VM, or after Close once the
// program has ended.
type stream struct {
	client         *exec.Cmd
	stdin          io.WriteCloser
	stdout, stderr *io.PipeReader
	message        *limitedBuffer // Of msb itself. Read it after over.
	terminal       bool
	passing        atomic.Bool // It waits for whoever reads the outputs.
	inputNotRead   atomic.Bool // Since the last input.
	// askGuest runs a command of minke-guest for the program.
	askGuest func(ctx context.Context, question string, args ...string) (string, error)

	begun  chan struct{} // The program was started.
	exited chan struct{} // It has ended, or nobody will know. The two fields below are set.
	code   int
	err    error
	over   chan struct{} // msb has ended, and was waited for.
	closed chan struct{} // Nobody reads the outputs any more.
	close  sync.Once
}

func startStream(client *exec.Cmd, terminal bool) (*stream, error) {
	s := &stream{
		client: client, terminal: terminal, message: &limitedBuffer{limit: maxMessage},
		begun: make(chan struct{}), exited: make(chan struct{}), over: make(chan struct{}), closed: make(chan struct{}),
	}
	client.Stderr = s.message
	stdin, stdinErr := client.StdinPipe()
	reported, reportedErr := client.StdoutPipe()
	if err := errors.Join(stdinErr, reportedErr, client.Start()); err != nil {
		return nil, fmt.Errorf("%w: %w", sandbox.ErrUnavailable, err)
	}
	s.stdin = stdin
	stdout, stdoutWriter := io.Pipe()
	stderr, stderrWriter := io.Pipe()
	s.stdout, s.stderr = stdout, stderr
	if terminal { // It has one output, which also gets what minke-guest itself has to say.
		_ = stderrWriter.Close()
		stderrWriter = stdoutWriter
	}
	go func() {
		s.read(programoutput.NewReader(reported), stdoutWriter, stderrWriter)
		s.kill() // It has ended, or sends something that makes no sense.
		_ = client.Wait()
		close(s.over)
	}()
	return s, nil
}

func (s *stream) read(frames *programoutput.Reader, stdout, stderr *io.PipeWriter) {
	begun, exited := false, false
	defer func() {
		if !exited {
			s.err = errors.New("the VM is gone, and with it how the program ended")
			close(s.exited)
		}
		_ = stdout.Close()
		_ = stderr.Close()
	}()
	for {
		kind, data, err := frames.Next()
		if err != nil {
			return
		}
		switch {
		case kind == programoutput.Started && !begun:
			begun = true
			close(s.begun)
		// An error means that Close was called. The end of the program still counts.
		case kind == programoutput.Stdout:
			s.pass(stdout, data)
		case kind == programoutput.Stderr:
			s.pass(stderr, data)
		case kind == programoutput.InputNotRead:
			s.inputNotRead.Store(true)
		case kind == programoutput.Ended && !exited:
			if s.code, s.err = programoutput.ExitCode(data); s.err != nil {
				s.code = 0
			}
			exited = true
			close(s.exited)
			// What the program started may write for a long time yet. After Close, that is for nobody.
			go func() {
				select {
				case <-s.closed:
					s.kill()
				case <-s.over:
				}
			}()
		}
	}
}

func (s *stream) pass(to io.Writer, data []byte) {
	s.passing.Store(true)
	defer s.passing.Store(false)
	_, _ = to.Write(data)
}

func (s *stream) hasBegun() bool {
	select {
	case <-s.begun:
		return true
	default:
		return false
	}
}

// expectEnd is for a program that was ended. If minke-guest does not say so, it hangs, or
// root in the VM has stopped it. Nobody then takes what is typed, so the stream has to go.
func (s *stream) expectEnd() {
	for {
		select {
		case <-s.exited:
			return
		case <-time.After(killedTimeout):
			if !s.passing.Load() { // Or the news may only wait behind output.
				s.kill()
				return
			}
		}
	}
}

func (s *stream) kill() { _ = s.client.Process.Kill() }

// failure says why msb has ended without a program.
func (s *stream) failure() error {
	message := strings.TrimPrefix(strings.TrimSpace(s.message.String()), "error: ")
	return &commandError{code: s.client.ProcessState.ExitCode(), message: message}
}

// abandon is for a program that was not started, as far as anybody knows.
func (s *stream) abandon() {
	_ = s.Close()
	s.kill()
	<-s.over
}

func (s *stream) Stdin() io.WriteCloser {
	if s.terminal {
		return terminalInput{s}
	}
	return s.stdin
}
func (s *stream) Stdout() io.Reader { return s.stdout }
func (s *stream) Stderr() io.Reader { return s.stderr }

// Wait implements sandbox.Stream.
func (s *stream) Wait() (int, error) {
	<-s.exited
	return s.code, s.err
}

func (s *stream) Close() error {
	s.close.Do(func() {
		close(s.closed)
		_ = s.stdout.Close()
		_ = s.stderr.Close()
	})
	return nil
}

// Sample implements sandbox.Runtime.
func (r *Runtime) Sample(ctx context.Context, ref sandbox.Ref) (sandbox.Sample, error) {
	if _, err := r.find(ctx, ref); err != nil {
		return sandbox.Sample{}, err
	}
	v := r.vm(ref)
	ctx, current, release, err := v.use(ctx)
	if err != nil {
		return sandbox.Sample{}, err
	}
	defer release()
	printed, err := r.runGuest(ctx, v.name, current, current.user, "sample")
	if err != nil {
		return sandbox.Sample{}, err
	}
	sample, err := parseSample(printed)
	sample.DockerProblem = current.dockerProblem
	return sample, err
}

// parseSample reads the memory, and then the ports.
func parseSample(printed string) (sandbox.Sample, error) {
	lines := strings.Fields(printed)
	numbers := make([]int64, 0, len(lines))
	for _, line := range lines {
		n, err := strconv.ParseInt(line, 10, 64)
		if err != nil || n < 0 {
			return sandbox.Sample{}, fmt.Errorf("minke-guest printed %.40q for a number", line)
		}
		numbers = append(numbers, n)
	}
	if len(numbers) == 0 {
		return sandbox.Sample{}, errors.New("minke-guest did not print the memory in use")
	}
	sample := sandbox.Sample{MemoryUsed: numbers[0]}
	for _, port := range numbers[1:] {
		if port < 1 || port > 65535 {
			return sandbox.Sample{}, fmt.Errorf("minke-guest printed %d for a port", port)
		}
		sample.Listening = append(sample.Listening, int(port))
	}
	return sample, nil
}

// Dial implements sandbox.Runtime.
func (r *Runtime) Dial(ctx context.Context, ref sandbox.Ref, port int) (sandbox.Connection, error) {
	v := r.vm(ref)
	ctx, current, release, err := v.use(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	select {
	case current.connections <- struct{}{}:
	case <-ctx.Done():
		return nil, current.explained(ctx.Err())
	}
	client := r.command(guestArgs(v.name, current, current.user, "dial", strconv.Itoa(port))...)
	in, inErr := client.StdinPipe()
	out, outErr := client.StdoutPipe()
	if err := errors.Join(inErr, outErr, client.Start()); err != nil {
		<-current.connections
		return nil, fmt.Errorf("%w: %w", sandbox.ErrUnavailable, err)
	}
	return &connection{in: in, out: out, end: sync.OnceFunc(func() {
		_ = client.Process.Kill()
		_ = in.Close()
		_ = client.Wait()
		<-current.connections
	})}, nil
}

// connection is the input and output of minke-guest dial.
type connection struct {
	in  io.WriteCloser
	out io.Reader
	end func()
}

func (c *connection) Read(data []byte) (int, error) {
	n, err := c.out.Read(data)
	if err != nil {
		err = io.EOF // Closed here, or ended there.
	}
	return n, err
}

func (c *connection) Write(data []byte) (int, error) { return c.in.Write(data) }
func (c *connection) CloseWrite() error              { return c.in.Close() }
func (c *connection) Close() error                   { c.end(); return nil }
