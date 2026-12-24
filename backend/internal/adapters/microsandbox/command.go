package microsandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

const (
	// callTimeout bounds each call of msb. A pull has none: it takes as long as the network
	// does.
	callTimeout = 30 * time.Second
	// cleanUpTimeout is for what a call that failed or was canceled has to take back. It is
	// part of the time in which Minke closes. Input that ends finishes the rest.
	cleanUpTimeout = 2 * time.Second
	// killedTimeout is how long the outputs of a program that was ended may stay open.
	killedTimeout = time.Second
	// maxPrinted is the most that is kept of what a command prints. An agent that is root in its
	// VM can decide what minke-guest prints.
	maxPrinted = 4 << 20
	maxMessage = 4 << 10
)

// command is msb with an environment of ours. It would pass on the user's to the VMs, and
// use the user's own microsandbox.
func (r *Runtime) command(args ...string) *exec.Cmd {
	c := exec.Command(r.program, args...) //nolint:gosec // The checked program.
	c.Env = append([]string{
		"HOME=" + r.home, "MSB_HOME=" + r.home, "PATH=/usr/bin:/bin:/usr/sbin:/sbin",
	}, r.extraEnv...)
	c.Dir = "/"
	// A Ctrl+C in the terminal that runs Minke is for Minke, which ends the VMs in order.
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.WaitDelay = killedTimeout
	return c
}

var errNoAnswer = fmt.Errorf("%w: microsandbox does not answer", sandbox.ErrUnavailable)

// commandError is an msb that said no, or a program in a VM that ended with a code.
type commandError struct {
	code    int
	message string
}

func (e *commandError) Error() string {
	if e.message == "" {
		return fmt.Sprintf("microsandbox ended with code %d", e.code)
	}
	return e.message
}

// call runs msb to its end, and returns what it printed.
func (r *Runtime) call(ctx context.Context, args ...string) ([]byte, error) {
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	printed, err := r.callFor(callCtx, args...)
	if err != nil && ctx.Err() == nil && callCtx.Err() != nil {
		return nil, errNoAnswer
	}
	return printed, err
}

// callFor is call for as long as ctx allows.
func (r *Runtime) callFor(ctx context.Context, args ...string) ([]byte, error) {
	return r.callWithInput(ctx, nil, args...)
}

func (r *Runtime) callWithInput(ctx context.Context, input io.Reader, args ...string) ([]byte, error) {
	c := r.command(args...)
	c.Stdin = input
	printed, message := &limitedBuffer{limit: maxPrinted}, &limitedBuffer{limit: maxMessage}
	c.Stdout, c.Stderr = printed, message
	if err := c.Start(); err != nil {
		return nil, fmt.Errorf("%w: %w", sandbox.ErrUnavailable, err)
	}
	stop := context.AfterFunc(ctx, func() { _ = c.Process.Kill() })
	err := c.Wait()
	stop()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return printed.Bytes(), translated(err, message.String())
}

// translated finds out what msb means. It says why in one line for people, and ends with the
// same code for everything.
func translated(err error, message string) error {
	var ended *exec.ExitError
	switch {
	case err == nil:
		return nil
	case !errors.As(err, &ended):
		return err
	}
	message = strings.TrimPrefix(strings.TrimSpace(message), "error: ")
	failed := &commandError{code: ended.ExitCode(), message: message}
	if strings.HasPrefix(message, "sandbox not found") {
		return fmt.Errorf("%w: %w", sandbox.ErrNotFound, failed)
	}
	return failed
}

// limitedBuffer keeps the start, and takes the rest without a word: an error would end the
// program that writes.
//
// The buffer is a field with a name, as embedded it would lend its ReadFrom, which knows no
// limit and which os/exec prefers to Write.
type limitedBuffer struct {
	kept  bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(data []byte) (int, error) {
	if room := b.limit - b.kept.Len(); room > 0 {
		b.kept.Write(data[:min(room, len(data))])
	}
	return len(data), nil
}

func (b *limitedBuffer) Bytes() []byte  { return b.kept.Bytes() }
func (b *limitedBuffer) String() string { return b.kept.String() }

// The states that msb reports, as far as they matter.
const (
	statusRunning  = "Running"
	statusStopped  = "Stopped"
	statusCreated  = "Created"
	statusStarting = "Starting"
	statusDraining = "Draining" // It has been asked to stop.
	statusPaused   = "Paused"
)

// isUp says whether programs may run in a VM with this status.
func isUp(status string) bool {
	return status == statusRunning || status == statusDraining || status == statusPaused
}

// listedVM is an entry of msb list, which does not have the labels.
type listedVM struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

func (r *Runtime) list(ctx context.Context, owner string) ([]listedVM, error) {
	printed, err := r.call(ctx, "list", "--format", "json", "--label", ownerLabel+"="+owner)
	if err != nil {
		return nil, err
	}
	var all []listedVM
	return all, readJSON(printed, &all)
}

// inspectedVM is what counts of msb inspect.
type inspectedVM struct {
	Name      string `json:"name"`
	Status    string `json:"status"`
	UpdatedAt string `json:"updated_at"`
	Config    struct {
		Labels map[string]string `json:"labels"`
		Env    []struct {
			Key   string `json:"key"`
			Value string `json:"value"`
		} `json:"env"`
		Mounts []struct {
			Guest string `json:"guest"`
			Type  string `json:"type"`
		} `json:"mounts"`
	} `json:"config"`
}

func (r *Runtime) inspect(ctx context.Context, name string) (inspectedVM, error) {
	printed, err := r.call(ctx, "inspect", "--format", "json", name)
	if err != nil {
		return inspectedVM{}, err
	}
	var found inspectedVM
	return found, readJSON(printed, &found)
}

func (r *Runtime) volumes(ctx context.Context) ([]string, error) {
	printed, err := r.call(ctx, "volume", "list", "--format", "json")
	if err != nil {
		return nil, err
	}
	var all []struct {
		Name string `json:"name"`
	}
	if err := readJSON(printed, &all); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(all))
	for _, volume := range all {
		names = append(names, volume.Name)
	}
	return names, nil
}

func readJSON(printed []byte, into any) error {
	if err := json.Unmarshal(printed, into); err != nil {
		return fmt.Errorf("microsandbox printed something else than expected: %w", err)
	}
	return nil
}

// force ends a VM at once.
func (r *Runtime) force(ctx context.Context, name string) error {
	_, err := r.call(ctx, "stop", "--quiet", "--force", name)
	return err
}
