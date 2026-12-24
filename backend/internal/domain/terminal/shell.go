package terminal

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

// shell is one shell of a terminal, from its start until another one replaces it. Its
// goroutines end with the program, or with ctx.
type shell struct {
	Shell
	id  string
	ctx context.Context // The Service's.

	typing  sync.Mutex    // Keeps the input of two requests apart.
	entered chan struct{} // Holds one: a line was typed.
	sizing  chan struct{} // Holds one, for who changes the size. Not a mutex, because that can take long.
	adding  atomic.Bool   // Output waits for a window, so there may be more.
	ended   chan struct{} // Closed after end is set.
	closing atomic.Bool   // Close ends it, with a longer grace for what it started.

	mu      sync.Mutex // Guards what follows. Never held during I/O or a wait.
	changed chan struct{}
	output  recentOutput
	size    sandbox.TerminalSize
	window  *Window // Nil while nobody looks.
	end     *End
}

func newShell(ctx context.Context, id string, started Shell, size sandbox.TerminalSize) *shell {
	return &shell{
		Shell: started, id: id, ctx: ctx, size: size,
		entered: make(chan struct{}, 1), sizing: make(chan struct{}, 1), ended: make(chan struct{}), changed: make(chan struct{}),
	}
}

// tellLocked wakes all who wait for a change.
func (s *shell) tellLocked() {
	close(s.changed)
	s.changed = make(chan struct{})
}

func (s *shell) hasEnded() bool {
	select {
	case <-s.ended:
		return true
	default:
		return false
	}
}

// run reads the output until the program has ended, and cleans up after it. The output
// is read also when nobody looks: on macOS, a shell cannot end before.
func (s *shell) run() {
	read := make(chan struct{})
	go func() {
		defer close(read)
		buffer := make([]byte, 32<<10)
		for {
			n, err := s.Stdout().Read(buffer)
			s.add(buffer[:n])
			if err != nil {
				return
			}
		}
	}()
	end := &End{Reason: EndExited}
	select {
	case <-s.Done():
		switch {
		case s.SandboxStopped():
			end.Reason = EndSandboxStopped
		case !s.closing.Load():
			ctx, cancel := context.WithTimeout(s.ctx, killTimeout)
			_ = s.Kill(ctx, leftoverGrace) // A failure leaves it to the end of the sandbox.
			cancel()
		}
		s.waitForLastOutput(read)
	case <-s.ctx.Done():
		end.Reason = EndSandboxStopped
	}
	_ = s.Close()
	<-read
	s.finish(end)
}

// waitForLastOutput gives up when something still holds the terminal and writes nothing.
func (s *shell) waitForLastOutput(read <-chan struct{}) {
	for {
		select {
		case <-read:
			return
		case <-s.ctx.Done():
			return
		case <-time.After(drainTimeout):
			if !s.adding.Load() {
				return
			}
		}
	}
}

func (s *shell) finish(end *End) {
	select {
	case <-s.Done():
		if code, err := s.Wait(); err == nil {
			end.ExitCode = &code
		} else {
			end.Reason = EndSandboxStopped // Such as a container that something else ended.
		}
	default:
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.end = end
	close(s.ended)
	s.tellLocked()
}

// add keeps output for the windows. It waits while the one that looks is too far behind,
// so that a program does not write faster than somebody can see it.
func (s *shell) add(data []byte) {
	if len(data) == 0 {
		return
	}
	s.adding.Store(true)
	defer s.adding.Store(false)
	timeout := time.NewTimer(drawTimeout)
	defer timeout.Stop()
	var drawn int64
	for {
		s.mu.Lock()
		behind := s.window
		if behind == nil || s.output.end+int64(len(data))-behind.drawn <= keptOutput {
			s.output.add(data)
			s.tellLocked()
			s.mu.Unlock()
			return
		}
		if behind.drawn != drawn {
			drawn = behind.drawn
			timeout.Reset(drawTimeout)
		}
		changed := s.changed
		s.mu.Unlock()
		select {
		case <-changed:
		case <-s.ctx.Done():
			return
		case <-timeout.C:
			s.detach(behind, EndNotDrawn)
		}
	}
}

// detach ends a window, if it still is the one that looks.
func (s *shell) detach(window *Window, reason EndReason) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.window == window {
		s.window = nil
		window.ended = reason
		s.tellLocked()
	}
}

func (s *shell) attach() *Window {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.window != nil {
		s.window.ended = EndTakenOver
	}
	start := s.output.start()
	s.window = &Window{shell: s, first: s.output.switches(), sent: start, drawn: start, replayUntil: s.output.end, partial: start > 0}
	s.tellLocked()
	return s.window
}

// write types into the shell.
func (s *shell) write(data []byte) error {
	s.typing.Lock()
	defer s.typing.Unlock()
	if s.hasEnded() {
		return ErrNoShell
	}
	_, err := s.Stdin().Write(data)
	if err != nil && s.hasEnded() {
		return ErrNoShell
	}
	if err != nil && !errors.Is(err, sandbox.ErrEarlierInputNotRead) {
		return err
	}
	if bytes.ContainsAny(data, "\r\n") {
		select {
		case s.entered <- struct{}{}:
		default:
		}
	}
	return err
}

func (s *shell) resize(ctx context.Context, size sandbox.TerminalSize) error {
	if s.hasEnded() {
		return nil // A window tells its size before it learns of the end.
	}
	select {
	case s.sizing <- struct{}{}:
		defer func() { <-s.sizing }()
	case <-ctx.Done():
		return ctx.Err()
	}
	s.mu.Lock()
	s.size = size
	s.mu.Unlock()
	if err := s.Resize(ctx, size); err != nil && !s.hasEnded() {
		return err
	}
	return nil
}

// redraw has a full-screen program draw everything again. A size that does not change
// would tell it nothing.
func (s *shell) redraw(ctx context.Context) {
	// The window tells its size at the same time. That one has to be the last.
	select {
	case s.sizing <- struct{}{}:
		defer func() { <-s.sizing }()
	case <-ctx.Done():
		return
	}
	s.mu.Lock()
	size := s.size
	s.mu.Unlock()
	if size.Rows < 2 || s.hasEnded() {
		return
	}
	smaller := size
	smaller.Rows--
	if s.Resize(ctx, smaller) == nil {
		_ = s.Resize(ctx, size)
	}
}

// maxFolderPath is the longest path that Linux takes.
const maxFolderPath = 4096

// isFolderPath looks at an answer that can come from an agent that is root in a VM. What no
// program can be started with would leave the terminal without a shell for good.
func isFolderPath(folder string) bool {
	return filepath.IsAbs(folder) && len(folder) < maxFolderPath && !strings.ContainsRune(folder, 0)
}

// followFolder calls moved with the shell's folder after each line that was typed.
func (s *shell) followFolder(moved func(folder string)) {
	timer := time.NewTimer(0)
	<-timer.C
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-s.Done():
			return
		case <-s.entered:
			timer.Reset(folderDelay)
		case <-timer.C:
			ctx, cancel := context.WithTimeout(s.ctx, folderTimeout)
			if folder, err := s.Folder(ctx); err == nil && isFolderPath(folder) {
				moved(folder)
			}
			cancel()
		}
	}
}

// Window is a window that shows a shell. Only one does at a time.
type Window struct {
	shell *shell
	// partial means that the beginning of the output is gone.
	partial     bool
	replayUntil int64

	// Only Next uses these two.
	first    []byte
	replayed bool

	// Guarded by the shell's mu.
	sent, drawn int64
	ended       EndReason
}

// Next returns what comes next, and waits for it. After an End there is nothing.
func (w *Window) Next(ctx context.Context) (Piece, error) {
	s := w.shell
	for {
		s.mu.Lock()
		piece, changed := w.takeLocked(), s.changed
		s.mu.Unlock()
		if piece != nil {
			return *piece, nil
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return Piece{}, ctx.Err()
		}
	}
}

func (w *Window) takeLocked() *Piece {
	s := w.shell
	switch {
	case w.ended != "":
		return &Piece{End: &End{Reason: w.ended}}
	case len(w.first) > 0:
		first := w.first
		w.first = nil
		return &Piece{Output: first, Position: w.sent}
	case !w.replayed && w.sent == w.replayUntil:
		w.replayed = true
		return &Piece{Replayed: true}
	case w.sent < s.output.end:
		limit := int64(maxPiece)
		if !w.replayed {
			limit = min(limit, w.replayUntil-w.sent)
		}
		output := s.output.from(w.sent, limit)
		w.sent += int64(len(output))
		return &Piece{Output: output, Position: w.sent}
	case s.end != nil:
		return &Piece{End: s.end}
	}
	return nil
}

// Close lets go of the shell, which goes on.
func (w *Window) Close() { w.shell.detach(w, EndTakenOver) }

// drawnUntil notes how much of the output is on the screen.
func (s *shell) drawnUntil(position int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if w := s.window; w != nil && position > w.drawn {
		w.drawn = min(position, w.sent)
		s.tellLocked()
	}
}
