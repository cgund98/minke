package microsandbox

import (
	"context"
	"fmt"

	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

// sizeText is how minke-guest reads a size.
func sizeText(size sandbox.TerminalSize) string { return fmt.Sprintf("%dx%d", size.Columns, size.Rows) }

// terminalInput has no end: that is a key, which a program may take for something else.
type terminalInput struct{ stream *stream }

func (terminalInput) Close() error { return nil }

// Write also says when something that was typed before was not read. Only the VM knows, and
// tells it later. This input is on its way all the same.
func (i terminalInput) Write(data []byte) (int, error) {
	n, err := i.stream.stdin.Write(data)
	if err == nil && i.stream.inputNotRead.Swap(false) {
		err = sandbox.ErrEarlierInputNotRead
	}
	return n, err
}

// Resize implements sandbox.Stream.
func (s *stream) Resize(ctx context.Context, size sandbox.TerminalSize) error {
	if !s.terminal {
		return sandbox.ErrNoTerminal
	}
	_, err := s.askGuest(ctx, "resize", sizeText(size))
	return err
}

// Folder implements sandbox.Stream.
func (s *stream) Folder(ctx context.Context) (string, error) {
	return s.askGuest(ctx, "folder")
}

// RunsCommand implements sandbox.Stream.
func (s *stream) RunsCommand(ctx context.Context) (bool, error) {
	if !s.terminal {
		return false, sandbox.ErrNoTerminal
	}
	answer, err := s.askGuest(ctx, "runs-command")
	return answer == "true", err
}
