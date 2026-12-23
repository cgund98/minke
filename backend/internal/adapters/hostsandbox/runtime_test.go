package hostsandbox

import (
	"bufio"
	"context"
	"crypto/rand"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

var quiet = slog.New(slog.DiscardHandler)

func startSandbox(t *testing.T, dir string) (*Runtime, sandbox.Ref) {
	t.Helper()
	runtime, err := New(dir, quiet)
	require.NoError(t, err)
	ref := sandbox.Ref{Owner: rand.Text(), ID: "session", Generation: 1}
	require.NoError(t, runtime.Create(t.Context(), ref, sandbox.Spec{Dir: t.TempDir(), Env: []string{"FROM_SPEC=yes"}}))
	require.NoError(t, runtime.Start(t.Context(), ref))
	t.Cleanup(func() {
		assert.NoError(t, runtime.KillProcesses(context.WithoutCancel(t.Context()), ref, "", 0))
	})
	return runtime, ref
}

func shell(script string) sandbox.Command {
	return sandbox.Command{Args: []string{"/bin/sh", "-c", script}, Env: []string{"FROM_COMMAND=too"}}
}

func startedPID(t *testing.T, started sandbox.Stream) int {
	t.Helper()
	s, ok := started.(*stream)
	require.True(t, ok)
	return s.cmd.Process.Pid
}

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func TestLifecycle(t *testing.T) {
	dir := t.TempDir()
	runtime, ref := startSandbox(t, dir)

	reopened, err := New(dir, quiet) // As after a restart of the API.
	require.NoError(t, err)
	facts, err := reopened.Inspect(t.Context(), ref)
	require.NoError(t, err)
	assert.Equal(t, sandbox.StateRunning, facts.State)

	require.NoError(t, runtime.Stop(t.Context(), ref, 0))
	_, err = runtime.Exec(t.Context(), ref, "p", shell("true"))
	require.ErrorIs(t, err, sandbox.ErrNotRunning)
	require.NoError(t, runtime.Start(t.Context(), ref))
	again, err := runtime.Inspect(t.Context(), ref)
	require.NoError(t, err)
	assert.NotEqual(t, facts.Boot, again.Boot, "a new run has a new boot")

	others, err := runtime.List(t.Context(), "somebody else")
	require.NoError(t, err)
	assert.Empty(t, others)
	mine, err := runtime.List(t.Context(), ref.Owner)
	require.NoError(t, err)
	assert.Len(t, mine, 1)

	require.NoError(t, runtime.Remove(t.Context(), ref))
	require.NoError(t, runtime.Remove(t.Context(), ref), "removing what is absent succeeds")
	_, err = runtime.Inspect(t.Context(), ref)
	require.ErrorIs(t, err, sandbox.ErrNotFound)
}

func TestExecKeepsOutputsApartAndReportsTheExit(t *testing.T) {
	runtime, ref := startSandbox(t, t.TempDir())
	stream, err := runtime.Exec(t.Context(), ref, "p", shell(`read line; echo "$line $FROM_SPEC $FROM_COMMAND"; echo oops >&2; exit 3`))
	require.NoError(t, err)
	_, err = io.WriteString(stream.Stdin(), "hello\n")
	require.NoError(t, err)

	code, err := stream.Wait()
	require.NoError(t, err)
	assert.Equal(t, 3, code)
	// Read after the end: nothing may be lost.
	stdout, err := io.ReadAll(stream.Stdout())
	require.NoError(t, err)
	stderr, err := io.ReadAll(stream.Stderr())
	require.NoError(t, err)
	assert.Equal(t, "hello yes too\n", string(stdout))
	assert.Equal(t, "oops\n", string(stderr))
	require.NoError(t, stream.Close())
}

func TestExecReportsAMissingProgram(t *testing.T) {
	runtime, ref := startSandbox(t, t.TempDir())
	_, err := runtime.Exec(t.Context(), ref, "p", sandbox.Command{Args: []string{"/no/such/program"}})
	require.ErrorIs(t, err, os.ErrNotExist)
}

// The child is in a session of its own and its parent has ended, as with what a
// CLI leaves behind.
func TestKillReachesDetachedChildren(t *testing.T) {
	if _, err := exec.LookPath("perl"); err != nil {
		t.Skip("needs perl")
	}
	for name, script := range map[string]string{
		"while the parent runs": `perl -MPOSIX -e 'if (!fork) { setsid; print "$$\n"; $|=1; print ""; exec "sleep", "60" } sleep 60'`,
		"ignoring SIGTERM":      `trap "" TERM; echo $$; while :; do sleep 1; done`,
		"after the parent":      `sleep 60 & echo $!`,
	} {
		t.Run(name, func(t *testing.T) {
			runtime, ref := startSandbox(t, t.TempDir())
			stream, err := runtime.Exec(t.Context(), ref, "p", shell(script))
			require.NoError(t, err)
			go func() { _, _ = stream.Wait() }()
			line, err := bufio.NewReader(stream.Stdout()).ReadString('\n')
			require.NoError(t, err)
			pid, err := strconv.Atoi(strings.TrimSpace(line))
			require.NoError(t, err)
			require.True(t, alive(pid))

			require.NoError(t, runtime.KillProcesses(t.Context(), ref, "p", 100*time.Millisecond))
			assert.Eventually(t, func() bool { return !alive(pid) }, 5*time.Second, 10*time.Millisecond)
		})
	}
}

func TestKillSparesOthers(t *testing.T) {
	runtime, ref := startSandbox(t, t.TempDir())
	kept, err := runtime.Exec(t.Context(), ref, "kept", shell("echo $$; exec sleep 60"))
	require.NoError(t, err)
	ended := make(chan struct{})
	go func() { _, _ = kept.Wait(); close(ended) }()
	line, err := bufio.NewReader(kept.Stdout()).ReadString('\n')
	require.NoError(t, err)
	pid, err := strconv.Atoi(strings.TrimSpace(line))
	require.NoError(t, err)

	require.NoError(t, runtime.KillProcesses(t.Context(), ref, "k", 0), "part of a name is another program")
	other := ref
	other.ID = "other"
	require.NoError(t, runtime.KillProcesses(t.Context(), other, "", 0))
	assert.True(t, alive(pid))

	// A second Runtime has only the files to go by, as after a crash.
	reopened, err := New(runtime.dir, quiet)
	require.NoError(t, err)
	require.NoError(t, reopened.KillProcesses(t.Context(), ref, "", 0))
	<-ended
}

func TestCollectSparesAReusedPID(t *testing.T) {
	table := &processTable{dir: t.TempDir()}
	require.NoError(t, writeFile(table.dir+"/4000.json", startedProgram{Mark: "o/s/1/p", StartedAt: "monday"}))
	victims := map[int]string{}
	files, err := table.collect(map[int]process{4000: {pid: 4000, group: 4000, startedAt: "tuesday"}}, "o/s/1/", victims)
	require.NoError(t, err)
	assert.Empty(t, victims)
	assert.Len(t, files, 1, "its file is out of date")
}

func TestCollectSparesWhatRunsAfterAnotherBoot(t *testing.T) {
	table := &processTable{dir: t.TempDir(), boot: "today"}
	require.NoError(t, writeFile(table.dir+"/4000.json", startedProgram{Mark: "o/s/1/p", Boot: "yesterday", StartedAt: "monday"}))
	victims := map[int]string{}
	// The leader of somebody else's group has ended, so its start says nothing.
	files, err := table.collect(map[int]process{4001: {pid: 4001, group: 4000, startedAt: "tuesday"}}, "o/s/1/", victims)
	require.NoError(t, err)
	assert.Empty(t, victims)
	assert.Len(t, files, 1, "its file is out of date")
}

// A crash of the computer can leave a file without its content.
func TestADamagedFileConcernsNoOtherSandbox(t *testing.T) {
	runtime, ref := startSandbox(t, t.TempDir())
	damaged := ref
	damaged.ID = "damaged"
	require.NoError(t, runtime.Create(t.Context(), damaged, sandbox.Spec{}))
	for _, path := range []string{runtime.file(damaged), runtime.processes.dir + "/4000.json"} {
		require.NoError(t, os.WriteFile(path, nil, 0o600))
	}

	all, err := runtime.List(t.Context(), ref.Owner)
	require.NoError(t, err)
	assert.Len(t, all, 1)
	require.NoError(t, runtime.Stop(t.Context(), ref, 0))
	_, err = runtime.Inspect(t.Context(), damaged)
	require.ErrorIs(t, err, sandbox.ErrNotFound)
	require.NoError(t, runtime.Create(t.Context(), damaged, sandbox.Spec{}), "it can be made again")
	_, err = runtime.Inspect(t.Context(), damaged)
	require.NoError(t, err)
}

func TestKillGoesOnAfterARefusal(t *testing.T) {
	runtime, ref := startSandbox(t, t.TempDir())
	var pids []int
	for range 2 {
		stream, err := runtime.Exec(t.Context(), ref, "p", shell("exec sleep 60"))
		require.NoError(t, err)
		go func() { _, _ = stream.Wait() }()
		pids = append(pids, startedPID(t, stream))
	}
	runtime.processes.signal = func(pid int, signal syscall.Signal) error {
		if pid == pids[0] {
			return syscall.EPERM
		}
		return syscall.Kill(pid, signal)
	}

	require.ErrorIs(t, runtime.KillProcesses(t.Context(), ref, "", 0), syscall.EPERM)
	assert.True(t, alive(pids[0]))
	assert.False(t, alive(pids[1]))
	runtime.processes.signal = syscall.Kill
	require.NoError(t, runtime.KillProcesses(t.Context(), ref, "", 0), "it can be tried again")
}
