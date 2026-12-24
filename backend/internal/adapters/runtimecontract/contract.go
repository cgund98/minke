// Package runtimecontract tests what every sandbox.Runtime that isolates has to do. The
// tests of each adapter run it with the real thing.
package runtimecontract

import (
	"bufio"
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

// Adapter is a Runtime to test.
type Adapter struct {
	sandbox.Runtime
	// Owner has no other sandboxes. Those that the tests make are removed.
	Owner string
	// Image has git, perl, and a shell, and does not have to be downloaded.
	Image string
	// RemoveVolume deletes a volume of the user, which a Runtime never does. Nil where all
	// volumes belong to a session.
	RemoveVolume func(ctx context.Context, name string) error
}

// Run runs all tests, each with an Adapter of its own.
func Run(t *testing.T, newAdapter func(t *testing.T) Adapter) {
	t.Helper()
	for _, c := range []struct {
		name string
		test func(s Subject)
	}{
		{"goes through its life", testLifecycle},
		{"mounts a replaced file at the next start", testReplacedFile},
		{"confines programs", testConfinement},
		{"runs programs", testExec},
		{"kills what a program started", testKill},
		{"has shells with a terminal", testShell},
		{"says that a program has no terminal", testNoTerminal},
		{"does not need the outputs to wait", testWait},
		{"says when to look", testWatch},
		{"does not have the image", testMissingImage},
		{"measures and connects", testSampleAndDial},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			c.test(New(t, newAdapter(t)))
		})
	}
}

// Subject is an Adapter with shortcuts, for an adapter's own tests too.
type Subject struct {
	Adapter
	t *testing.T
}

// New returns a Subject. What it makes is removed at the end of the test.
func New(t *testing.T, adapter Adapter) Subject {
	t.Helper()
	s := Subject{adapter, t}
	t.Cleanup(s.removeAll)
	return s
}

func (s Subject) removeAll() {
	ctx := context.WithoutCancel(s.t.Context())
	all, err := s.List(ctx, s.Owner)
	assert.NoError(s.t, err)
	for _, facts := range all {
		assert.NoError(s.t, s.Remove(ctx, facts.Ref))
		assert.NoError(s.t, s.RemoveVolumes(ctx, s.Owner, facts.Ref.ID))
	}
}

// Spec is for a sandbox with a folder of its own, and more mounts.
func (s Subject) Spec(mounts ...sandbox.Mount) sandbox.Spec {
	dir, err := filepath.EvalSymlinks(s.t.TempDir())
	require.NoError(s.t, err)
	return sandbox.Spec{
		Image: s.Image, Dir: dir, Home: "/home/minke", Env: []string{"HOME=/home/minke", "FROM_SPEC=yes"},
		User: sandbox.User{UID: os.Getuid(), GID: os.Getgid()}, MemoryMB: 512, CPUs: 1,
		Mounts: append([]sandbox.Mount{{Source: dir, Target: dir}}, mounts...),
	}
}

// StartNew makes a sandbox and starts it.
func (s Subject) StartNew(spec sandbox.Spec) sandbox.Ref {
	s.t.Helper()
	ref := sandbox.Ref{Owner: s.Owner, ID: "test" + strings.ToLower(rand.Text()), Generation: 1}
	require.NoError(s.t, s.Create(s.t.Context(), ref, spec))
	require.NoError(s.t, s.Start(s.t.Context(), ref))
	return ref
}

// Shell runs a script to its end.
func (s Subject) Shell(ref sandbox.Ref, script string) (output string, code int) {
	s.t.Helper()
	running, err := s.Exec(s.t.Context(), ref, "run", sandbox.Command{Args: []string{"/bin/sh", "-c", script + "\n"}})
	require.NoError(s.t, err)
	defer func() { _ = running.Close() }()
	go func() { _, _ = io.Copy(io.Discard, running.Stderr()) }()
	out, err := io.ReadAll(running.Stdout())
	require.NoError(s.t, err)
	code, err = running.Wait()
	require.NoError(s.t, err)
	return strings.TrimSpace(string(out)), code
}

func testLifecycle(s Subject) {
	t := s.t
	ref := s.StartNew(s.Spec())
	facts, err := s.Inspect(t.Context(), ref)
	require.NoError(t, err)
	assert.Equal(t, sandbox.StateRunning, facts.State)
	require.NoError(t, s.Start(t.Context(), ref), "it runs already")

	_, code := s.Shell(ref, "echo kept > ~/file")
	assert.Zero(t, code)
	begin := time.Now()
	require.NoError(t, s.Stop(t.Context(), ref, time.Second))
	assert.Less(t, time.Since(begin), 3*time.Second)
	stopped, err := s.Inspect(t.Context(), ref)
	require.NoError(t, err)
	assert.Equal(t, sandbox.StateStopped, stopped.State)
	assert.False(t, stopped.EndedAt.IsZero())
	_, err = s.Exec(t.Context(), ref, "p", sandbox.Command{Args: []string{"true"}})
	require.ErrorIs(t, err, sandbox.ErrNotRunning)
	require.NoError(t, s.KillProcesses(t.Context(), ref, "", 0))

	require.NoError(t, s.Start(t.Context(), ref))
	again, err := s.Inspect(t.Context(), ref)
	require.NoError(t, err)
	assert.NotEqual(t, facts.Boot, again.Boot)
	assert.Equal(t, facts.Layer, again.Layer)
	output, _ := s.Shell(ref, "cat ~/file")
	assert.Equal(t, "kept", output)

	// Another installation's sandbox with the same name.
	foreign := ref
	foreign.Owner = "somebody else"
	_, err = s.Inspect(t.Context(), foreign)
	require.ErrorIs(t, err, sandbox.ErrNotFound)
	require.NoError(t, s.Remove(t.Context(), foreign))
	mine, err := s.List(t.Context(), s.Owner)
	require.NoError(t, err)
	require.Len(t, mine, 1)
	assert.Equal(t, ref, mine[0].Ref)

	require.NoError(t, s.Remove(t.Context(), ref))
	require.NoError(t, s.Remove(t.Context(), ref))
	_, err = s.Inspect(t.Context(), ref)
	require.ErrorIs(t, err, sandbox.ErrNotFound)
}

// The engine relies on it when the user replaces the file with Claude's token.
func testReplacedFile(s Subject) {
	t := s.t
	folder, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	file := filepath.Join(folder, "token")
	require.NoError(t, os.WriteFile(file, []byte("old"), 0o600))
	ref := s.StartNew(s.Spec(sandbox.Mount{Source: file, Target: "/minke/token", ReadOnly: true}))
	output, _ := s.Shell(ref, "cat /minke/token")
	require.Equal(t, "old", output)
	require.NoError(t, os.WriteFile(file+".new", []byte("new"), 0o600))
	require.NoError(t, os.Rename(file+".new", file))
	require.NoError(t, s.Stop(t.Context(), ref, time.Second))
	require.NoError(t, s.Start(t.Context(), ref))
	output, _ = s.Shell(ref, "cat /minke/token")
	assert.Equal(t, "new", output)
}

func testConfinement(s Subject) {
	t := s.t
	readOnly := t.TempDir()
	volume := "minke-test-" + strings.ToLower(rand.Text())
	t.Cleanup(func() {
		s.removeAll() // Or it would be in use.
		if s.RemoveVolume == nil {
			return
		}
		assert.NoError(t, s.RemoveVolume(context.WithoutCancel(t.Context()), volume))
	})
	spec := s.Spec(
		sandbox.Mount{Source: readOnly, Target: "/minke/fixed", ReadOnly: true},
		sandbox.Mount{Source: volume, Target: "/home/minke/.cache/deep/app", Volume: true},
	)
	ref := s.StartNew(spec)

	output, code := s.Shell(ref, `id -u; id -g; id -un; pwd; echo $HOME; echo made > file; echo x > ~/.cache/deep/app/x && echo x > ~/.cache/y && echo cached`)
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
		_, code = s.Shell(ref, script)
		assert.NotZero(t, code, script)
	}
	homeOfUser, err := os.UserHomeDir()
	require.NoError(t, err)
	_, code = s.Shell(ref, "test -e '"+filepath.Join(homeOfUser, ".ssh")+"'")
	assert.NotZero(t, code)
}

func testExec(s Subject) {
	t := s.t
	ref := s.StartNew(s.Spec())
	running, err := s.Exec(t.Context(), ref, "p", sandbox.Command{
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
	running, err = s.Exec(t.Context(), ref, "p", sandbox.Command{Args: []string{"/bin/sh", "-c", "wc -c; head -c 3000000 /dev/zero"}})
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

	running, err = s.Exec(t.Context(), ref, "p", sandbox.Command{Args: []string{"no-such-program"}})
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

func testKill(s Subject) {
	t := s.t
	ref := s.StartNew(s.Spec())
	start := func(id sandbox.ProcessID, script string) sandbox.Stream {
		running, err := s.Exec(t.Context(), ref, id, sandbox.Command{Args: []string{"/bin/sh", "-c", script}})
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
		output, _ := s.Shell(ref, `cat /proc/[0-9]*/cmdline 2>/dev/null | tr '\0' '\n' | grep '^700' | sort`)
		return output
	}
	assert.Equal(t, "7001\n7002\n7003", count())

	begin := time.Now()
	require.NoError(t, s.KillProcesses(t.Context(), ref, "a", 300*time.Millisecond))
	assert.Less(t, time.Since(begin), 3*time.Second)
	code, err := stubborn.Wait()
	require.NoError(t, err)
	assert.Equal(t, 137, code)
	assert.Equal(t, "7003", count())

	// One that does nothing about it ends when it is asked to.
	plain := start("c", "echo ready; exec sleep 7004")
	begin = time.Now()
	require.NoError(t, s.KillProcesses(t.Context(), ref, "c", 10*time.Second))
	assert.Less(t, time.Since(begin), 5*time.Second)
	code, err = plain.Wait()
	require.NoError(t, err)
	assert.Equal(t, 143, code)

	require.NoError(t, s.KillProcesses(t.Context(), ref, "", 300*time.Millisecond))
	_, err = other.Wait()
	require.NoError(t, err)
	assert.Empty(t, count())
	facts, err := s.Inspect(t.Context(), ref)
	require.NoError(t, err)
	assert.Equal(t, sandbox.StateRunning, facts.State, "the sandbox goes on")
}

func testShell(s Subject) {
	t := s.t
	spec := s.Spec()
	ref := s.StartNew(spec)
	begin := func(id sandbox.ProcessID, folder string) (sandbox.Stream, *bufio.Reader) {
		running, err := s.Exec(t.Context(), ref, id, sandbox.Command{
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
	imagePath, _ := s.Shell(ref, "echo $PATH")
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

	becomes := func(want bool) {
		require.Eventually(t, func() bool {
			runs, err := first.RunsCommand(t.Context())
			return err == nil && runs == want
		}, 10*time.Second, 20*time.Millisecond)
	}
	becomes(false)
	_, err = io.WriteString(first.Stdin(), "sleep 7006\n")
	require.NoError(t, err)
	becomes(true)
	_, err = io.WriteString(first.Stdin(), "\x03")
	require.NoError(t, err)
	becomes(false)
	errorOutput, err := io.ReadAll(first.Stderr())
	require.NoError(t, err)
	assert.Empty(t, errorOutput)
	require.NoError(t, first.Stdin().Close())
	assert.Equal(t, "still", ask(first, output, "echo still"), "a terminal has no end")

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
	require.NoError(t, s.KillProcesses(t.Context(), ref, "first", grace))
	assert.Less(t, time.Since(started), grace/2)
	_, err = io.Copy(io.Discard, output)
	require.NoError(t, err)
	_, err = first.Wait()
	require.NoError(t, err)
	left, _ := s.Shell(ref, `cat /proc/[0-9]*/cmdline 2>/dev/null | tr '\0' '\n' | grep '^7005'`)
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
	require.NoError(t, s.Stop(t.Context(), ref, grace))
	assert.Less(t, time.Since(started), grace/2, "also when the sandbox is stopped under a shell")
}

func testNoTerminal(s Subject) {
	t := s.t
	spec := s.Spec()
	ref := s.StartNew(spec)
	running, err := s.Exec(t.Context(), ref, "p", sandbox.Command{Args: []string{"sleep", "60"}})
	require.NoError(t, err)
	defer running.Close() //nolint:errcheck // It ends with the sandbox.
	require.ErrorIs(t, running.Resize(t.Context(), sandbox.TerminalSize{Columns: 1, Rows: 1}), sandbox.ErrNoTerminal)
	folder, err := running.Folder(t.Context())
	require.NoError(t, err)
	assert.Equal(t, spec.Dir, folder)
	_, err = s.Exec(t.Context(), ref, "p", sandbox.Command{})
	require.Error(t, err)
}

func testWait(s Subject) {
	t := s.t
	ref := s.StartNew(s.Spec())
	running, err := s.Exec(t.Context(), ref, "p", sandbox.Command{Args: []string{"/bin/sh", "-c", "sleep 7004 & exit 4"}})
	require.NoError(t, err)
	defer func() { _ = running.Close() }()
	code, err := running.Wait()
	require.NoError(t, err)
	assert.Equal(t, 4, code)
}

func testWatch(s Subject) {
	t := s.t
	ref := s.StartNew(s.Spec())
	looks := make(chan string, 16)
	watchCtx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- s.Watch(watchCtx, func(id string) { looks <- id }) }()
	// Again and again: nothing says when the runtime has begun to look.
	require.Eventually(t, func() bool {
		assert.NoError(t, s.Stop(t.Context(), ref, 0))
		assert.NoError(t, s.Start(t.Context(), ref))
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

func testMissingImage(s Subject) {
	t := s.t
	spec := s.Spec()
	// A name that no registry can have, so nothing is downloaded.
	spec.Image = "localhost:1/minke-none:1"
	err := s.Create(t.Context(), sandbox.Ref{Owner: s.Owner, ID: "none", Generation: 1}, spec)
	require.ErrorContains(t, err, "localhost:1/minke-none:1")
	require.NotErrorIs(t, err, sandbox.ErrNotFound)
}

func testSampleAndDial(s Subject) {
	t := s.t
	ref := s.StartNew(s.Spec())
	// It listens on localhost only, as Vite does.
	const server = `use IO::Socket::INET;
		my $s = IO::Socket::INET->new(Listen => 5, LocalAddr => "127.0.0.1", LocalPort => 5173) or die;
		while (my $c = $s->accept) { local $/; my $all = <$c>; print $c "got $all"; close $c }`
	// Git brings perl along.
	running, err := s.Exec(t.Context(), ref, "server", sandbox.Command{Args: []string{"perl", "-e", server}})
	require.NoError(t, err)
	defer running.Close() //nolint:errcheck // The sandbox goes.

	var sample sandbox.Sample
	require.Eventually(t, func() bool {
		sample, err = s.Sample(t.Context(), ref)
		return err == nil && len(sample.Listening) > 0
	}, 10*time.Second, 50*time.Millisecond)
	assert.Equal(t, []int{5173}, sample.Listening)
	assert.Greater(t, sample.MemoryUsed, int64(1<<20))
	assert.Less(t, sample.MemoryUsed, int64(512<<20))

	connection, err := s.Dial(t.Context(), ref, 5173)
	require.NoError(t, err)
	_, err = connection.Write([]byte("hello"))
	require.NoError(t, err)
	require.NoError(t, connection.CloseWrite())
	answer, err := io.ReadAll(connection)
	require.NoError(t, err)
	assert.Equal(t, "got hello", string(answer))
	require.NoError(t, connection.Close())

	nobody, err := s.Dial(t.Context(), ref, 5174)
	require.NoError(t, err)
	answer, err = io.ReadAll(nobody)
	require.NoError(t, err)
	assert.Empty(t, answer)
	require.NoError(t, nobody.Close())

	require.NoError(t, s.Stop(t.Context(), ref, time.Second))
	_, err = s.Sample(t.Context(), ref)
	require.ErrorIs(t, err, sandbox.ErrNotRunning)
}
