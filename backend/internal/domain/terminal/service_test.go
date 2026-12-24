package terminal

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

var size = sandbox.TerminalSize{Columns: 80, Rows: 24}

// fakeShell writes what a test says, and keeps what is typed.
type fakeShell struct {
	inputErr   error  // Of each input, which arrives all the same.
	id, folder string // Where it was started.
	output     *io.PipeReader
	writes     *io.PipeWriter
	done       chan struct{}

	mu       sync.Mutex
	typed    bytes.Buffer
	sizes    []sandbox.TerminalSize
	now      string // Its folder.
	code     int
	stopped  bool
	kills    int
	delay    time.Duration                           // How long a new size and Kill take.
	command  func(ctx context.Context) (bool, error) // Nil: at the prompt.
	doneOnce sync.Once
}

func (f *fakeShell) Stdin() io.WriteCloser { return f }
func (f *fakeShell) Stdout() io.Reader     { return f.output }
func (f *fakeShell) Stderr() io.Reader     { return strings.NewReader("") }
func (f *fakeShell) Close() error          { return f.output.Close() }
func (f *fakeShell) Done() <-chan struct{} { return f.done }
func (f *fakeShell) Wait() (int, error)    { <-f.done; return f.code, nil }

func (f *fakeShell) Write(data []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n, _ := f.typed.Write(data)
	return n, f.inputErr
}

func (f *fakeShell) Resize(_ context.Context, size sandbox.TerminalSize) error {
	time.Sleep(f.delay)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sizes = append(f.sizes, size)
	return nil
}

func (f *fakeShell) Folder(context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now, nil
}

func (f *fakeShell) RunsCommand(ctx context.Context) (bool, error) {
	if f.command == nil {
		return false, nil
	}
	return f.command(ctx)
}

func (f *fakeShell) SandboxStopped() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stopped
}

func (f *fakeShell) Kill(context.Context, time.Duration) error {
	time.Sleep(f.delay)
	f.mu.Lock()
	f.kills++
	f.mu.Unlock()
	f.exit(-1)
	return nil
}

func (f *fakeShell) killed() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.kills
}

func (f *fakeShell) exit(code int) {
	f.doneOnce.Do(func() {
		f.code = code
		close(f.done)
		_ = f.writes.Close()
	})
}

func (f *fakeShell) says(t *testing.T, text string) {
	t.Helper()
	_, err := io.WriteString(f.writes, text)
	require.NoError(t, err)
}

type fakeSandboxes struct {
	mu     sync.Mutex
	shells []*fakeShell
	before func() error
}

func (f *fakeSandboxes) StartShell(_ context.Context, _, id, folder string, _ sandbox.TerminalSize) (Shell, error) {
	if f.before != nil {
		if err := f.before(); err != nil {
			return nil, err
		}
	}
	output, writes := io.Pipe()
	started := &fakeShell{id: id, folder: folder, output: output, writes: writes, done: make(chan struct{})}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.shells = append(f.shells, started)
	return started, nil
}

func (f *fakeSandboxes) shell(n int) *fakeShell {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.shells[n]
}

func (f *fakeSandboxes) started() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.shells)
}

type anySession struct{}

func (anySession) CheckExists(context.Context, string) error { return nil }

// inService runs a test on a clock of its own, and checks that no goroutine is left.
func inService(t *testing.T, test func(t *testing.T, s *Service, sandboxes *fakeSandboxes)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		sandboxes := &fakeSandboxes{}
		s := NewService(anySession{}, sandboxes)
		test(t, s, sandboxes)
		s.Shutdown()
	})
}

func open(t *testing.T, s *Service, id string) Opened {
	t.Helper()
	opened, err := s.Open(t.Context(), "s", id, size)
	require.NoError(t, err)
	return opened
}

func attach(t *testing.T, s *Service, o Opened) *Window {
	t.Helper()
	window, err := s.Attach(t.Context(), "s", o.ID, o.ShellID)
	require.NoError(t, err)
	t.Cleanup(window.Close)
	return window
}

func next(t *testing.T, w *Window) Piece {
	t.Helper()
	piece, err := w.Next(t.Context())
	require.NoError(t, err)
	return piece
}

func TestTwoOpensStartOneShell(t *testing.T) {
	inService(t, func(t *testing.T, s *Service, sandboxes *fakeSandboxes) {
		t.Helper()
		sandboxes.before = func() error { time.Sleep(time.Second); return nil }
		var ids [2]string
		var opens sync.WaitGroup
		for i := range ids {
			opens.Go(func() {
				opened, err := s.Open(t.Context(), "s", "a", size)
				assert.NoError(t, err)
				ids[i] = opened.ShellID
			})
		}
		opens.Wait()
		assert.Equal(t, ids[0], ids[1])
		assert.Equal(t, 1, sandboxes.started())
	})
}

func TestNumbersAndLimit(t *testing.T) {
	inService(t, func(t *testing.T, s *Service, sandboxes *fakeSandboxes) {
		t.Helper()
		for n := range maxTerminals {
			assert.Equal(t, n+1, open(t, s, fmt.Sprint(n)).Number)
		}
		_, err := s.Open(t.Context(), "s", "more", size)
		require.ErrorIs(t, err, ErrTooMany)
		_, err = s.Open(t.Context(), "other", "a", size)
		require.NoError(t, err)

		require.NoError(t, s.Close(t.Context(), "s", "3"))
		assert.Equal(t, 1, sandboxes.shell(3).killed())
		assert.Zero(t, sandboxes.shell(4).killed())
		assert.Equal(t, 4, open(t, s, "again").Number)
		list := s.List("s")
		assert.Len(t, list, maxTerminals)
		assert.Equal(t, Terminal{ID: "again", Number: 4}, list[3])
		s.Forget("s")
		assert.Empty(t, s.List("s"))
	})
}

func TestAFailedStartLeavesNoTerminal(t *testing.T) {
	inService(t, func(t *testing.T, s *Service, sandboxes *fakeSandboxes) {
		t.Helper()
		sandboxes.before = func() error { return sandbox.ErrNotOpen }
		_, err := s.Open(t.Context(), "s", "a", size)
		require.ErrorIs(t, err, sandbox.ErrNotOpen)
		assert.Empty(t, s.terminals)
	})
}

func TestClosingDuringAStartLeavesNoShell(t *testing.T) {
	inService(t, func(t *testing.T, s *Service, sandboxes *fakeSandboxes) {
		t.Helper()
		sandboxes.before = func() error { time.Sleep(time.Second); return nil }
		started := make(chan struct{})
		go func() {
			defer close(started)
			_, err := s.Open(t.Context(), "s", "a", size)
			assert.NoError(t, err)
		}()
		time.Sleep(time.Millisecond)
		require.NoError(t, s.Close(t.Context(), "s", "a"))
		<-started
		assert.Equal(t, 1, sandboxes.shell(0).killed())
		assert.Empty(t, s.terminals)
	})
}

func TestAttachingLosesAndRepeatsNothing(t *testing.T) {
	inService(t, func(t *testing.T, s *Service, sandboxes *fakeSandboxes) {
		t.Helper()
		opened := open(t, s, "a")
		shell := sandboxes.shell(0)
		shell.says(t, "before")
		synctest.Wait()

		first := attach(t, s, opened)
		assert.Equal(t, Piece{Output: []byte("before"), Position: 6}, next(t, first))
		assert.True(t, next(t, first).Replayed)
		shell.says(t, " after")
		assert.Equal(t, Piece{Output: []byte(" after"), Position: 12}, next(t, first))

		second := attach(t, s, opened)
		assert.Equal(t, EndTakenOver, next(t, first).End.Reason)
		first.Close() // Late. It must not take the shell from the second.
		assert.Equal(t, "before after", string(next(t, second).Output))
		assert.True(t, next(t, second).Replayed)

		shell.says(t, "end")
		shell.exit(3)
		assert.Equal(t, "end", string(next(t, second).Output))
		assert.Equal(t, &End{Reason: EndExited, ExitCode: new(3)}, next(t, second).End)
		assert.Equal(t, 1, shell.killed(), "for what it left behind")

		require.NoError(t, s.Resize(t.Context(), "s", "a", opened.ShellID, size), "it does nothing")
		assert.Empty(t, shell.sizes)
		again := attach(t, s, opened)
		assert.Equal(t, "before afterend", string(next(t, again).Output), "it stays after the end")
	})
}

func TestLateInputDoesNotReachTheNextShell(t *testing.T) {
	inService(t, func(t *testing.T, s *Service, sandboxes *fakeSandboxes) {
		t.Helper()
		first := open(t, s, "a")
		require.NoError(t, s.Write("s", "a", first.ShellID, []byte("one")))
		sandboxes.shell(0).exit(0)
		synctest.Wait()
		require.ErrorIs(t, s.Write("s", "a", first.ShellID, []byte("late")), ErrNoShell)
		second := open(t, s, "a")
		assert.Equal(t, first.Number, second.Number)
		require.ErrorIs(t, s.Write("s", "a", first.ShellID, []byte("late")), ErrNoShell)
		require.NoError(t, s.Write("s", "a", second.ShellID, []byte("two")))
		assert.Equal(t, "one", sandboxes.shell(0).typed.String())
		assert.Equal(t, "two", sandboxes.shell(1).typed.String())
	})
}

func TestTheNextShellStartsInTheLastFolder(t *testing.T) {
	inService(t, func(t *testing.T, s *Service, sandboxes *fakeSandboxes) {
		t.Helper()
		opened := open(t, s, "a")
		shell := sandboxes.shell(0)
		assert.Empty(t, shell.folder)
		shell.now = "/work/web"
		require.NoError(t, s.Write("s", "a", opened.ShellID, []byte("cd web\r")))
		time.Sleep(folderDelay + time.Millisecond)
		synctest.Wait()
		shell.stopped = true
		window := attach(t, s, opened)
		shell.exit(-1)
		assert.True(t, next(t, window).Replayed)
		assert.Equal(t, EndSandboxStopped, next(t, window).End.Reason)
		assert.Zero(t, shell.killed(), "the sandbox did it")

		open(t, s, "a")
		assert.Equal(t, "/work/web", sandboxes.shell(1).folder)
		open(t, s, "b")
		assert.Empty(t, sandboxes.shell(2).folder, "each has its own")
	})
}

// An agent that is root in a VM can answer anything there.
func TestAnAnswerThatIsNoFolderCountsForNothing(t *testing.T) {
	inService(t, func(t *testing.T, s *Service, sandboxes *fakeSandboxes) {
		t.Helper()
		opened := open(t, s, "a")
		shell := sandboxes.shell(0)
		for _, answer := range []string{"/work/web", "", "web", "/a\x00b", "/" + strings.Repeat("a", 5000)} {
			shell.mu.Lock()
			shell.now = answer
			shell.mu.Unlock()
			require.NoError(t, s.Write("s", "a", opened.ShellID, []byte("x\r")))
			time.Sleep(folderDelay + time.Millisecond)
			synctest.Wait()
		}
		shell.exit(0)
		synctest.Wait()
		open(t, s, "a")
		assert.Equal(t, "/work/web", sandboxes.shell(1).folder)
	})
}

func TestInputCountsAlthoughAnEarlierOneWasDropped(t *testing.T) {
	inService(t, func(t *testing.T, s *Service, sandboxes *fakeSandboxes) {
		t.Helper()
		opened := open(t, s, "a")
		shell := sandboxes.shell(0)
		shell.now, shell.inputErr = "/work/web", sandbox.ErrEarlierInputNotRead
		require.ErrorIs(t, s.Write("s", "a", opened.ShellID, []byte("cd web\r")), sandbox.ErrEarlierInputNotRead)
		time.Sleep(folderDelay + time.Millisecond)
		synctest.Wait()
		shell.exit(0)
		synctest.Wait()
		open(t, s, "a")
		assert.Equal(t, "/work/web", sandboxes.shell(1).folder)
	})
}

func TestAShellWaitsForItsWindow(t *testing.T) {
	inService(t, func(t *testing.T, s *Service, sandboxes *fakeSandboxes) {
		t.Helper()
		opened := open(t, s, "a")
		other := open(t, s, "b")
		window := attach(t, s, opened)
		assert.True(t, next(t, window).Replayed)
		var written atomic.Int64
		flood := make(chan struct{})
		go func() {
			defer close(flood)
			for range 100 {
				if _, err := sandboxes.shell(0).writes.Write(make([]byte, 16<<10)); err != nil {
					return
				}
				written.Add(16 << 10)
			}
		}()
		synctest.Wait()
		assert.LessOrEqual(t, written.Load(), int64(keptOutput+32<<10))
		assert.GreaterOrEqual(t, written.Load(), int64(keptOutput))
		sandboxes.shell(1).says(t, "goes on")
		synctest.Wait()
		assert.Equal(t, "goes on", string(next(t, attach(t, s, other)).Output))

		before := written.Load()
		position := next(t, window).Position
		require.NoError(t, s.Drawn("s", "a", opened.ShellID, position+keptOutput), "more than it got")
		synctest.Wait()
		assert.Equal(t, before+maxPiece, written.Load())

		// It says nothing any more. The shell goes on without it.
		time.Sleep(drawTimeout + time.Second)
		<-flood
		for {
			if piece := next(t, window); piece.End != nil {
				assert.Equal(t, EndNotDrawn, piece.End.Reason)
				break
			}
		}
	})
}

func TestAProgramIsBackAfterMuchOutput(t *testing.T) {
	inService(t, func(t *testing.T, s *Service, sandboxes *fakeSandboxes) {
		t.Helper()
		opened := open(t, s, "a")
		shell := sandboxes.shell(0)
		shell.says(t, "\x1b[?1049h\x1b[?1;2004h\x1b[?25l")
		line := "é\x1b[38;5;200mx" + strings.Repeat("y", 7)
		for range 2*keptOutput/len(line) + 1 {
			shell.says(t, line)
		}
		synctest.Wait()
		window := attach(t, s, opened)
		assert.Equal(t, "\x1b[?1h\x1b[?25l\x1b[?1049h\x1b[?2004h", string(next(t, window).Output))
		start := string(next(t, window).Output[:4])
		assert.True(t, strings.HasPrefix(start, "é") || strings.HasPrefix(start, "\x1b[") || strings.Contains("xyyyyyyyé", strings.TrimRight(start, "\x1b[é")), "%q", start)
		shell.mu.Lock()
		defer shell.mu.Unlock()
		assert.Equal(t, []sandbox.TerminalSize{{Columns: 80, Rows: 23}, size}, shell.sizes, "it is told to draw again")
	})
}

// The window tells its size while the program is told to draw again.
func TestTheSizeOfTheWindowIsTheLast(t *testing.T) {
	inService(t, func(t *testing.T, s *Service, sandboxes *fakeSandboxes) {
		t.Helper()
		opened := open(t, s, "a")
		shell := sandboxes.shell(0)
		shell.says(t, strings.Repeat("x", 2*keptOutput+1))
		synctest.Wait()
		shell.delay = 5 * time.Millisecond
		wide := sandbox.TerminalSize{Columns: 120, Rows: 50}
		var resized sync.WaitGroup
		resized.Go(func() {
			time.Sleep(time.Millisecond)
			assert.NoError(t, s.Resize(t.Context(), "s", "a", opened.ShellID, wide))
		})
		attach(t, s, opened)
		resized.Wait()
		shell.mu.Lock()
		defer shell.mu.Unlock()
		assert.Equal(t, wide, shell.sizes[len(shell.sizes)-1], "%v", shell.sizes)
	})
}

func TestAClosingTerminalFreesItsNumber(t *testing.T) {
	inService(t, func(t *testing.T, s *Service, sandboxes *fakeSandboxes) {
		t.Helper()
		for n := range maxTerminals {
			open(t, s, fmt.Sprint(n))
		}
		sandboxes.shell(0).delay = time.Second
		var closed sync.WaitGroup
		closed.Go(func() { assert.NoError(t, s.Close(t.Context(), "s", "0")) })
		synctest.Wait()
		assert.Len(t, s.List("s"), maxTerminals-1)
		assert.Equal(t, 1, open(t, s, "next").Number)
		closed.Wait()
		assert.Len(t, s.List("s"), maxTerminals)
	})
}

func TestAResetEndsModes(t *testing.T) {
	const modes = "\x1b[?1049h\x1b[?1000h\x1b[?2004h"
	for reset, want := range map[string]string{
		"":                   "\x1b[?1000h\x1b[?1049h\x1b[?2004h",
		"\x1bc":              "",
		"\x1b[!p":            "\x1b[?1000h\x1b[?1049h",
		"\x1bc\x1b[?2004h":   "\x1b[?2004h",
		"\x1b[!p\x1b[?1000l": "\x1b[?1000l\x1b[?1049h",
	} {
		var output recentOutput
		output.add([]byte(modes + reset))
		output.add(bytes.Repeat([]byte("x"), 2*keptOutput))
		assert.Equal(t, want, string(output.switches()), "%q", reset)
	}
}

func TestCountsTheShellsThatRunACommand(t *testing.T) {
	inService(t, func(t *testing.T, s *Service, sandboxes *fakeSandboxes) {
		t.Helper()
		answers := []func(context.Context) (bool, error){
			nil, // At the prompt.
			func(context.Context) (bool, error) { return true, nil },
			func(ctx context.Context) (bool, error) { <-ctx.Done(); return false, ctx.Err() },
			func(ctx context.Context) (bool, error) { <-ctx.Done(); return false, ctx.Err() },
			func(context.Context) (bool, error) { return true, nil }, // It has ended.
		}
		for i, answer := range answers {
			open(t, s, fmt.Sprint(i))
			sandboxes.shell(i).command = answer
		}
		_, err := s.Open(t.Context(), "quiet", "a", size)
		require.NoError(t, err)
		sandboxes.shell(4).exit(0)
		synctest.Wait()
		begin := time.Now()
		assert.Equal(t, map[string]int{"s": 3}, s.RunningCommands(t.Context()))
		assert.Equal(t, askTimeout, time.Since(begin), "all are asked at the same time")
	})
}

func TestCleanCut(t *testing.T) {
	const text = "aé\x1b[38;5mb"
	for cut, want := range map[int]int{0: 0, 1: 1, 2: 1, 3: 3, 4: 3, 5: 3, 8: 3, 9: 3, 10: 10} {
		assert.Equal(t, want, cleanCut([]byte(text), cut), cut)
	}
}

func TestShutdownRefusesNewShells(t *testing.T) {
	inService(t, func(t *testing.T, s *Service, sandboxes *fakeSandboxes) {
		t.Helper()
		open(t, s, "a")
		sandboxes.before = func() error { s.Refuse(); return nil }
		_, err := s.Open(t.Context(), "s", "b", size)
		require.ErrorIs(t, err, ErrClosing, "also one that was starting")
		_, err = s.Open(t.Context(), "s", "c", size)
		require.ErrorIs(t, err, ErrClosing)
	})
}
