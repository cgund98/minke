// Package hostsandbox is the sandbox that restricts nothing: programs run on this
// computer as the user, with all of the user's files, network, and credentials. It
// gives a session the same life cycle as a real sandbox, and nothing else.
package hostsandbox

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/cgund98/minke/backend/internal/adapters/programterminal"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

// Runtime keeps a small file per sandbox, so that a sandbox outlives the API as it
// would with a daemon. It implements sandbox.Runtime.
type Runtime struct {
	dir       string
	processes *processTable
	logger    *slog.Logger
}

// New returns a Runtime that keeps its files in dir.
func New(dir string, logger *slog.Logger) (*Runtime, error) {
	processDir := filepath.Join(dir, "processes")
	if err := os.MkdirAll(processDir, 0o700); err != nil {
		return nil, fmt.Errorf("host sandbox: %w", err)
	}
	boot, err := currentBoot()
	if err != nil {
		return nil, fmt.Errorf("host sandbox: which boot this is: %w", err)
	}
	processes := &processTable{dir: processDir, boot: boot, signal: syscall.Kill, logger: logger}
	return &Runtime{dir: dir, processes: processes, logger: logger}, nil
}

// storedSandbox is the content of a sandbox's file.
type storedSandbox struct {
	Ref       sandbox.Ref
	Spec      sandbox.Spec
	State     sandbox.State
	Boot      string
	StartedAt time.Time
	EndedAt   time.Time
}

func (s storedSandbox) facts() sandbox.Facts {
	return sandbox.Facts{
		Ref: s.Ref, State: s.State, Boot: s.Boot,
		// Setup writes to the user's own files, which every sandbox shares.
		Layer:     "host",
		StartedAt: s.StartedAt, EndedAt: s.EndedAt,
	}
}

// Probe always succeeds: this computer is there.
func (r *Runtime) Probe(context.Context) (sandbox.Info, error) {
	return sandbox.Info{Name: "This computer", Instance: "host"}, nil
}

// Create implements sandbox.Runtime.
func (r *Runtime) Create(_ context.Context, ref sandbox.Ref, spec sandbox.Spec) error {
	return r.write(storedSandbox{Ref: ref, Spec: spec, State: sandbox.StateStopped, EndedAt: time.Now().UTC()})
}

// Start implements sandbox.Runtime.
func (r *Runtime) Start(_ context.Context, ref sandbox.Ref) error {
	stored, err := r.read(ref)
	if err != nil || stored.State == sandbox.StateRunning {
		return err
	}
	stored.State, stored.Boot, stored.StartedAt = sandbox.StateRunning, rand.Text(), time.Now().UTC()
	return r.write(stored)
}

// Stop implements sandbox.Runtime.
func (r *Runtime) Stop(ctx context.Context, ref sandbox.Ref, grace time.Duration) error {
	stored, err := r.read(ref)
	if err != nil {
		return err
	}
	if err := r.KillProcesses(ctx, ref, "", grace); err != nil {
		return err
	}
	if stored.State != sandbox.StateRunning {
		return nil
	}
	stored.State, stored.EndedAt = sandbox.StateStopped, time.Now().UTC()
	return r.write(stored)
}

// Remove implements sandbox.Runtime.
func (r *Runtime) Remove(ctx context.Context, ref sandbox.Ref) error {
	if err := r.KillProcesses(ctx, ref, "", 0); err != nil {
		return err
	}
	if err := os.Remove(r.file(ref)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Inspect implements sandbox.Runtime.
func (r *Runtime) Inspect(_ context.Context, ref sandbox.Ref) (sandbox.Facts, error) {
	stored, err := r.read(ref)
	return stored.facts(), err
}

// List implements sandbox.Runtime.
func (r *Runtime) List(_ context.Context, owner string) ([]sandbox.Facts, error) {
	files, err := filepath.Glob(filepath.Join(r.dir, "*.json"))
	if err != nil {
		return nil, err
	}
	var all []sandbox.Facts
	for _, file := range files {
		stored, err := r.readFile(file)
		if errors.Is(err, sandbox.ErrNotFound) {
			continue // Removed since the listing.
		}
		if err != nil {
			return nil, err
		}
		if stored.Ref.Owner == owner {
			all = append(all, stored.facts())
		}
	}
	return all, nil
}

// Watch has nothing to report: only Minke changes these sandboxes.
func (r *Runtime) Watch(ctx context.Context, _ func(id string)) error {
	<-ctx.Done()
	return ctx.Err()
}

// Exec implements sandbox.Runtime.
func (r *Runtime) Exec(ctx context.Context, ref sandbox.Ref, id sandbox.ProcessID, command sandbox.Command) (sandbox.Stream, error) {
	stored, err := r.read(ref)
	if err != nil {
		return nil, err
	}
	if stored.State != sandbox.StateRunning {
		return nil, sandbox.ErrNotRunning
	}
	// Not CommandContext: ctx covers only the start.
	cmd := &exec.Cmd{}
	if len(command.Args) > 0 {
		cmd = exec.Command(command.Args[0], command.Args[1:]...)
	}
	cmd.Dir = stored.Spec.Dir
	if command.Dir != "" {
		cmd.Dir = command.Dir
	}
	if len(command.Args) == 0 {
		if command.Terminal == nil {
			return nil, errors.New("host sandbox: no program to run")
		}
		useShell(cmd, stored.Spec.Dir)
	}
	mark := markOf(ref, id)
	// Minke's own settings stay out: an agent that works on Minke would open the
	// files of the Minke that runs it.
	cmd.Env = slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "MINKE_") })
	if command.Terminal != nil {
		cmd.Env = append(cmd.Env, encoding()...)
	}
	cmd.Env = append(cmd.Env, stored.Spec.Env...)
	cmd.Env = append(cmd.Env, command.Env...)
	cmd.Env = append(cmd.Env, markVariable+"="+mark)
	var stream *stream
	var terminal string
	if command.Terminal != nil {
		stream, terminal, err = startInTerminal(cmd, *command.Terminal)
	} else {
		stream, err = startWithPipes(cmd)
	}
	if err != nil {
		return nil, fmt.Errorf("start %s: %w", cmd.Path, err)
	}
	if err := r.processes.add(ctx, cmd.Process.Pid, mark, terminal); err != nil {
		// Without a record, a crash could leave it running unseen.
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		// First, because macOS does not let it end while its terminal has output to read.
		err = errors.Join(err, stream.Close())
		_ = cmd.Wait()
		return nil, err
	}
	return stream, nil
}

func startWithPipes(cmd *exec.Cmd) (*stream, error) {
	// A group of its own, so that a signal to the API's group spares it, and so that
	// what it starts can be found.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	// Pipes of our own, because exec.Cmd closes the ones it makes as soon as the
	// program ends, with output still in them.
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, childStdout, err := os.Pipe()
	if err != nil {
		return nil, errors.Join(err, stdin.Close())
	}
	stderr, childStderr, err := os.Pipe()
	if err != nil {
		return nil, errors.Join(err, stdin.Close(), stdout.Close(), childStdout.Close())
	}
	cmd.Stdout, cmd.Stderr = childStdout, childStderr
	err = cmd.Start()
	_ = childStdout.Close()
	_ = childStderr.Close()
	started := &stream{cmd: cmd, stdin: stdin, stdout: stdout, stderr: stderr}
	if err != nil {
		return nil, errors.Join(err, stdin.Close(), started.Close())
	}
	return started, nil
}

// KillProcesses implements sandbox.Runtime.
func (r *Runtime) KillProcesses(ctx context.Context, ref sandbox.Ref, id sandbox.ProcessID, grace time.Duration) error {
	return r.processes.kill(ctx, markOf(ref, id), grace)
}

func (r *Runtime) file(ref sandbox.Ref) string {
	return filepath.Join(r.dir, fmt.Sprintf("%s-g%d.json", ref.ID, ref.Generation))
}

func (r *Runtime) read(ref sandbox.Ref) (storedSandbox, error) {
	stored, err := r.readFile(r.file(ref))
	if err == nil && stored.Ref != ref {
		return storedSandbox{}, sandbox.ErrNotFound // Another installation's.
	}
	return stored, err
}

// readFile takes a damaged file for a missing one: the sandbox is then made again,
// and holds nothing that would be lost.
func (r *Runtime) readFile(path string) (storedSandbox, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return storedSandbox{}, sandbox.ErrNotFound
	}
	if err != nil {
		return storedSandbox{}, err
	}
	var stored storedSandbox
	if err := json.Unmarshal(data, &stored); err != nil {
		r.logger.Warn("the file of a sandbox is damaged", "file", path, "error", err)
		return storedSandbox{}, sandbox.ErrNotFound
	}
	return stored, nil
}

func (r *Runtime) write(stored storedSandbox) error { return writeFile(r.file(stored.Ref), stored) }

// writeFile replaces a file in one step, so a crash leaves the old or the new one,
// also a crash of the computer: the content is on the disk before the name is.
func writeFile(path string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	temporary := path + ".new"
	file, err := os.OpenFile(temporary, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = file.Write(data)
	if err == nil {
		err = file.Sync()
	}
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	return os.Rename(temporary, path)
}

// Sample implements sandbox.Runtime. There is nothing to measure: programs share the
// memory and the ports of this computer.
func (r *Runtime) Sample(context.Context, sandbox.Ref) (sandbox.Sample, error) {
	return sandbox.Sample{}, nil
}

// Dial implements sandbox.Runtime. It is never needed, for the same reason.
func (r *Runtime) Dial(context.Context, sandbox.Ref, int) (sandbox.Connection, error) {
	return nil, sandbox.ErrNoNetwork
}

type stream struct {
	cmd            *exec.Cmd
	stdin          io.WriteCloser
	stdout, stderr io.ReadCloser
	terminal       *programterminal.Terminal // Nil without one.
}

func (s *stream) Stdin() io.WriteCloser { return s.stdin }
func (s *stream) Stdout() io.Reader     { return s.stdout }
func (s *stream) Stderr() io.Reader     { return s.stderr }
func (s *stream) Close() error          { return errors.Join(s.stdout.Close(), s.stderr.Close()) }

func (s *stream) Wait() (int, error) {
	err := s.cmd.Wait()
	var exit *exec.ExitError
	if err == nil || errors.As(err, &exit) {
		return s.cmd.ProcessState.ExitCode(), nil // -1 after a signal.
	}
	return 0, err
}

// markOf names a program, or with an empty id the start of every mark in the
// sandbox.
func markOf(ref sandbox.Ref, id sandbox.ProcessID) string {
	return strings.Join([]string{ref.Owner, ref.ID, fmt.Sprint(ref.Generation), string(id)}, "/")
}

// RemoveVolumes implements sandbox.Runtime. There are none.
func (r *Runtime) RemoveVolumes(context.Context, string, string) error { return nil }
