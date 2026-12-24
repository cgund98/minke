package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/cgund98/minke/backend/internal/adapters/guest"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

// Sample implements sandbox.Runtime.
func (r *Runtime) Sample(ctx context.Context, ref sandbox.Ref) (sandbox.Sample, error) {
	api, found, err := r.find(ctx, ref)
	if err != nil {
		return sandbox.Sample{}, err
	}
	if !found.State.Running || found.State.Paused {
		return sandbox.Sample{}, sandbox.ErrNotRunning
	}
	used, err := memoryUsed(ctx, api, found.ID)
	if err != nil {
		return sandbox.Sample{}, translated(ctx, err)
	}
	printed, err := r.runGuest(ctx, ref, "", []string{guest.Command, "ports"}, callTimeout)
	if err != nil {
		return sandbox.Sample{}, err
	}
	sample := sandbox.Sample{MemoryUsed: used}
	for _, line := range strings.Fields(printed) {
		port, err := strconv.Atoi(line)
		if err != nil {
			return sandbox.Sample{}, fmt.Errorf("minke-guest printed %q for a port", line)
		}
		sample.Listening = append(sample.Listening, port)
	}
	return sample, nil
}

// memoryUsed leaves out files that the kernel keeps in memory and can drop, as docker
// stats does. Otherwise reading many files would look like a lot of memory.
func memoryUsed(ctx context.Context, api *client.Client, id string) (int64, error) {
	stats, err := api.ContainerStats(ctx, id, client.ContainerStatsOptions{})
	if err != nil {
		return 0, err
	}
	defer stats.Body.Close() //nolint:errcheck // It was read.
	var found container.StatsResponse
	if err := json.NewDecoder(stats.Body).Decode(&found); err != nil {
		return 0, err
	}
	used := found.MemoryStats.Usage
	for _, name := range []string{"inactive_file", "total_inactive_file"} { // cgroup 2, and 1.
		if files, ok := found.MemoryStats.Stats[name]; ok && files < used {
			return int64(used - files), nil //nolint:gosec // Far below the limit.
		}
	}
	return int64(used), nil //nolint:gosec // As above.
}

// Dial implements sandbox.Runtime. A published port would have to be known when the
// container is made, and does not reach a server that listens on localhost only.
func (r *Runtime) Dial(ctx context.Context, ref sandbox.Ref, port int) (sandbox.Connection, error) {
	running, err := r.exec(ctx, ref, client.ExecCreateOptions{
		WorkingDir: "/", Cmd: []string{guest.Command, "dial", strconv.Itoa(port)},
	})
	if err != nil {
		return nil, err
	}
	go func() { _, _ = io.Copy(io.Discard, running.stderr) }() // Until Close.
	return connection{running}, nil
}

// connection is the input and output of minke-guest dial.
type connection struct{ stream *stream }

func (c connection) Read(data []byte) (int, error) {
	n, err := c.stream.stdout.Read(data)
	if errors.Is(err, io.ErrClosedPipe) {
		err = io.EOF
	}
	return n, err
}

func (c connection) Write(data []byte) (int, error) { return c.stream.Stdin().Write(data) }
func (c connection) CloseWrite() error              { return c.stream.Stdin().Close() }
func (c connection) Close() error                   { return c.stream.Close() }
