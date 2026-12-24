package microsandbox

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/adapters/imagearchive"
	"github.com/cgund98/minke/backend/internal/adapters/runtimecontract"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

// newMicroVMs returns an adapter with real VMs, for an owner of its own.
func newMicroVMs(t *testing.T) runtimecontract.Adapter {
	t.Helper()
	image := os.Getenv("MINKE_TEST_MICROVM_IMAGE")
	if image == "" {
		t.Skip("needs microsandbox and an image: make test-microvm")
	}
	home := os.Getenv("MINKE_MICROSANDBOX_HOME")
	if home == "" {
		userHome, err := os.UserHomeDir()
		require.NoError(t, err)
		home = filepath.Join(userHome, ".minke", "microsandbox")
	}
	owner := rand.Text()
	runtime := New(owner, home, filepath.Join(t.TempDir(), "guest"), slog.New(slog.NewTextHandler(t.Output(), nil)))
	_, err := runtime.Probe(t.Context())
	require.NoError(t, err)
	return runtimecontract.Adapter{Runtime: runtime, Owner: owner, Image: image}
}

func TestMicroVMKeepsTheContract(t *testing.T) {
	t.Parallel()
	runtimecontract.Run(t, newMicroVMs)
}

func TestMicroVMCtrlCGetsPastInputThatNobodyReads(t *testing.T) {
	t.Parallel()
	s := runtimecontract.New(t, newMicroVMs(t))
	ref := s.StartNew(s.Spec())
	shell, err := s.Exec(t.Context(), ref, "p", sandbox.Command{Terminal: &sandbox.TerminalSize{Columns: 80, Rows: 24}})
	require.NoError(t, err)
	defer shell.Close() //nolint:errcheck // The VM goes.
	timeout := time.AfterFunc(time.Minute, func() { _ = shell.Close() })
	defer timeout.Stop()
	output := bufio.NewReader(shell.Stdout())
	reads := func(want string) string {
		t.Helper()
		var seen strings.Builder
		for !strings.Contains(seen.String(), want) {
			letter, err := output.ReadByte()
			require.NoError(t, err, seen.String())
			seen.WriteByte(letter)
		}
		return seen.String()
	}
	types := func(text string) error { _, err := io.WriteString(shell.Stdin(), text); return err }
	for _, lines := range []int{30, 800, 100_000} { // That fit, that wait, and that are too much.
		require.NoError(t, types("sh -c 'echo $((40+2)); exec sleep 100'\n"))
		reads("42\r\n")
		_ = types(strings.Repeat("echo =$((50+1))=\n", lines))
		_ = types("\x03") // Either may say that something was not read.
		// Until the prompt, a line could still be dropped with the rest.
		require.Eventually(t, func() bool {
			runs, err := shell.RunsCommand(t.Context())
			return err == nil && !runs
		}, 10*time.Second, 50*time.Millisecond)
		_ = types("echo $((40+3))\n")
		assert.NotContains(t, reads("43\r\n"), "=51=", "what was dropped must not run: %d lines", lines)
	}
}

// dockerDisk is where the VM's Docker keeps everything.
var dockerDisk = sandbox.Mount{Source: "docker", Target: "/var/lib/docker", Volume: true, DiskGB: 20}

// The reason for VMs: the agent uses Docker as itself, and what it builds outlives the VM.
func TestMicroVMHasADockerOfItsOwn(t *testing.T) {
	t.Parallel()
	s := runtimecontract.New(t, newMicroVMs(t))
	spec := s.Spec(dockerDisk)
	spec.MemoryMB = 1024
	ref := s.StartNew(spec)
	// An image of the VM's own files, so that nothing is downloaded.
	output, code := s.Shell(ref, `exec 2>&1; tar -chf - $(ldd /bin/sh /usr/bin/id | grep -o '/[^ :]*' | sort -u) 2>/dev/null | docker import - own:1 >/dev/null &&
		docker run --rm --network none -v "$PWD:/w" own:1 /bin/sh -c 'id -u; echo from-inside > /w/made' && cat made`)
	assert.Zero(t, code, output)
	assert.Equal(t, "0\nfrom-inside", output)
	info, err := os.Stat(filepath.Join(spec.Dir, "made"))
	require.NoError(t, err)
	assert.Zero(t, info.Mode()&0o6000)

	require.NoError(t, s.Stop(t.Context(), ref, time.Second))
	require.NoError(t, s.Start(t.Context(), ref))
	output, _ = s.Shell(ref, "docker image ls -q own:1 | wc -l")
	assert.Equal(t, "1", output)

	// A new VM of the session gets the disk, also while the old one runs.
	next := ref
	next.Generation = 2
	require.NoError(t, s.Create(t.Context(), next, spec))
	require.NoError(t, s.Start(t.Context(), next))
	output, _ = s.Shell(next, "docker image ls -q own:1 | wc -l")
	assert.Equal(t, "1", output)
	sample, err := s.Sample(t.Context(), next)
	require.NoError(t, err)
	assert.Empty(t, sample.DockerProblem)
}

// An agent can become root through its Docker. What it was given to read stays as it is.
func TestMicroVMRootChangesNothingOutside(t *testing.T) {
	t.Parallel()
	s := runtimecontract.New(t, newMicroVMs(t))
	secret := filepath.Join(t.TempDir(), "token")
	require.NoError(t, os.WriteFile(secret, []byte("good"), 0o600))
	adapter, ok := s.Runtime.(*Runtime)
	require.True(t, ok)
	spec := s.Spec(dockerDisk, sandbox.Mount{Source: secret, Target: "/minke/token", ReadOnly: true})
	spec.MemoryMB = 1024
	ref := s.StartNew(spec)
	helper := filepath.Join(adapter.helper, "minke-guest")
	before, err := os.ReadFile(helper) //nolint:gosec // The test's own.
	require.NoError(t, err)

	root := func(script string) error {
		_, err := adapter.call(t.Context(), "exec", "--quiet", "--stream", "--user", "0:0", nameOf(ref), "--", "/bin/sh", "-c", script)
		return err
	}
	require.NoError(t, root("true"))
	for _, script := range []string{
		"echo bad > /minke/token", "rm /minke/token", "mount -o remount,rw /minke/token; echo bad > /minke/token",
		"echo bad > /run/minke/minke-guest", "rm /run/minke/minke-guest", "mount -o remount,rw /run/minke; echo bad > /run/minke/minke-guest",
	} {
		require.Error(t, root(script), script)
	}
	content, err := os.ReadFile(secret) //nolint:gosec // The test's own.
	require.NoError(t, err)
	assert.Equal(t, "good", string(content))
	after, err := os.ReadFile(helper) //nolint:gosec // The test's own.
	require.NoError(t, err)
	assert.True(t, bytes.Equal(before, after))

	// It can take a read-only mount away. The lock on this computer holds all the same.
	locked := filepath.Join(spec.Dir, "locked")
	require.NoError(t, os.WriteFile(locked, []byte("good"), 0o600))
	require.NoError(t, exec.CommandContext(t.Context(), "chflags", "uchg", locked).Run())
	t.Cleanup(func() { _ = exec.Command("chflags", "nouchg", locked).Run() }) //nolint:usetesting // The test's context has ended.
	require.NoError(t, root("echo x > "+spec.Dir+"/other"))
	for _, script := range []string{"echo bad > locked", "rm -f locked", "mv other locked", "ln -f other locked", "chmod 777 locked && echo bad > locked"} {
		require.Error(t, root("cd "+spec.Dir+" && "+script), script)
	}
	content, err = os.ReadFile(locked) //nolint:gosec // The test's own.
	require.NoError(t, err)
	assert.Equal(t, "good", string(content))

	// This computer and its network are out of reach.
	_, code := s.Shell(ref, "ls /Users/*/.ssh /Users/*/.minke 2>/dev/null | grep .")
	assert.NotZero(t, code)
}

// A program whose stream is closed goes on, as in a container.
func TestMicroVMCloseEndsNoProgram(t *testing.T) {
	t.Parallel()
	s := runtimecontract.New(t, newMicroVMs(t))
	ref := s.StartNew(s.Spec())
	running, err := s.Exec(t.Context(), ref, "p", sandbox.Command{Args: []string{
		"/bin/sh", "-c", "echo begun; for i in 1 2 3 4 5 6 7 8 9 10; do echo $i; echo $i > count; sleep 0.1; done; echo done > finished",
	}})
	require.NoError(t, err)
	_, err = io.ReadFull(running.Stdout(), make([]byte, 6))
	require.NoError(t, err)
	require.NoError(t, running.Close())
	code, err := running.Wait()
	require.NoError(t, err)
	assert.Zero(t, code)
	output, _ := s.Shell(ref, "cat finished")
	assert.Equal(t, "done", output)
}

// However the API ends, the holder's input does, and the VM with it.
func TestMicroVMEndsWithItsHolder(t *testing.T) {
	t.Parallel()
	s := runtimecontract.New(t, newMicroVMs(t))
	adapter, ok := s.Runtime.(*Runtime)
	require.True(t, ok)
	ref := s.StartNew(s.Spec())
	require.NoError(t, adapter.vm(ref).current().input.Close())
	require.Eventually(t, func() bool {
		found, err := adapter.inspect(t.Context(), nameOf(ref))
		return err == nil && found.Status == statusStopped
	}, 10*time.Second, 50*time.Millisecond)
	_, err := s.Exec(t.Context(), ref, "p", sandbox.Command{Args: []string{"true"}})
	require.ErrorIs(t, err, sandbox.ErrNotRunning)
	// It takes a start, not a command, to bring it back.
	found, err := adapter.inspect(t.Context(), nameOf(ref))
	require.NoError(t, err)
	assert.Equal(t, statusStopped, found.Status)

	// One that runs without a holder is a leftover, which the next Minke ends.
	require.NoError(t, s.Start(t.Context(), ref))
	next := New(s.Owner, adapter.home, t.TempDir(), slog.New(slog.DiscardHandler))
	_, err = next.Probe(t.Context())
	require.NoError(t, err)
	facts, err := next.Inspect(t.Context(), ref)
	require.NoError(t, err)
	assert.Equal(t, sandbox.StateStopped, facts.State)
}

func TestMicroVMDeletesOnlyTheSessionsVolumes(t *testing.T) {
	t.Parallel()
	s := runtimecontract.New(t, newMicroVMs(t))
	adapter, ok := s.Runtime.(*Runtime)
	require.True(t, ok)
	first, second := s.StartNew(s.Spec(dockerDisk)), s.StartNew(s.Spec(dockerDisk))
	count := func(ref sandbox.Ref) (n int) {
		all, err := adapter.volumes(context.WithoutCancel(t.Context()))
		require.NoError(t, err)
		for _, name := range all {
			if strings.HasPrefix(name, volumePrefix(ref.Owner, ref.ID)) {
				n++
			}
		}
		return n
	}
	require.NoError(t, s.Remove(t.Context(), first))
	assert.Equal(t, 1, count(first), "a new VM of the session needs it")
	require.NoError(t, s.RemoveVolumes(t.Context(), s.Owner, first.ID))
	assert.Zero(t, count(first))
	assert.Equal(t, 1, count(second))
}

// An image from a file that the user has built, as a project names it.
func TestMicroVMFromAnImageArchive(t *testing.T) {
	t.Parallel()
	s := runtimecontract.New(t, newMicroVMs(t))
	adapter, ok := s.Runtime.(*Runtime)
	require.True(t, ok)
	file := filepath.Join(t.TempDir(), "agent.tar")
	_, err := adapter.callFor(t.Context(), "save", "--output", file, s.Image)
	require.NoError(t, err)
	before, err := adapter.imageID(t.Context(), s.Image)
	require.NoError(t, err)

	// It has the name of the image that it comes from, and another ID: msb writes it anew.
	archive, err := imagearchive.Open(file)
	require.NoError(t, err)
	require.NoError(t, archive.Close())
	require.NotEqual(t, before, archive.ID)

	spec := s.Spec()
	spec.ImageArchive, spec.Image = file, "minke-local/"+strings.ToLower(rand.Text())+":"+archive.ID[7:23]
	t.Cleanup(func() {
		ctx := context.WithoutCancel(t.Context())
		_, err := adapter.call(ctx, "image", "remove", "--quiet", "--force", spec.Image)
		assert.NoError(t, err)
	})
	ref := s.StartNew(spec)
	output, code := s.Shell(ref, "git --version")
	assert.Zero(t, code, output)
	after, err := adapter.imageID(t.Context(), s.Image)
	require.NoError(t, err)
	assert.Equal(t, before, after, "the name in the file did not take its place")
}
