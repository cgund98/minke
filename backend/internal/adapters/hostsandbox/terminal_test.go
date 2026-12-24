package hostsandbox

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

// typist types into a program with a terminal, and reads what it writes.
type typist struct {
	t      *testing.T
	stream sandbox.Stream
	pieces chan string // Closed at the end of the output.
	seen   string
}

func newTypist(t *testing.T, stream sandbox.Stream) *typist {
	t.Helper()
	p := &typist{t: t, stream: stream, pieces: make(chan string, 1024)}
	go func() {
		defer close(p.pieces)
		buffer := make([]byte, 4096)
		for {
			n, err := stream.Stdout().Read(buffer)
			p.pieces <- string(buffer[:n])
			if err != nil {
				return
			}
		}
	}()
	t.Cleanup(func() { _ = stream.Close() })
	return p
}

func (p *typist) types(line string) {
	p.t.Helper()
	_, err := io.WriteString(p.stream.Stdin(), line+"\n")
	require.NoError(p.t, err)
}

// reads waits for the pattern, and returns its first group.
func (p *typist) reads(pattern string) string {
	p.t.Helper()
	expression := regexp.MustCompile(pattern)
	timeout := time.After(10 * time.Second)
	for {
		if found := expression.FindStringSubmatchIndex(p.seen); found != nil {
			group := p.seen[found[2]:found[3]]
			p.seen = p.seen[found[1]:]
			return group
		}
		select {
		case piece, more := <-p.pieces:
			p.seen += piece
			require.True(p.t, more || expression.MatchString(p.seen), "the output ended: %q", p.seen)
		case <-timeout:
			require.Fail(p.t, "not written", "%s in %q", pattern, p.seen)
		}
	}
}

func (p *typist) readsToTheEnd() {
	for piece := range p.pieces {
		p.seen += piece
	}
}

func startShell(t *testing.T, runtime *Runtime, ref sandbox.Ref, id sandbox.ProcessID, folder string) *typist {
	t.Helper()
	stream, err := runtime.Exec(t.Context(), ref, id, sandbox.Command{Dir: folder, Terminal: &sandbox.TerminalSize{Columns: 101, Rows: 31}})
	require.NoError(t, err)
	return newTypist(t, stream)
}

func TestShellHasATerminal(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	runtime, ref := startSandbox(t, t.TempDir())
	shell := startShell(t, runtime, ref, "p", "")
	shell.types("stty size")
	shell.reads(`(31 101)`)
	require.NoError(t, shell.stream.Resize(t.Context(), sandbox.TerminalSize{Columns: 90, Rows: 20}))
	shell.types("stty size")
	shell.reads(`(20 90)`)

	errorOutput, err := io.ReadAll(shell.stream.Stderr())
	require.NoError(t, err)
	assert.Empty(t, errorOutput)
	require.NoError(t, shell.stream.Stdin().Close())
	shell.types("echo $((40+2)); exit 3")
	shell.reads(`(42)`)
	shell.readsToTheEnd()
	code, err := shell.stream.Wait()
	require.NoError(t, err)
	assert.Equal(t, 3, code)
	_, err = shell.stream.Folder(t.Context())
	require.Error(t, err, "its number may be another process now")
}

func TestAShellSaysWhetherItRunsACommand(t *testing.T) {
	paths := []string{"/bin/sh", "/bin/bash", "/bin/zsh"}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			if _, err := os.Stat(path); err != nil {
				t.Skip("not on this computer")
			}
			t.Setenv("SHELL", path)
			t.Setenv("HOME", t.TempDir()) // Without the person's own files.
			t.Setenv("ZDOTDIR", "")
			runtime, ref := startSandbox(t, t.TempDir())
			shell := startShell(t, runtime, ref, "p", "")
			becomes := func(want bool) {
				t.Helper()
				require.Eventually(t, func() bool {
					runs, err := shell.stream.RunsCommand(t.Context())
					return err == nil && runs == want
				}, 5*time.Second, 10*time.Millisecond)
			}
			shell.types(`echo "=$((40+2))="`)
			shell.reads(`=(42)=`)
			becomes(false)
			shell.types("sleep 100")
			becomes(true)
			_, err := io.WriteString(shell.stream.Stdin(), "\x1a") // Ctrl+Z.
			require.NoError(t, err)
			becomes(false)
			shell.types(`bg; echo "=$((40+3))="`)
			shell.reads(`=(43)=`)
			becomes(false)
		})
	}
}

func TestCtrlCGetsPastInputThatNobodyReads(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	for name, lines := range map[string]int{"that fits": 30, "that waits on Linux": 800, "that is too much": 100_000} {
		t.Run(name, func(t *testing.T) {
			runtime, ref := startSandbox(t, t.TempDir())
			shell := startShell(t, runtime, ref, "p", "")
			becomes := func(want bool) {
				t.Helper()
				require.Eventually(t, func() bool {
					runs, err := shell.stream.RunsCommand(t.Context())
					return err == nil && runs == want
				}, 5*time.Second, 10*time.Millisecond)
			}
			// It says so itself, because a program that has only just begun may miss Ctrl+C.
			shell.types("sh -c 'echo $((40+2)); exec sleep 100'")
			shell.reads(`(42)`)
			becomes(true)
			_, err := io.WriteString(shell.stream.Stdin(), strings.Repeat("echo =$((50+1))=\n", lines))
			if err != nil || lines == 100_000 {
				require.ErrorIs(t, err, sandbox.ErrInputNotRead)
			}
			_, err = io.WriteString(shell.stream.Stdin(), "\x03")
			require.NoError(t, err)
			becomes(false)
			shell.types("echo $((40+3))")
			assert.NotContains(t, shell.reads(`(?s)(.*)43`), "=51=", "what was dropped must not run")
		})
	}
}

func TestCtrlCIsAKeyForAProgramThatWantsIt(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	runtime, ref := startSandbox(t, t.TempDir())
	shell := startShell(t, runtime, ref, "p", "")
	shell.types("stty -isig -echo; echo $((40+2)); cat -v")
	shell.reads(`(42)`)
	shell.types("a\x03b")
	shell.reads(`(a\^Cb)`)
}

func TestAShellThatCannotBeRecordedEnds(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	runtime, ref := startSandbox(t, t.TempDir())
	runtime.processes.dir = filepath.Join(t.TempDir(), "gone")
	result := make(chan error, 1)
	go func() {
		_, err := runtime.Exec(t.Context(), ref, "p", sandbox.Command{Terminal: &sandbox.TerminalSize{Columns: 80, Rows: 24}})
		result <- err
	}()
	select {
	case err := <-result:
		require.Error(t, err)
	case <-time.After(10 * time.Second):
		require.Fail(t, "it still starts")
	}
}

// As in an app that was started from the Finder.
func TestAShellTakesUTF8WithoutALocale(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	for _, name := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		t.Setenv(name, "")
	}
	runtime, ref := startSandbox(t, t.TempDir())
	shell := startShell(t, runtime, ref, "p", "")
	shell.types("echo =$(locale charmap)=")
	assert.Equal(t, "UTF-8", shell.reads(`=([A-Z][\w.-]+)=`))
}

func TestShellTellsAndTakesAFolder(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	runtime, ref := startSandbox(t, t.TempDir())
	folder, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	folder = filepath.Join(folder, "é $(x) 'y")
	require.NoError(t, os.Mkdir(folder, 0o700))

	first := startShell(t, runtime, ref, "first", folder)
	first.types("echo ready $((1+1))")
	first.reads(`(ready 2)`)
	now, err := first.stream.Folder(t.Context())
	require.NoError(t, err)
	assert.Equal(t, folder, now)
	first.types("cd /; echo moved $((1+1))")
	first.reads(`(moved 2)`)
	now, err = first.stream.Folder(t.Context())
	require.NoError(t, err)
	assert.Equal(t, "/", now)

	stored, err := runtime.read(ref)
	require.NoError(t, err)
	worktree, err := filepath.EvalSymlinks(stored.Spec.Dir)
	require.NoError(t, err)
	second := startShell(t, runtime, ref, "second", folder+"/gone")
	second.types("echo ready $((1+1))")
	second.reads(`(ready 2)`)
	now, err = second.stream.Folder(t.Context())
	require.NoError(t, err)
	assert.Equal(t, worktree, now)
}

func TestShellEndsAtOnceWithItsJobs(t *testing.T) {
	for _, path := range []string{"/bin/sh", "/bin/bash", "/bin/zsh"} {
		t.Run(filepath.Base(path), func(t *testing.T) {
			if !executable(path) {
				t.Skip("not on this computer")
			}
			t.Setenv("SHELL", path)
			t.Setenv("ZDOTDIR", t.TempDir()) // The person's own files would run otherwise.
			t.Setenv("HOME", t.TempDir())
			runtime, ref := startSandbox(t, t.TempDir())
			shell := startShell(t, runtime, ref, "p", "")
			shell.types("sleep 60 & echo job=$!=")
			job, err := strconv.Atoi(shell.reads(`job=(\d+)=`))
			require.NoError(t, err)
			go shell.readsToTheEnd()
			ended := make(chan struct{})
			go func() { _, _ = shell.stream.Wait(); close(ended) }()

			const grace = 10 * time.Second
			begin := time.Now()
			require.NoError(t, runtime.KillProcesses(t.Context(), ref, "p", grace))
			assert.Less(t, time.Since(begin), grace/2, "without force")
			<-ended
			assert.False(t, alive(job))
		})
	}
}

func TestOnlyProgramsOnTheirOwnTerminalAreHungUp(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	runtime, ref := startSandbox(t, t.TempDir())
	shell := startShell(t, runtime, ref, "p", "")
	go shell.readsToTheEnd()
	go func() { _, _ = shell.stream.Wait() }()
	other, err := runtime.Exec(t.Context(), ref, "p", sandbox.Command{Args: []string{"sleep", "60"}})
	require.NoError(t, err)
	go func() { _, _ = other.Wait() }()

	hungUp := map[int]bool{}
	runtime.processes.signal = func(pid int, signal syscall.Signal) error {
		if signal == syscall.SIGHUP {
			hungUp[pid] = true
		}
		return syscall.Kill(pid, signal)
	}
	require.NoError(t, runtime.KillProcesses(t.Context(), ref, "p", 5*time.Second))
	assert.True(t, hungUp[startedPID(t, shell.stream)])
	assert.False(t, hungUp[startedPID(t, other)])
}

func TestCloseEndsAReadOfATerminal(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	runtime, ref := startSandbox(t, t.TempDir())
	shell := startShell(t, runtime, ref, "p", "")
	require.NoError(t, shell.stream.Resize(t.Context(), sandbox.TerminalSize{Columns: 90, Rows: 20}))
	require.NoError(t, shell.stream.Close())
	shell.readsToTheEnd()
	assert.True(t, alive(startedPID(t, shell.stream)))
	go func() { _, _ = shell.stream.Wait() }()
}

func TestNoTerminal(t *testing.T) {
	runtime, ref := startSandbox(t, t.TempDir())
	stream, err := runtime.Exec(t.Context(), ref, "p", shell("exec sleep 60"))
	require.NoError(t, err)
	go func() { _, _ = stream.Wait() }()
	require.ErrorIs(t, stream.Resize(t.Context(), sandbox.TerminalSize{Columns: 1, Rows: 1}), sandbox.ErrNoTerminal)
	_, err = runtime.Exec(t.Context(), ref, "p", sandbox.Command{})
	require.Error(t, err)
}
