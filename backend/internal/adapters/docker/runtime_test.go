package docker

import (
	"archive/tar"
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

var quiet = slog.New(slog.DiscardHandler)

func TestContainerOptions(t *testing.T) {
	ref := sandbox.Ref{Owner: "me", ID: "s1", Generation: 3}
	options := containerOptions(ref, sandbox.Spec{
		Image: "app:1", Dir: "/w", Env: []string{"A=b"}, User: sandbox.User{UID: 501, GID: 20}, MemoryMB: 512, CPUs: 2,
		Mounts: []sandbox.Mount{{Source: "/w", Target: "/w"}, {Source: "/g", Target: "/g", ReadOnly: true}, {Source: "v", Target: "/c", Volume: true}},
	})
	assert.Equal(t, "minke-s1-g3", options.Name)
	assert.Equal(t, ref, refOf(options.Config.Labels))
	assert.Equal(t, "501:20", options.Config.User)
	assert.Equal(t, []string{GuestCommand, "hold"}, options.Config.Entrypoint, "the image's own is ignored")
	host := options.HostConfig
	assert.False(t, host.Privileged)
	assert.Equal(t, []string{"ALL"}, []string(host.CapDrop))
	assert.Equal(t, []string{"no-new-privileges"}, host.SecurityOpt)
	assert.Empty(t, host.PortBindings)
	assert.Equal(t, int64(512<<20), host.Memory)
	assert.Equal(t, host.Memory, host.MemorySwap)
	assert.Equal(t, int64(2e9), host.NanoCPUs)
	assert.Equal(t, "none", host.LogConfig.Type)
	require.Len(t, host.Mounts, 3)
	assert.True(t, host.Mounts[1].ReadOnly)
	assert.Equal(t, mount.TypeVolume, host.Mounts[2].Type)
}

func TestDefaultHosts(t *testing.T) {
	is := func(value string) func(string) string { return func(string) string { return value } }
	hosts, err := DefaultHosts(is(""))
	require.NoError(t, err)
	assert.Len(t, hosts, 3)
	hosts, err = DefaultHosts(is("unix:///x.sock"))
	require.NoError(t, err)
	assert.Equal(t, []string{"unix:///x.sock"}, hosts)
	_, err = DefaultHosts(is("tcp://10.0.0.1:2375"))
	require.Error(t, err)
}

func TestNoDocker(t *testing.T) {
	tooLong := "unix:///" + strings.Repeat("a", 200)
	runtime := New("me", []string{"unix:///minke-test/none.sock", tooLong}, quiet)
	_, err := runtime.Probe(t.Context())
	require.ErrorIs(t, err, sandbox.ErrUnavailable)
	_, err = runtime.Inspect(t.Context(), sandbox.Ref{ID: "a"})
	require.ErrorIs(t, err, sandbox.ErrUnavailable)
}

// fakeDocker answers on a socket like a Docker with some containers.
type fakeDocker struct {
	host       string
	server     *http.Server
	containers atomic.Int32
}

func newFakeDocker(t *testing.T, folder, name string) *fakeDocker {
	t.Helper()
	d := &fakeDocker{host: "unix://" + filepath.Join(folder, name)}
	mux := http.NewServeMux()
	answer := func(value func() any) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(value())
		}
	}
	mux.HandleFunc("/_ping", func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("Api-Version", "1.44") })
	mux.HandleFunc("/{version}/info", answer(func() any { return map[string]string{"ID": name, "OSType": "linux"} }))
	mux.HandleFunc("/{version}/containers/json", answer(func() any { return make([]struct{}, d.containers.Load()) }))
	d.server = &http.Server{Handler: mux, ReadHeaderTimeout: time.Second}
	d.listen(t)
	return d
}

func (d *fakeDocker) listen(t *testing.T) {
	t.Helper()
	listener, err := new(net.ListenConfig).Listen(t.Context(), "unix", strings.TrimPrefix(d.host, "unix://"))
	require.NoError(t, err)
	server := &http.Server{Handler: d.server.Handler, ReadHeaderTimeout: time.Second}
	d.server = server
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })
}

func TestProbeGoesBackToTheDockerWithOurSandboxes(t *testing.T) {
	folder, err := os.MkdirTemp("", "docker") //nolint:usetesting // The path of a socket has to be short.
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(folder) })
	first, second := newFakeDocker(t, folder, "first"), newFakeDocker(t, folder, "second")
	runtime := New("me", []string{first.host, second.host}, quiet)
	requireInstance := func(want string) {
		t.Helper()
		info, err := runtime.Probe(t.Context())
		require.NoError(t, err)
		require.Equal(t, want, info.Instance)
	}
	requireInstance("first")
	second.containers.Store(1)
	requireInstance("second")
	require.NoError(t, second.server.Close()) // It restarts.
	requireInstance("first")
	second.listen(t)
	requireInstance("second")
	second.containers.Store(0)
	requireInstance("second")
}

func TestTranslated(t *testing.T) {
	require.ErrorIs(t, translated(t.Context(), io.ErrUnexpectedEOF), sandbox.ErrUnavailable)
	require.ErrorIs(t, translated(t.Context(), context.DeadlineExceeded), sandbox.ErrUnavailable, "our own limit")
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	err := translated(canceled, context.Canceled)
	require.ErrorIs(t, err, context.Canceled)
	require.NotErrorIs(t, err, sandbox.ErrUnavailable)
	require.NotErrorIs(t, translated(t.Context(), errors.New("no")), sandbox.ErrUnavailable)
}

// The rest needs a Docker, and an image with git and a shell that it already has.
type realDocker struct {
	*Runtime
	t     *testing.T
	image string
	owner string
}

func newRealDocker(t *testing.T) realDocker {
	t.Helper()
	image := os.Getenv("MINKE_TEST_DOCKER_IMAGE")
	if image == "" {
		t.Skip("set MINKE_TEST_DOCKER_IMAGE to an image with git")
	}
	hosts, err := DefaultHosts(os.Getenv)
	require.NoError(t, err)
	owner := "test-" + rand.Text()
	runtime := New(owner, hosts, quiet)
	_, err = runtime.Probe(t.Context())
	require.NoError(t, err)
	d := realDocker{runtime, t, image, owner}
	t.Cleanup(func() {
		ctx := context.WithoutCancel(t.Context())
		all, err := runtime.List(ctx, d.owner)
		assert.NoError(t, err)
		for _, facts := range all {
			assert.NoError(t, runtime.Remove(ctx, facts.Ref))
		}
	})
	return d
}

func (d realDocker) spec(mounts ...sandbox.Mount) sandbox.Spec {
	dir, err := filepath.EvalSymlinks(d.t.TempDir())
	require.NoError(d.t, err)
	return sandbox.Spec{
		Image: d.image, Dir: dir, Home: "/home/minke", Env: []string{"HOME=/home/minke", "FROM_SPEC=yes"},
		User: sandbox.User{UID: os.Getuid(), GID: os.Getgid()}, MemoryMB: 512, CPUs: 1,
		Mounts: append([]sandbox.Mount{{Source: dir, Target: dir}}, mounts...),
	}
}

func (d realDocker) start(spec sandbox.Spec) sandbox.Ref {
	ref := sandbox.Ref{Owner: d.owner, ID: "test" + strings.ToLower(rand.Text()), Generation: 1}
	require.NoError(d.t, d.Create(d.t.Context(), ref, spec))
	require.NoError(d.t, d.Start(d.t.Context(), ref))
	return ref
}

func (d realDocker) run(ref sandbox.Ref, script string) (output string, code int) {
	d.t.Helper()
	running, err := d.Exec(d.t.Context(), ref, "run", sandbox.Command{Args: []string{"/bin/sh", "-c", script + "\n"}})
	require.NoError(d.t, err)
	defer func() { _ = running.Close() }()
	go func() { _, _ = io.Copy(io.Discard, running.Stderr()) }()
	out, err := io.ReadAll(running.Stdout())
	require.NoError(d.t, err)
	code, err = running.Wait()
	require.NoError(d.t, err)
	return strings.TrimSpace(string(out)), code
}

func TestDockerLifecycle(t *testing.T) {
	d := newRealDocker(t)
	ref := d.start(d.spec())
	facts, err := d.Inspect(t.Context(), ref)
	require.NoError(t, err)
	assert.Equal(t, sandbox.StateRunning, facts.State)
	require.NoError(t, d.Start(t.Context(), ref), "it runs already")

	_, code := d.run(ref, "echo kept > ~/file")
	assert.Zero(t, code)
	begin := time.Now()
	require.NoError(t, d.Stop(t.Context(), ref, time.Second))
	assert.Less(t, time.Since(begin), 3*time.Second)
	stopped, err := d.Inspect(t.Context(), ref)
	require.NoError(t, err)
	assert.Equal(t, sandbox.StateStopped, stopped.State)
	assert.False(t, stopped.EndedAt.IsZero())
	_, err = d.Exec(t.Context(), ref, "p", sandbox.Command{Args: []string{"true"}})
	require.ErrorIs(t, err, sandbox.ErrNotRunning)
	require.NoError(t, d.KillProcesses(t.Context(), ref, "", 0))

	require.NoError(t, d.Start(t.Context(), ref))
	again, err := d.Inspect(t.Context(), ref)
	require.NoError(t, err)
	assert.NotEqual(t, facts.Boot, again.Boot)
	assert.Equal(t, facts.Layer, again.Layer)
	output, _ := d.run(ref, "cat ~/file")
	assert.Equal(t, "kept", output)

	// Another installation's container with the same name.
	foreign := ref
	foreign.Owner = "somebody else"
	_, err = d.Inspect(t.Context(), foreign)
	require.ErrorIs(t, err, sandbox.ErrNotFound)
	require.NoError(t, d.Remove(t.Context(), foreign))
	mine, err := d.List(t.Context(), d.owner)
	require.NoError(t, err)
	require.Len(t, mine, 1)
	assert.Equal(t, ref, mine[0].Ref)

	require.NoError(t, d.Remove(t.Context(), ref))
	require.NoError(t, d.Remove(t.Context(), ref))
	_, err = d.Inspect(t.Context(), ref)
	require.ErrorIs(t, err, sandbox.ErrNotFound)
}

// The engine relies on it when the user replaces the file with Claude's token.
func TestDockerMountsAReplacedFileAtTheNextStart(t *testing.T) {
	d := newRealDocker(t)
	folder, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	file := filepath.Join(folder, "token")
	require.NoError(t, os.WriteFile(file, []byte("old"), 0o600))
	ref := d.start(d.spec(sandbox.Mount{Source: file, Target: "/minke/token", ReadOnly: true}))
	output, _ := d.run(ref, "cat /minke/token")
	require.Equal(t, "old", output)
	require.NoError(t, os.WriteFile(file+".new", []byte("new"), 0o600))
	require.NoError(t, os.Rename(file+".new", file))
	require.NoError(t, d.Stop(t.Context(), ref, time.Second))
	require.NoError(t, d.Start(t.Context(), ref))
	output, _ = d.run(ref, "cat /minke/token")
	assert.Equal(t, "new", output)
}

func TestDockerConfinesPrograms(t *testing.T) {
	d := newRealDocker(t)
	readOnly := t.TempDir()
	volume := "minke-test-" + strings.ToLower(rand.Text())
	t.Cleanup(func() {
		// The containers go first, or it would be in use.
		ctx := context.WithoutCancel(t.Context())
		all, _ := d.List(ctx, d.owner)
		for _, facts := range all {
			_ = d.Remove(ctx, facts.Ref)
		}
		_, err := d.current.Load().VolumeRemove(ctx, volume, client.VolumeRemoveOptions{})
		assert.NoError(t, err)
	})
	spec := d.spec(
		sandbox.Mount{Source: readOnly, Target: "/minke/fixed", ReadOnly: true},
		sandbox.Mount{Source: volume, Target: "/home/minke/.cache/deep/app", Volume: true},
	)
	ref := d.start(spec)

	output, code := d.run(ref, `id -u; id -g; id -un; pwd; echo $HOME; echo made > file; echo x > ~/.cache/deep/app/x && echo x > ~/.cache/y && echo cached`)
	assert.Zero(t, code)
	assert.Equal(t, []string{
		fmt.Sprint(os.Getuid()), fmt.Sprint(os.Getgid()), "minke", spec.Dir, "/home/minke", "cached",
	}, strings.Split(output, "\n"))
	content, err := os.ReadFile(filepath.Join(spec.Dir, "file")) //nolint:gosec // The test's own.
	require.NoError(t, err)
	assert.Equal(t, "made\n", string(content))
	info, err := os.Stat(filepath.Join(spec.Dir, "file"))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o644), info.Mode(), "nobody else can write to it")

	for _, script := range []string{"echo x > /minke/fixed/x", "echo x > /etc/x", "mount -t tmpfs none /mnt"} {
		_, code = d.run(ref, script)
		assert.NotZero(t, code, script)
	}
	homeOfUser, err := os.UserHomeDir()
	require.NoError(t, err)
	_, code = d.run(ref, "test -e '"+filepath.Join(homeOfUser, ".ssh")+"' || test -e /var/run/docker.sock")
	assert.NotZero(t, code)
}

func TestDockerExec(t *testing.T) {
	d := newRealDocker(t)
	ref := d.start(d.spec())
	running, err := d.Exec(t.Context(), ref, "p", sandbox.Command{
		Args: []string{"/bin/sh", "-c", `read line; echo "out $line $FROM_SPEC $FROM_COMMAND"; echo err >&2; exit 3`}, Env: []string{"FROM_COMMAND=too"},
	})
	require.NoError(t, err)
	_, err = io.WriteString(running.Stdin(), "hello\n")
	require.NoError(t, err)
	// At once: which of the two comes first is not certain.
	errorOutput := make(chan string, 1)
	go func() {
		all, _ := io.ReadAll(running.Stderr())
		errorOutput <- string(all)
	}()
	output, err := io.ReadAll(running.Stdout())
	require.NoError(t, err)
	assert.Equal(t, "out hello yes too\n", string(output))
	assert.Equal(t, "err\n", <-errorOutput)
	code, err := running.Wait()
	require.NoError(t, err)
	assert.Equal(t, 3, code)
	require.NoError(t, running.Close())

	// The end of the input reaches it, and much output does not get stuck.
	running, err = d.Exec(t.Context(), ref, "p", sandbox.Command{Args: []string{"/bin/sh", "-c", "wc -c; head -c 3000000 /dev/zero"}})
	require.NoError(t, err)
	_, err = io.WriteString(running.Stdin(), "12345")
	require.NoError(t, err)
	require.NoError(t, running.Stdin().Close())
	go func() { _, _ = io.Copy(io.Discard, running.Stderr()) }()
	all, err := io.ReadAll(running.Stdout())
	require.NoError(t, err)
	assert.Greater(t, len(all), 3000000)
	code, err = running.Wait()
	require.NoError(t, err)
	assert.Zero(t, code)
	require.NoError(t, running.Close())

	running, err = d.Exec(t.Context(), ref, "p", sandbox.Command{Args: []string{"no-such-program"}})
	require.NoError(t, err)
	go func() { _, _ = io.Copy(io.Discard, running.Stdout()) }()
	message, err := io.ReadAll(running.Stderr())
	require.NoError(t, err)
	assert.Contains(t, string(message), "no program no-such-program in the image")
	code, err = running.Wait()
	require.NoError(t, err)
	assert.Equal(t, 127, code)
	require.NoError(t, running.Close())
}

func TestDockerKillsWhatAProgramStarted(t *testing.T) {
	d := newRealDocker(t)
	ref := d.start(d.spec())
	start := func(id sandbox.ProcessID, script string) sandbox.Stream {
		running, err := d.Exec(t.Context(), ref, id, sandbox.Command{Args: []string{"/bin/sh", "-c", script}})
		require.NoError(t, err)
		t.Cleanup(func() { _ = running.Close() })
		go func() { _, _ = io.Copy(io.Discard, running.Stderr()) }()
		_, err = bufio.NewReader(running.Stdout()).ReadString('\n')
		require.NoError(t, err)
		go func() { _, _ = io.Copy(io.Discard, running.Stdout()) }()
		return running
	}
	// One that ignores the request, one that left the session, and one without the mark.
	stubborn := start("a", `trap "" TERM; setsid sleep 7001 & env -i sleep 7002 & echo ready; while :; do sleep 0.1; done`)
	other := start("b", "sleep 7003 & echo ready; wait")
	count := func() string {
		output, _ := d.run(ref, `cat /proc/[0-9]*/cmdline 2>/dev/null | tr '\0' '\n' | grep '^700' | sort`)
		return output
	}
	assert.Equal(t, "7001\n7002\n7003", count())

	begin := time.Now()
	require.NoError(t, d.KillProcesses(t.Context(), ref, "a", 300*time.Millisecond))
	assert.Less(t, time.Since(begin), 3*time.Second)
	code, err := stubborn.Wait()
	require.NoError(t, err)
	assert.Equal(t, 137, code)
	assert.Equal(t, "7003", count())

	require.NoError(t, d.KillProcesses(t.Context(), ref, "", 300*time.Millisecond))
	_, err = other.Wait()
	require.NoError(t, err)
	assert.Empty(t, count())
	facts, err := d.Inspect(t.Context(), ref)
	require.NoError(t, err)
	assert.Equal(t, sandbox.StateRunning, facts.State, "the container goes on")
}

func TestDockerShell(t *testing.T) {
	d := newRealDocker(t)
	spec := d.spec()
	ref := d.start(spec)
	begin := func(id sandbox.ProcessID, folder string) (sandbox.Stream, *bufio.Reader) {
		running, err := d.Exec(t.Context(), ref, id, sandbox.Command{
			Dir: folder, Terminal: &sandbox.TerminalSize{Columns: 101, Rows: 31},
		})
		require.NoError(t, err)
		t.Cleanup(func() { _ = running.Close() })
		return running, bufio.NewReader(running.Stdout())
	}
	// The answer differs from what was typed, which the terminal shows too.
	ask := func(running sandbox.Stream, output *bufio.Reader, command string) string {
		_, err := io.WriteString(running.Stdin(), "echo \"<$((40+2))\" $("+command+") \">\"\n")
		require.NoError(t, err)
		timeout := time.AfterFunc(10*time.Second, func() { _ = running.Close() })
		defer timeout.Stop()
		for {
			line, err := output.ReadString('\n')
			require.NoError(t, err)
			if _, answer, found := strings.Cut(line, "<42 "); found {
				answer, _, _ = strings.Cut(answer, " >")
				return answer
			}
		}
	}
	first, output := begin("first", "")
	assert.Equal(t, "31 101", ask(first, output, "stty size"))
	require.NoError(t, first.Resize(t.Context(), sandbox.TerminalSize{Columns: 90, Rows: 20}))
	assert.Equal(t, "20 90", ask(first, output, "stty size"))
	imagePath, _ := d.run(ref, "echo $PATH")
	assert.Equal(t, imagePath, ask(first, output, "echo $PATH"))
	folder, err := first.Folder(t.Context())
	require.NoError(t, err)
	assert.Equal(t, spec.Dir, folder)
	_, err = io.WriteString(first.Stdin(), "mkdir '/tmp/é x'; cd '/tmp/é x'\n")
	require.NoError(t, err)
	assert.Equal(t, "/tmp/é x", ask(first, output, "pwd"))
	folder, err = first.Folder(t.Context())
	require.NoError(t, err)
	assert.Equal(t, "/tmp/é x", folder)

	second, secondOutput := begin("second", folder)
	assert.Equal(t, folder, ask(second, secondOutput, "pwd"))
	third, thirdOutput := begin("third", "/tmp/gone")
	assert.Equal(t, spec.Dir, ask(third, thirdOutput, "pwd"))

	// An idle shell and its job end without force.
	_, err = io.WriteString(first.Stdin(), "sleep 7005 &\n")
	require.NoError(t, err)
	ask(first, output, "true")
	const grace = 10 * time.Second
	started := time.Now()
	require.NoError(t, d.KillProcesses(t.Context(), ref, "first", grace))
	assert.Less(t, time.Since(started), grace/2)
	_, err = first.Wait()
	require.NoError(t, err)
	left, _ := d.run(ref, `cat /proc/[0-9]*/cmdline 2>/dev/null | tr '\0' '\n' | grep '^7005'`)
	assert.Empty(t, left)
	assert.Equal(t, folder, ask(second, secondOutput, "pwd"), "the others go on")

	_, err = io.WriteString(second.Stdin(), "exit 3\n")
	require.NoError(t, err)
	_, err = io.Copy(io.Discard, secondOutput)
	require.NoError(t, err)
	code, err := second.Wait()
	require.NoError(t, err)
	assert.Equal(t, 3, code)

	started = time.Now()
	require.NoError(t, d.Stop(t.Context(), ref, grace))
	assert.Less(t, time.Since(started), grace/2, "also when the container is stopped under a shell")
}

func TestDockerWaitDoesNotNeedTheOutputs(t *testing.T) {
	d := newRealDocker(t)
	ref := d.start(d.spec())
	running, err := d.Exec(t.Context(), ref, "p", sandbox.Command{Args: []string{"/bin/sh", "-c", "sleep 7004 & exit 4"}})
	require.NoError(t, err)
	defer func() { _ = running.Close() }()
	code, err := running.Wait()
	require.NoError(t, err)
	assert.Equal(t, 4, code)
}

func TestDockerWatch(t *testing.T) {
	d := newRealDocker(t)
	ref := d.start(d.spec())
	looks := make(chan string, 16)
	watchCtx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- d.Watch(watchCtx, func(id string) { looks <- id }) }()
	// Again and again: nothing says when Docker has begun to listen.
	require.Eventually(t, func() bool {
		assert.NoError(t, d.Stop(t.Context(), ref, 0))
		assert.NoError(t, d.Start(t.Context(), ref))
		for {
			select {
			case id := <-looks:
				if id == ref.ID {
					return true
				}
			default:
				return false
			}
		}
	}, 20*time.Second, 100*time.Millisecond)
	cancel()
	require.ErrorIs(t, <-done, context.Canceled)
}

func TestDockerHasNotTheImage(t *testing.T) {
	d := newRealDocker(t)
	spec := d.spec()
	// A name that no registry can have, so nothing is downloaded.
	spec.Image = "localhost:1/minke-none:1"
	err := d.Create(t.Context(), sandbox.Ref{Owner: d.owner, ID: "none", Generation: 1}, spec)
	require.ErrorContains(t, err, "localhost:1/minke-none:1")
	require.NotErrorIs(t, err, sandbox.ErrNotFound)
}

func TestGuestArchive(t *testing.T) {
	if _, err := guests.ReadFile("guest/minke-guest-arm64"); err != nil {
		_, err := guestArchive("arm64", home{})
		require.ErrorContains(t, err, "make guest")
		t.Skip("minke-guest is not built")
	}
	archive, err := guestArchive("arm64", home{"/home/minke", sandbox.User{UID: 501, GID: 20}})
	require.NoError(t, err)
	var names []string
	for reader := tar.NewReader(archive); ; {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		require.NoError(t, err)
		names = append(names, fmt.Sprintf("%s %d", header.Name, header.Uid))
	}
	assert.Equal(t, []string{"run/minke/ 0", "run/minke/minke-guest 0", "run/minke/shell.bashrc 0", "home/minke/ 501"}, names)
	_, err = guestArchive("riscv64", home{})
	require.Error(t, err)
}
