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

	"github.com/cgund98/minke/backend/internal/adapters/guest"
	"github.com/cgund98/minke/backend/internal/adapters/runtimecontract"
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
	assert.Equal(t, []string{guest.Command, "hold"}, options.Config.Entrypoint, "the image's own is ignored")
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
func newRealDocker(t *testing.T) (*Runtime, runtimecontract.Adapter) {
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
	return runtime, runtimecontract.Adapter{
		Runtime: runtime, Owner: owner, Image: image,
		RemoveVolume: func(ctx context.Context, name string) error {
			_, err := runtime.current.Load().VolumeRemove(ctx, name, client.VolumeRemoveOptions{})
			return err
		},
	}
}

func TestDockerKeepsTheContract(t *testing.T) {
	runtimecontract.Run(t, func(t *testing.T) runtimecontract.Adapter {
		t.Helper()
		_, adapter := newRealDocker(t)
		return adapter
	})
}

func TestDockerIsOutOfReachInside(t *testing.T) {
	_, adapter := newRealDocker(t)
	s := runtimecontract.New(t, adapter)
	_, code := s.Shell(s.StartNew(s.Spec()), "test -e /var/run/docker.sock")
	assert.NotZero(t, code)
}

// A VM has processes of other users that nobody can end from inside a program. The helper
// is the same one, so a container shows what it does with them.
func TestDockerKillLeavesOtherUsersAlone(t *testing.T) {
	runtime, adapter := newRealDocker(t)
	s := runtimecontract.New(t, adapter)
	ref := s.StartNew(s.Spec())
	others, err := runtime.exec(t.Context(), ref, client.ExecCreateOptions{User: "0:0", Cmd: []string{"/bin/sh", "-c", "echo ready; exec sleep 7005"}})
	require.NoError(t, err)
	defer others.Close() //nolint:errcheck // The container goes.
	go func() { _, _ = io.Copy(io.Discard, others.Stderr()) }()
	_, err = bufio.NewReader(others.Stdout()).ReadString('\n')
	require.NoError(t, err)

	require.NoError(t, s.KillProcesses(t.Context(), ref, "", 100*time.Millisecond))
	output, _ := s.Shell(ref, `cat /proc/[0-9]*/cmdline | tr '\0' '\n' | grep '^700'`)
	assert.Equal(t, "7005", output)
}

// What only a VM uses, on a real Linux.
func TestDockerRunsTheHelpersCommandsForVMs(t *testing.T) {
	runtime, adapter := newRealDocker(t)
	s := runtimecontract.New(t, adapter)
	ref := s.StartNew(s.Spec())
	output, code := s.Shell(ref, guest.Command+" sample")
	assert.Zero(t, code)
	assert.Regexp(t, `^\d+$`, output, "the memory, and no ports")

	boot, _ := s.Shell(ref, "cat /proc/sys/kernel/random/boot_id")
	output, code = s.Shell(ref, "MINKE_BOOT="+boot+" "+guest.Command+` run /bin/sh -c 'echo "ran in $MINKE_BOOT."'`)
	assert.Zero(t, code)
	assert.Equal(t, "ran in .", output, "the program does not get it")
	output, code = s.Shell(ref, "MINKE_BOOT=another "+guest.Command+" run echo ran")
	assert.Equal(t, 75, code)
	assert.Empty(t, output)

	holder, err := runtime.exec(t.Context(), ref, client.ExecCreateOptions{User: "0:0", Cmd: []string{guest.Command, "hold", "--until-input-ends"}})
	require.NoError(t, err)
	defer holder.Close() //nolint:errcheck // It has ended.
	go func() { _, _ = io.Copy(io.Discard, holder.Stderr()) }()
	ended := make(chan int, 1)
	go func() {
		code, _ := holder.Wait()
		ended <- code
	}()
	select {
	case <-ended:
		t.Fatal("it ended while its input was open")
	case <-time.After(300 * time.Millisecond):
	}
	require.NoError(t, holder.Stdin().Close())
	select {
	case code := <-ended:
		assert.Zero(t, code)
	case <-time.After(10 * time.Second):
		t.Fatal("it did not end with its input")
	}
}

func TestGuestArchive(t *testing.T) {
	if _, err := guest.Program("arm64"); err != nil {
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
