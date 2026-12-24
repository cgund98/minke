package docker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/client"

	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

const (
	// callTimeout bounds each question to Docker. A pull has none: it takes as long as
	// the network does.
	callTimeout = 30 * time.Second
	// probeTimeout is short: while Docker starts, its socket may accept and say nothing.
	probeTimeout = 3 * time.Second
)

// DefaultHosts are where Docker may answer. An app that was not started from a shell
// does not see DOCKER_HOST, so the usual places count too. Only sockets work: a Docker
// on another computer cannot mount a worktree.
func DefaultHosts(getenv func(string) string) ([]string, error) {
	if host := getenv("DOCKER_HOST"); host != "" {
		if !strings.HasPrefix(host, "unix://") {
			return nil, errors.New("DOCKER_HOST has to be a unix:// socket: a Docker elsewhere cannot see your files")
		}
		return []string{host}, nil
	}
	folder, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	return []string{
		"unix:///var/run/docker.sock",
		"unix://" + filepath.Join(folder, ".orbstack/run/docker.sock"),
		"unix://" + filepath.Join(folder, ".docker/run/docker.sock"),
	}, nil
}

// Probe looks for a Docker that answers. Of several it takes the one that has sandboxes
// of ours, or else stays with the one it had: another may only have been the first to
// answer while that one was restarting.
func (r *Runtime) Probe(ctx context.Context) (sandbox.Info, error) {
	candidates := r.clients
	if current := r.current.Load(); current != nil {
		candidates = append([]*client.Client{current}, candidates...)
	}
	errs := []error{errors.New("no Docker answers on this computer")}
	var first *client.Client
	var info sandbox.Info
	for _, candidate := range candidates {
		if candidate == first {
			continue
		}
		found, hasOurs, err := r.ask(ctx, candidate)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if first == nil || hasOurs {
			first, info = candidate, found
		}
		if hasOurs {
			break
		}
	}
	if first == nil {
		return sandbox.Info{}, fmt.Errorf("%w: %w", sandbox.ErrUnavailable, errors.Join(errs...))
	}
	r.current.Store(first)
	return info, nil
}

// ask finds out who answers, and whether there are sandboxes of ours.
func (r *Runtime) ask(ctx context.Context, candidate *client.Client) (info sandbox.Info, hasOurs bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	found, err := candidate.Info(ctx, client.InfoOptions{})
	if err != nil {
		return info, false, err
	}
	if found.Info.OSType != "linux" {
		return info, false, fmt.Errorf("docker runs %s containers", found.Info.OSType)
	}
	info = sandbox.Info{Name: "Docker", Instance: found.Info.ID}
	if len(r.clients) < 2 {
		return info, false, nil // There is no choice.
	}
	listed, err := listContainers(ctx, candidate, r.owner)
	return info, len(listed.Items) > 0, err
}

// api returns the Docker that Probe found.
func (r *Runtime) api() (*client.Client, error) {
	if current := r.current.Load(); current != nil {
		return current, nil
	}
	return nil, sandbox.ErrUnavailable
}

// translated tells apart Docker's "no" from no answer at all. ctx is the caller's: its
// end is not Docker's fault.
func translated(ctx context.Context, err error) error {
	var network net.Error
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return errors.Join(ctx.Err(), err)
	case errdefs.IsNotFound(err):
		return fmt.Errorf("%w: %w", sandbox.ErrNotFound, err)
	case client.IsErrConnectionFailed(err), errdefs.IsUnavailable(err), errors.As(err, &network),
		errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("%w: %w", sandbox.ErrUnavailable, err)
	}
	return err
}
