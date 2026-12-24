// Package docker runs each session in a container of the Docker on this computer. A
// container sees the session's worktree and what the Spec mounts, and nothing else of
// the user's files.
package docker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/events"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/client"

	"github.com/cgund98/minke/backend/internal/adapters/guest"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

const (
	// The labels say whose a container is. A name alone proves nothing.
	ownerLabel      = "dev.minke.owner"
	idLabel         = "dev.minke.id"
	generationLabel = "dev.minke.generation"

	// processLimit stops a fork bomb, and no build.
	processLimit = 2048
	// forceTimeout is how long minke-guest tries force once the grace is over.
	forceTimeout = 5 * time.Second
)

// Runtime implements sandbox.Runtime. It keeps no state but the connection: everything
// about a sandbox is in Docker.
type Runtime struct {
	owner   string
	clients []*client.Client
	current atomic.Pointer[client.Client]
	logger  *slog.Logger
}

var _ sandbox.Runtime = (*Runtime)(nil)

// New returns a Runtime for the first of the hosts that answers, or better the one that
// has sandboxes of this owner. It does not connect. A
// host that makes no sense is left out: only the projects that use Docker need one.
func New(owner string, hosts []string, logger *slog.Logger) *Runtime {
	r := &Runtime{owner: owner, logger: logger}
	for _, host := range hosts {
		c, err := client.New(client.WithHost(host))
		if err != nil {
			logger.Warn("cannot use this address of Docker", "host", host, "error", err)
			continue
		}
		r.clients = append(r.clients, c)
	}
	return r
}

func nameOf(ref sandbox.Ref) string { return fmt.Sprintf("minke-%s-g%d", ref.ID, ref.Generation) }

// find returns a container of ours. One that has its name and another owner is another
// installation's, and is not there as far as the caller is concerned.
func (r *Runtime) find(ctx context.Context, ref sandbox.Ref) (*client.Client, container.InspectResponse, error) {
	api, err := r.api()
	if err != nil {
		return nil, container.InspectResponse{}, err
	}
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	found, err := api.ContainerInspect(callCtx, nameOf(ref), client.ContainerInspectOptions{})
	if err != nil {
		return nil, container.InspectResponse{}, translated(ctx, err)
	}
	if found.Container.Config == nil || found.Container.State == nil || refOf(found.Container.Config.Labels) != ref {
		return nil, container.InspectResponse{}, fmt.Errorf("%w: the container %s is not ours", sandbox.ErrNotFound, nameOf(ref))
	}
	return api, found.Container, nil
}

func refOf(labels map[string]string) sandbox.Ref {
	generation, _ := strconv.Atoi(labels[generationLabel])
	return sandbox.Ref{Owner: labels[ownerLabel], ID: labels[idLabel], Generation: generation}
}

// Create implements sandbox.Runtime. It pulls the image if this computer lacks it.
func (r *Runtime) Create(ctx context.Context, ref sandbox.Ref, spec sandbox.Spec) error {
	if err := r.Remove(ctx, ref); err != nil {
		return err
	}
	api, err := r.api()
	if err != nil {
		return err
	}
	if err := r.ensureImage(ctx, api, spec.Image); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	_, err = api.ContainerCreate(ctx, containerOptions(ref, spec))
	return translated(ctx, err)
}

func (r *Runtime) ensureImage(ctx context.Context, api *client.Client, image string) error {
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	_, err := api.ImageInspect(callCtx, image)
	if !errdefs.IsNotFound(err) {
		return translated(ctx, err)
	}
	r.logger.Info("pulling an image", "image", image)
	pull, err := api.ImagePull(ctx, image, client.ImagePullOptions{})
	if err == nil {
		err = pull.Wait(ctx)
	}
	if err = translated(ctx, err); err == nil || errors.Is(err, sandbox.ErrUnavailable) || ctx.Err() != nil {
		return err
	}
	// Not wrapped: to the caller, "not found" would mean the sandbox.
	return fmt.Errorf("this computer does not have the image %s, and Docker could not pull it. "+
		"If it is private, pull it yourself: Minke has no login for registries. Docker says: %v", image, err) //nolint:errorlint // As above.
}

func containerOptions(ref sandbox.Ref, spec sandbox.Spec) client.ContainerCreateOptions {
	labels := map[string]string{
		ownerLabel: ref.Owner, idLabel: ref.ID, generationLabel: strconv.Itoa(ref.Generation),
	}
	processes := int64(processLimit)
	memory := int64(spec.MemoryMB) << 20
	host := &container.HostConfig{
		// Only the change of owner is left, for minke-guest prepare.
		CapDrop: []string{"ALL"}, CapAdd: []string{"CHOWN"}, SecurityOpt: []string{"no-new-privileges"},
		Resources: container.Resources{
			Memory: memory, MemorySwap: memory, // The same: no swap on top.
			NanoCPUs: int64(spec.CPUs) * 1e9, PidsLimit: &processes,
		},
		RestartPolicy: container.RestartPolicy{Name: container.RestartPolicyDisabled}, // Minke decides.
		// The first process prints nothing, and the agent's output is not for a log.
		LogConfig: container.LogConfig{Type: "none"},
	}
	for _, m := range spec.Mounts {
		mounted := mount.Mount{Type: mount.TypeBind, Source: m.Source, Target: m.Target, ReadOnly: m.ReadOnly}
		if m.Volume {
			mounted.Type = mount.TypeVolume
			// For the day somebody wants to clean up. Its owner is the user.
			mounted.VolumeOptions = &mount.VolumeOptions{Labels: map[string]string{ownerLabel: ref.Owner}}
		}
		host.Mounts = append(host.Mounts, mounted)
	}
	return client.ContainerCreateOptions{
		Name: nameOf(ref), HostConfig: host,
		Config: &container.Config{
			Image: spec.Image, Labels: labels, Env: spec.Env, WorkingDir: spec.Dir,
			User:       fmt.Sprintf("%d:%d", spec.User.UID, spec.User.GID),
			Entrypoint: []string{guest.Command, "hold"}, Cmd: []string{},
			Healthcheck: &container.HealthConfig{Test: []string{"NONE"}},
		},
	}
}

// Start implements sandbox.Runtime.
func (r *Runtime) Start(ctx context.Context, ref sandbox.Ref) error {
	api, found, err := r.find(ctx, ref)
	if err != nil {
		return err
	}
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	if found.State.Paused { // By somebody else. Nothing could be copied in or run.
		if _, err := api.ContainerUnpause(callCtx, found.ID, client.ContainerUnpauseOptions{}); err != nil {
			return translated(ctx, err)
		}
		return r.prepare(ctx, ref, found)
	}
	if !found.State.Running {
		image, err := api.ImageInspect(callCtx, found.Image)
		if err != nil {
			return imageGone(translated(ctx, err))
		}
		user, err := userOf(found)
		if err != nil {
			return err
		}
		archive, err := guestArchive(image.Architecture, home{folder: homeOf(found), user: user})
		if err != nil {
			return err
		}
		if _, err := api.CopyToContainer(callCtx, found.ID, client.CopyToContainerOptions{
			DestinationPath: "/", Content: archive, CopyUIDGID: true,
		}); err != nil {
			return translated(ctx, err)
		}
		if _, err := api.ContainerStart(callCtx, found.ID, client.ContainerStartOptions{}); err != nil {
			return translated(ctx, err)
		}
	}
	return r.prepare(ctx, ref, found)
}

// imageGone keeps the image's "not found" from looking like the sandbox's.
func imageGone(err error) error {
	if errors.Is(err, sandbox.ErrNotFound) {
		return errors.New("the image of this sandbox was deleted. Rebuild the sandbox")
	}
	return err
}

func userOf(found container.InspectResponse) (sandbox.User, error) {
	var user sandbox.User
	if _, err := fmt.Sscanf(found.Config.User, "%d:%d", &user.UID, &user.GID); err != nil {
		return user, fmt.Errorf("the container's user %q: %w", found.Config.User, err)
	}
	return user, nil
}

func homeOf(found container.InspectResponse) string {
	home := ""
	for _, variable := range found.Config.Env {
		if value, ok := strings.CutPrefix(variable, "HOME="); ok {
			home = value
		}
	}
	return home
}

func (r *Runtime) prepare(ctx context.Context, ref sandbox.Ref, found container.InspectResponse) error {
	user, err := userOf(found)
	if err != nil {
		return err
	}
	home := homeOf(found)
	args := []string{guest.Command, "prepare", strconv.Itoa(user.UID), strconv.Itoa(user.GID), home}
	for _, m := range found.HostConfig.Mounts {
		if m.Type == mount.TypeVolume && strings.HasPrefix(m.Target, home+"/") {
			args = append(args, m.Target)
		}
	}
	if _, err := r.runGuest(ctx, ref, "0:0", args, callTimeout); err != nil {
		return fmt.Errorf("prepare the container: %w", err)
	}
	return nil
}

// runGuest runs minke-guest to its end, and returns what it printed.
func (r *Runtime) runGuest(ctx context.Context, ref sandbox.Ref, user string, args []string, timeout time.Duration) (string, error) {
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	running, err := r.exec(callCtx, ref, client.ExecCreateOptions{User: user, WorkingDir: "/", Cmd: args})
	if err != nil {
		return "", err
	}
	defer running.Close() //nolint:errcheck // Its end is known by then.
	stop := context.AfterFunc(callCtx, func() { _ = running.Close() })
	defer stop()
	printed := make(chan string, 1)
	go func() {
		start, _ := io.ReadAll(io.LimitReader(running.stdout, 64<<10))
		printed <- string(start)
		_, _ = io.Copy(io.Discard, running.stdout)
	}()
	message, _ := io.ReadAll(io.LimitReader(running.stderr, 4096))
	go func() { _, _ = io.Copy(io.Discard, running.stderr) }()
	code, err := running.wait(callCtx)
	switch {
	case err != nil:
		return "", translated(ctx, err)
	case code != 0:
		return "", fmt.Errorf("minke-guest ended with code %d: %s", code, strings.TrimSpace(string(message)))
	}
	return <-printed, nil
}

// Stop implements sandbox.Runtime.
func (r *Runtime) Stop(ctx context.Context, ref sandbox.Ref, grace time.Duration) error {
	api, found, err := r.find(ctx, ref)
	if err != nil || !found.State.Running {
		return err
	}
	seconds := int(math.Ceil(grace.Seconds()))
	callCtx, cancel := context.WithTimeout(ctx, grace+callTimeout)
	defer cancel()
	_, err = api.ContainerStop(callCtx, found.ID, client.ContainerStopOptions{Timeout: &seconds})
	return translated(ctx, err)
}

// Remove implements sandbox.Runtime. Volumes stay: they belong to the user.
func (r *Runtime) Remove(ctx context.Context, ref sandbox.Ref) error {
	api, found, err := r.find(ctx, ref)
	if errors.Is(err, sandbox.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	_, err = api.ContainerRemove(callCtx, found.ID, client.ContainerRemoveOptions{Force: true})
	if errdefs.IsNotFound(err) {
		return nil
	}
	return translated(ctx, err)
}

// Inspect implements sandbox.Runtime.
func (r *Runtime) Inspect(ctx context.Context, ref sandbox.Ref) (sandbox.Facts, error) {
	_, found, err := r.find(ctx, ref)
	if err != nil {
		return sandbox.Facts{}, err
	}
	facts := sandbox.Facts{
		Ref: ref, State: stateOf(found.State.Status), Boot: found.State.StartedAt, Layer: found.ID, Name: nameOf(ref),
		OutOfMemory: found.State.OOMKilled && !found.State.Running,
	}
	// Docker writes the year 1 for "never".
	if at, err := time.Parse(time.RFC3339Nano, found.State.StartedAt); err == nil && at.Year() > 1 {
		facts.StartedAt = at
	}
	if at, err := time.Parse(time.RFC3339Nano, found.State.FinishedAt); err == nil && at.Year() > 1 && !found.State.Running {
		facts.EndedAt = at
	}
	return facts, nil
}

func stateOf(status container.ContainerState) sandbox.State {
	switch status {
	case container.StateRunning:
		return sandbox.StateRunning
	case container.StateRemoving, container.StateDead:
		return sandbox.StatePartial
	default: // A paused one too: it takes a start to go on.
		return sandbox.StateStopped
	}
}

// List implements sandbox.Runtime.
func (r *Runtime) List(ctx context.Context, owner string) ([]sandbox.Facts, error) {
	api, err := r.api()
	if err != nil {
		return nil, err
	}
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	listed, err := listContainers(callCtx, api, owner)
	if err != nil {
		return nil, translated(ctx, err)
	}
	var all []sandbox.Facts
	for _, found := range listed.Items {
		all = append(all, sandbox.Facts{Ref: refOf(found.Labels), State: stateOf(found.State), Layer: found.ID})
	}
	return all, nil
}

func listContainers(ctx context.Context, api *client.Client, owner string) (client.ContainerListResult, error) {
	return api.ContainerList(ctx, client.ContainerListOptions{
		All: true, Filters: make(client.Filters).Add("label", ownerLabel+"="+owner),
	})
}

// Watch implements sandbox.Runtime. Programs that start and end are left out: there are
// very many.
func (r *Runtime) Watch(ctx context.Context, look func(id string)) error {
	api, err := r.api()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	filters := make(client.Filters).Add("type", string(events.ContainerEventType)).Add("label", idLabel)
	for _, action := range []events.Action{
		events.ActionStart, events.ActionDie, events.ActionDestroy, events.ActionPause, events.ActionUnPause,
	} {
		filters.Add("event", string(action))
	}
	watched := api.Events(ctx, client.EventsListOptions{Filters: filters})
	for {
		select {
		case message := <-watched.Messages:
			look(message.Actor.Attributes[idLabel])
		case err := <-watched.Err:
			return translated(ctx, err)
		}
	}
}

// Exec implements sandbox.Runtime.
func (r *Runtime) Exec(ctx context.Context, ref sandbox.Ref, id sandbox.ProcessID, command sandbox.Command) (sandbox.Stream, error) {
	options := client.ExecCreateOptions{
		WorkingDir: command.Dir, Cmd: append([]string{guest.Command, "run"}, command.Args...), Env: append(command.Env[:len(command.Env):len(command.Env)], guest.ProcessVariable+"="+string(id)),
	}
	if size := command.Terminal; size != nil {
		options.TTY, options.ConsoleSize = true, client.ConsoleSize{Height: uint(size.Rows), Width: uint(size.Columns)}
	}
	if len(command.Args) == 0 {
		if command.Terminal == nil {
			return nil, errors.New("docker: no program to run")
		}
		// Docker refuses a folder that is gone. minke-guest looks for itself.
		options.WorkingDir, options.Cmd = "", []string{guest.Command, "shell", command.Dir}
	}
	running, err := r.exec(ctx, ref, options)
	if err != nil {
		return nil, err // Not running, which would make an interface that is not nil.
	}
	running.askGuest = func(ctx context.Context, question string) (string, error) {
		return r.runGuest(ctx, ref, "", []string{guest.Command, question, string(id)}, callTimeout)
	}
	return running, nil
}

func (r *Runtime) exec(ctx context.Context, ref sandbox.Ref, options client.ExecCreateOptions) (*stream, error) {
	api, found, err := r.find(ctx, ref)
	if err != nil {
		return nil, err
	}
	if !found.State.Running || found.State.Paused {
		return nil, sandbox.ErrNotRunning
	}
	options.AttachStdin, options.AttachStdout, options.AttachStderr = true, true, true
	created, err := api.ExecCreate(ctx, found.ID, options)
	if err == nil {
		var attached client.ExecAttachResult
		if attached, err = api.ExecAttach(ctx, created.ID, client.ExecAttachOptions{TTY: options.TTY, ConsoleSize: options.ConsoleSize}); err == nil {
			if options.TTY {
				return newTerminalStream(api, created.ID, attached.HijackedResponse), nil
			}
			return newStream(api, created.ID, attached.HijackedResponse), nil
		}
	}
	if errdefs.IsConflict(err) { // It has ended in the meantime.
		return nil, fmt.Errorf("%w: %w", sandbox.ErrNotRunning, err)
	}
	return nil, translated(ctx, err)
}

// KillProcesses implements sandbox.Runtime. Docker has no way to end a program that it
// started in a container, so minke-guest does it from the inside.
func (r *Runtime) KillProcesses(ctx context.Context, ref sandbox.Ref, id sandbox.ProcessID, grace time.Duration) error {
	_, err := r.runGuest(ctx, ref, "", []string{guest.Command, "kill", string(id), grace.String()}, grace+forceTimeout+callTimeout)
	if err == nil || errors.Is(err, sandbox.ErrNotRunning) || errors.Is(err, sandbox.ErrNotFound) {
		return nil // Nothing runs where nothing can.
	}
	// The container may be ending under it, and that is an end for all. Docker notes the
	// end of the container a little after that of its programs.
	for range 20 {
		_, found, lookErr := r.find(ctx, ref)
		if errors.Is(lookErr, sandbox.ErrNotFound) || (lookErr == nil && !found.State.Running) {
			return nil
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(50 * time.Millisecond):
		}
	}
	return err
}

// RemoveVolumes implements sandbox.Runtime. All volumes here are for a whole project.
func (r *Runtime) RemoveVolumes(context.Context, string, string) error { return nil }
