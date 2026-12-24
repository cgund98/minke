package docker

import (
	"context"
	"io"

	"github.com/moby/moby/client"

	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

// newTerminalStream is newStream for a program with a terminal. Docker then sends one
// output, without frames around its pieces.
func newTerminalStream(api *client.Client, id string, connection client.HijackedResponse) *stream {
	stdout, stdoutWriter := io.Pipe()
	stderr, stderrWriter := io.Pipe()
	_ = stderrWriter.Close()
	s := &stream{
		api: api, id: id, connection: connection, stdout: stdout, stderr: stderr, terminal: true, ended: make(chan struct{}),
	}
	go func() {
		_, err := io.Copy(stdoutWriter, connection.Reader)
		close(s.ended)
		_ = stdoutWriter.CloseWithError(err)
	}()
	return s
}

// terminalInput has no end: that is a key, which a program may take for something else.
type terminalInput struct{ stdin }

func (terminalInput) Close() error { return nil }

// Resize implements sandbox.Stream.
func (s *stream) Resize(ctx context.Context, size sandbox.TerminalSize) error {
	if !s.terminal {
		return sandbox.ErrNoTerminal
	}
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	_, err := s.api.ExecResize(callCtx, s.id, client.ExecResizeOptions{Height: uint(size.Rows), Width: uint(size.Columns)})
	return translated(ctx, err)
}

// Folder implements sandbox.Stream.
func (s *stream) Folder(ctx context.Context) (string, error) {
	if s.askGuest == nil {
		return "", sandbox.ErrNoTerminal
	}
	return s.askGuest(ctx, "folder")
}

// RunsCommand implements sandbox.Stream.
func (s *stream) RunsCommand(ctx context.Context) (bool, error) {
	if s.askGuest == nil {
		return false, sandbox.ErrNoTerminal
	}
	answer, err := s.askGuest(ctx, "runs-command")
	return answer == "true", err
}
