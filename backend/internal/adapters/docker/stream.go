package docker

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/client"

	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

const (
	// lookInterval is for a program that has ended, while one that it started still holds
	// its outputs open.
	lookInterval = time.Second
	// lostTimeout is how long Docker may be away before the end of a program counts as
	// unknown.
	lostTimeout = 10 * time.Second
)

// stream is one program in a container. One goroutine takes its outputs apart; it ends
// with the connection, which Close ends at the latest.
type stream struct {
	api            *client.Client
	id             string
	connection     client.HijackedResponse
	stdout, stderr *io.PipeReader
	ended          chan struct{} // No more output comes.
	terminal       bool
	// askGuest has minke-guest find something out about the program. Nil without a terminal.
	askGuest func(ctx context.Context, question string) (string, error)
	close    sync.Once
}

func newStream(api *client.Client, id string, connection client.HijackedResponse) *stream {
	stdout, stdoutWriter := io.Pipe()
	stderr, stderrWriter := io.Pipe()
	s := &stream{api: api, id: id, connection: connection, stdout: stdout, stderr: stderr, ended: make(chan struct{})}
	go func() {
		_, err := stdcopy.StdCopy(stdoutWriter, stderrWriter, connection.Reader)
		close(s.ended)
		_ = stdoutWriter.CloseWithError(err) // A nil error reads as the end.
		_ = stderrWriter.CloseWithError(err)
	}()
	return s
}

func (s *stream) Stdout() io.Reader { return s.stdout }
func (s *stream) Stderr() io.Reader { return s.stderr }

func (s *stream) Stdin() io.WriteCloser {
	if s.terminal {
		return terminalInput{stdin{s.connection}}
	}
	return stdin{s.connection}
}

func (s *stream) Close() error {
	s.close.Do(func() {
		s.connection.Close()
		_ = s.stdout.Close()
		_ = s.stderr.Close()
	})
	return nil
}

type stdin struct{ connection client.HijackedResponse }

func (s stdin) Write(data []byte) (int, error) { return s.connection.Conn.Write(data) }
func (s stdin) Close() error                   { return s.connection.CloseWrite() }

// Wait implements sandbox.Stream.
func (s *stream) Wait() (int, error) { return s.wait(context.Background()) }

func (s *stream) wait(ctx context.Context) (int, error) {
	ended := s.ended
	interval := lookInterval
	var lostSince time.Time
	for {
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-ended:
			// The program closed its outputs, so the end is now or very near.
			ended, interval = nil, 20*time.Millisecond
		case <-time.After(interval):
			interval = min(interval*2, lookInterval)
		}
		lookCtx, cancel := context.WithTimeout(ctx, lostTimeout)
		found, err := s.api.ExecInspect(lookCtx, s.id, client.ExecInspectOptions{})
		cancel()
		switch {
		case errdefs.IsNotFound(err):
			return 0, errors.New("the container is gone, and with it how the program ended")
		case err != nil:
			if lostSince.IsZero() {
				lostSince = time.Now()
			}
			if err := translated(ctx, err); time.Since(lostSince) > lostTimeout || !errors.Is(err, sandbox.ErrUnavailable) {
				return 0, err
			}
		// One that has not started yet looks the same, but for its number.
		case !found.Running && (found.PID != 0 || found.ExitCode != 0):
			return found.ExitCode, nil
		case ended == nil && !found.Running: // Its outputs have ended, but it never began.
			if lostSince.IsZero() {
				lostSince = time.Now()
			} else if time.Since(lostSince) > lostTimeout {
				return 0, errors.New("docker did not start the program")
			}
		default:
			lostSince = time.Time{}
		}
	}
}
