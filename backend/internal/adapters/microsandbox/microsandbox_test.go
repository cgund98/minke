package microsandbox

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/adapters/guest"
	"github.com/cgund98/minke/backend/internal/adapters/guest/programoutput"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

// fakeVariable makes this test binary stand in for msb. It names a folder with a file for each
// VM, whose content is its status.
const fakeVariable = "MINKE_FAKE_MSB"

func TestMain(m *testing.M) {
	if folder := os.Getenv(fakeVariable); folder != "" {
		os.Exit(fakeMSB(folder, os.Args[1:]))
	}
	os.Exit(m.Run())
}

func fakeMSB(folder string, args []string) int {
	fail := func(code int, message string) int {
		fmt.Fprintln(os.Stderr, message)
		return code
	}
	after := func(flag string) string { return args[slices.Index(args, flag)+1] }
	last := args[len(args)-1]
	vm := func(name string) string { return filepath.Join(folder, name) }
	set := func(name, status string) { _ = os.WriteFile(vm(name), []byte(status), 0o600) }
	// A file with this name makes msb and its VMs hang.
	has := func(name string) bool { _, err := os.Stat(filepath.Join(folder, name)); return err == nil }
	log, _ := os.OpenFile(filepath.Join(folder, "calls.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	fmt.Fprintln(log, strings.Join(args, " "))
	_ = log.Close()

	switch args[0] {
	case "image":
		loaded := func(name string) string {
			return filepath.Join(folder, "image."+strings.NewReplacer("/", "_", ":", "+").Replace(name))
		}
		switch args[1] {
		case "list":
			all := []map[string]string{}
			names, _ := filepath.Glob(filepath.Join(folder, "image.*"))
			for _, name := range names {
				all = append(all, map[string]string{"reference": strings.NewReplacer("_", "/", "+", ":").Replace(strings.TrimPrefix(filepath.Base(name), "image."))})
			}
			_ = json.NewEncoder(os.Stdout).Encode(all)
		case "remove":
			if last == "minke-local/p1:busy" {
				return fail(1, "error: image is in use")
			}
			_ = os.Remove(loaded(last))
		default:
			id, err := os.ReadFile(loaded(last))
			if last == "missing:1" || last == "slow:1" || strings.HasPrefix(last, "minke-local/") && err != nil {
				return fail(1, "error: image not found: "+last)
			}
			_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"config": map[string]string{"digest": string(id)}})
		}
	case "load":
		content, _ := io.ReadAll(os.Stdin)
		_ = os.WriteFile(filepath.Join(folder, "loaded.tar"), content, 0o600)
		id, _ := os.ReadFile(filepath.Join(folder, "id"))
		_ = os.WriteFile(filepath.Join(folder, "image."+strings.NewReplacer("/", "_", ":", "+").Replace(after("--tag"))), id, 0o600)
	case "pull":
		if last == "slow:1" {
			time.Sleep(time.Minute) // Until it is killed.
		}
		return fail(1, "error: no such host")
	case "create":
		if _, err := os.Stat(vm(after("--name"))); err == nil {
			return fail(1, "error: sandbox already exists")
		}
		content, _ := os.ReadFile(after("--file"))
		_ = os.WriteFile(vm(after("--name"))+".file", content, 0o600)
		set(after("--name"), statusRunning)
	case "inspect":
		status, err := os.ReadFile(vm(last))
		if err != nil {
			return fail(1, "error: sandbox not found: "+last)
		}
		content, _ := os.ReadFile(vm(last) + ".file")
		var file struct {
			Labels map[string]string `json:"labels"`
		}
		_ = json.Unmarshal(content, &file)
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
			"name": last, "status": string(status), "updated_at": "2026-12-24T10:00:00Z", "config": map[string]any{"labels": file.Labels},
		})
	case "list":
		all := []map[string]string{}
		names, _ := filepath.Glob(filepath.Join(folder, "minke-*[0-9]"))
		for _, name := range names {
			status, _ := os.ReadFile(name)
			all = append(all, map[string]string{"name": filepath.Base(name), "status": string(status)})
		}
		_ = json.NewEncoder(os.Stdout).Encode(all)
	case "volume":
		fmt.Println("[]")
	case "stop":
		if has("hangs") {
			time.Sleep(time.Minute) // Until it is killed.
		}
		set(last, statusStopped)
	case "remove":
		_ = os.Remove(vm(last))
	case "run": // The holder.
		name := after("--name")
		set(name, statusRunning)
		fmt.Println("boot-1")
		ended := make(chan struct{})
		go func() { _, _ = io.Copy(io.Discard, os.Stdin); close(ended) }()
		for {
			select {
			case <-ended:
				for has("hangs") {
					time.Sleep(5 * time.Millisecond)
				}
				set(name, statusStopped)
				return 0
			case <-time.After(5 * time.Millisecond):
				if status, _ := os.ReadFile(vm(name)); string(status) == statusStopped {
					return fail(0, "error: exec session ended without exit event")
				}
			}
		}
	case "exec":
		if has("hangs") {
			time.Sleep(time.Minute) // Until it is killed.
		}
		return fakeGuest(args[slices.Index(args, "--")+2:], fail)
	}
	return 0
}

const muchOutput = 1 << 20

// fakeGuest stands in for minke-guest.
func fakeGuest(args []string, fail func(int, string) int) int {
	if args[0] != "run-reported" {
		if args[0] == "start-docker" {
			return fail(1, "The image has no Docker")
		}
		answers := map[string]string{"folder": "/w/é x", "runs-command": "true"}
		fmt.Print(answers[args[0]])
		return 0
	}
	out := programoutput.NewWriter(os.Stdout)
	terminal := strings.HasPrefix(args[1], "--terminal=")
	if terminal {
		args = slices.Delete(args, 1, 2)
	}
	switch args[4] {
	case "refused":
		return fail(otherBootCode, "the sandbox was started again since")
	case "nonsense":
		fmt.Println("hello, this is a shell")
		return 0
	case "hangs":
		time.Sleep(time.Minute) // Until it is killed.
	case "much": // More than fits into a pipe.
		_ = out.Write(programoutput.Started, nil)
		_ = out.Write(programoutput.Stdout, make([]byte, muchOutput))
		_ = out.WriteEnd(3)
		return 0
	case "silent":
		_ = out.Write(programoutput.Started, nil)
		time.Sleep(time.Minute) // Until it is killed.
	case "cut":
		_ = out.Write(programoutput.Started, nil)
		return fail(1, "error: exec session ended without exit event")
	}
	_ = out.Write(programoutput.Started, nil)
	_ = out.Write(programoutput.Stdout, []byte("out"))
	_ = out.Write(programoutput.Stderr, []byte("err"))
	_ = out.WriteEnd(3)
	if terminal {
		_ = out.Write(programoutput.InputNotRead, nil)
		_, _ = io.Copy(io.Discard, os.Stdin)
	}
	if args[4] == "leaves" { // Something holds the outputs.
		time.Sleep(time.Minute) // Until it is killed.
	}
	return 0
}

func newFake(t *testing.T) (*Runtime, string) {
	t.Helper()
	folder := t.TempDir()
	r := New("OWNER123456", t.TempDir(), filepath.Join(t.TempDir(), "guest"), slog.New(slog.DiscardHandler))
	self, err := os.Executable()
	require.NoError(t, err)
	r.program, r.extraEnv = self, []string{fakeVariable + "=" + folder, "GORACE=atexit_sleep_ms=0"}
	r.checkUsable = func() error { return nil }
	r.guestProgram = func(string) ([]byte, error) { return []byte("helper"), nil }
	return r, folder
}

var (
	testRef  = sandbox.Ref{Owner: "OWNER123456", ID: "s1", Generation: 2}
	testSpec = sandbox.Spec{Image: "app:1", Dir: "/w", Home: "/home/minke", User: sandbox.User{UID: 501, GID: 20}, MemoryMB: 512, CPUs: 1}
)

func startFake(t *testing.T) (*Runtime, string) {
	t.Helper()
	r, folder := newFake(t)
	require.NoError(t, r.Create(t.Context(), testRef, testSpec))
	require.NoError(t, r.Start(t.Context(), testRef))
	t.Cleanup(func() { assert.NoError(t, r.Stop(context.WithoutCancel(t.Context()), testRef, 0)) })
	return r, folder
}

func TestSandboxfile(t *testing.T) {
	spec := testSpec
	spec.Env = []string{"PLAIN=1", "ODD=a: \"b\"\n- c # = $HOME", "EMPTY="}
	spec.Mounts = []sandbox.Mount{
		{Source: "/w: \"x\"", Target: "/w"},
		{Source: "/g", Target: "/g", ReadOnly: true},
		{Source: "cache", Target: "/home/minke/.cache", Volume: true},
		{Source: "docker", Target: "/var/lib/docker", Volume: true, DiskGB: 20},
	}
	content, err := sandboxfile(testRef, spec, "/data/guest", "layer1")
	require.NoError(t, err)
	var file struct {
		Image       map[string]string
		Memory      string
		CPUs        int
		User        string
		Network     string
		Entrypoint  []string
		PullPolicy  string `json:"pull_policy"`
		Env, Labels map[string]string
		Mounts      []map[string]any
	}
	require.NoError(t, json.Unmarshal(content, &file))
	assert.Equal(t, map[string]string{"oci": "app:1", "upper_size": "20G"}, file.Image)
	assert.Equal(t, "512M", file.Memory)
	assert.Equal(t, "public", file.Network, "nothing of this computer or its networks")
	assert.NotNil(t, file.Entrypoint, "the image's own is ignored")
	assert.Equal(t, "never", file.PullPolicy)
	assert.Equal(t, map[string]string{"PLAIN": "1", "ODD": "a: \"b\"\n- c # = $HOME", "EMPTY": ""}, file.Env)
	assert.Equal(t, testRef, refOf(file.Labels))
	assert.Equal(t, "501:20", file.Labels[userLabel])
	require.Len(t, file.Mounts, 5)
	assert.Equal(t, map[string]any{"bind": "/data/guest", "target": "/run/minke", "readonly": true}, file.Mounts[0])
	assert.Equal(t, "/w: \"x\"", file.Mounts[1]["bind"])
	assert.Equal(t, "relaxed", file.Mounts[1]["stat_virtualization"])
	assert.Nil(t, file.Mounts[1]["readonly"])
	assert.Equal(t, true, file.Mounts[2]["readonly"])
	assert.Equal(t, "ensure-exists", file.Mounts[3]["create"])
	assert.Equal(t, "existing", file.Mounts[4]["create"])
	assert.NotEqual(t, file.Mounts[3]["named"], file.Mounts[4]["named"])

	other := testRef
	other.Generation = 9
	assert.Equal(t, volumeName(testRef, "cache"), volumeName(other, "cache"), "it outlives the VM")
	other.ID = "s2"
	assert.NotEqual(t, volumeName(testRef, "cache"), volumeName(other, "cache"))
	assert.False(t, strings.HasPrefix(volumeName(sandbox.Ref{Owner: "OWNER123456", ID: "s12"}, "x"), volumePrefix("OWNER123456", "s1")))

	for _, target := range []string{"/a:b", "/a;b", "/a,b"} {
		spec.Mounts = []sandbox.Mount{{Source: "/x", Target: target}}
		_, err = sandboxfile(testRef, spec, "/data/guest", "layer1")
		require.ErrorContains(t, err, target)
	}
}

func TestCheckComputer(t *testing.T) {
	require.NoError(t, checkComputer("darwin", "arm64", "/Users/me/.minke/microsandbox"))
	require.ErrorContains(t, checkComputer("linux", "arm64", "/h"), "Macs")
	require.ErrorContains(t, checkComputer("darwin", "amd64", "/h"), "Apple silicon")
	require.ErrorContains(t, checkComputer("darwin", "arm64", "/"+strings.Repeat("a", 64)), "too long")
	require.Error(t, checkComputer("darwin", "arm64", ""))
}

func TestProgramFilesAreChecked(t *testing.T) {
	folder := t.TempDir()
	files := &programFiles{}
	require.ErrorContains(t, files.check(folder), "make microvm-runtime")
	for name := range checksums {
		require.NoError(t, os.WriteFile(filepath.Join(folder, name), []byte("another program"), 0o600))
	}
	require.ErrorContains(t, files.check(folder), "is not the file")
}

func TestProbe(t *testing.T) {
	r, _ := newFake(t)
	info, err := r.Probe(t.Context())
	require.NoError(t, err)
	assert.NotEmpty(t, info.Instance)
	again := New("somebody", r.home, r.helper, r.logger)
	again.program, again.extraEnv, again.checkUsable = r.program, r.extraEnv, r.checkUsable
	same, err := again.Probe(t.Context())
	require.NoError(t, err)
	assert.Equal(t, info, same, "the same folder has the same VMs")

	r.checkUsable = func() error { return errors.New("no processor") }
	_, err = r.Probe(t.Context())
	require.ErrorIs(t, err, sandbox.ErrUnavailable)
	require.ErrorContains(t, err, "no processor")
}

func TestLeftoversEndBeforeAnythingElse(t *testing.T) {
	r, folder := newFake(t)
	require.NoError(t, r.Create(t.Context(), testRef, testSpec))
	require.NoError(t, os.WriteFile(filepath.Join(folder, nameOf(testRef)), []byte(statusRunning), 0o600))
	_, err := r.Probe(t.Context())
	require.NoError(t, err)
	status, err := os.ReadFile(filepath.Join(folder, nameOf(testRef))) //nolint:gosec // The test's own.
	require.NoError(t, err)
	assert.Equal(t, statusStopped, string(status))
}

func TestProgramsAndHowTheyEnd(t *testing.T) {
	r, _ := startFake(t)
	for _, name := range []string{"program", "leaves"} {
		running, err := r.Exec(t.Context(), testRef, "p", sandbox.Command{Args: []string{name}})
		require.NoError(t, err)
		errorOutput := make(chan string, 1)
		go func() {
			text := make([]byte, 3)
			_, _ = io.ReadFull(running.Stderr(), text)
			errorOutput <- string(text)
		}()
		output := make([]byte, 3)
		_, err = io.ReadFull(running.Stdout(), output)
		require.NoError(t, err)
		assert.Equal(t, "out", string(output))
		assert.Equal(t, "err", <-errorOutput)
		code, err := running.Wait()
		require.NoError(t, err)
		assert.Equal(t, 3, code)
		require.NoError(t, running.Close())
	}

	running, err := r.Exec(t.Context(), testRef, "p", sandbox.Command{Args: []string{"cut"}})
	require.NoError(t, err)
	_, err = running.Wait()
	require.ErrorContains(t, err, "how the program ended")

	_, err = r.Exec(t.Context(), testRef, "p", sandbox.Command{Args: []string{"refused"}})
	require.ErrorIs(t, err, sandbox.ErrNotRunning, "another boot")
	_, err = r.Exec(t.Context(), testRef, "p", sandbox.Command{Args: []string{"nonsense"}})
	require.Error(t, err)
}

func TestStopEndsAStartOfAProgram(t *testing.T) {
	r, folder := startFake(t)
	result := make(chan error, 1)
	go func() {
		_, err := r.Exec(t.Context(), testRef, "p", sandbox.Command{Args: []string{"hangs"}})
		result <- err
	}()
	require.Eventually(t, func() bool {
		calls, _ := os.ReadFile(filepath.Join(folder, "calls.log")) //nolint:gosec // The test's own.
		return strings.Contains(string(calls), "hangs")
	}, 5*time.Second, 5*time.Millisecond)
	begin := time.Now()
	require.NoError(t, r.Stop(t.Context(), testRef, 0))
	assert.Less(t, time.Since(begin), 3*time.Second)
	require.ErrorIs(t, <-result, sandbox.ErrNotRunning)
	_, err := r.Exec(t.Context(), testRef, "p", sandbox.Command{Args: []string{"program"}})
	require.ErrorIs(t, err, sandbox.ErrNotRunning, "it does not bring the VM back")
}

func TestCommandsNameTheirBootAndUser(t *testing.T) {
	current := &run{boot: "b1", user: "501:20"}
	args := execArgs("vm", current, "p1", sandbox.Command{Args: []string{"claude", "--x"}, Env: []string{"A=1"}, Dir: "/w"})
	assert.Equal(t, []string{
		"exec", "--env", "A=1", "--workdir", "/w", "--quiet", "--stream", "--user", "0:0", "--env", "MINKE_BOOT=b1", "vm", "--",
		guest.Command, "run-reported", "501", "20", "p1", "claude", "--x",
	}, args)
}

func TestAShellHasATerminal(t *testing.T) {
	current := &run{boot: "b1", user: "501:20"}
	args := execArgs("vm", current, "p1", sandbox.Command{Dir: "/gone", Terminal: &sandbox.TerminalSize{Columns: 101, Rows: 31}})
	assert.NotContains(t, args, "--workdir", "msb refuses a folder that is gone")
	assert.Equal(t, []string{guest.Command, "run-reported", "--terminal=101x31", "501", "20", "p1", guest.Command, "shell", "/gone"}, args[slices.Index(args, "--")+1:])

	r, folder := startFake(t)
	shell, err := r.Exec(t.Context(), testRef, "p1", sandbox.Command{Args: []string{"vim"}, Terminal: &sandbox.TerminalSize{Columns: 80, Rows: 24}})
	require.NoError(t, err)
	defer shell.Close() //nolint:errcheck // The VM ends.
	go func() { _, _ = io.Copy(io.Discard, shell.Stdout()) }()
	go func() { _, _ = io.Copy(io.Discard, shell.Stderr()) }()
	require.NoError(t, shell.Resize(t.Context(), sandbox.TerminalSize{Columns: 90, Rows: 20}))
	calls, err := os.ReadFile(filepath.Join(folder, "calls.log")) //nolint:gosec // The test's own.
	require.NoError(t, err)
	assert.Contains(t, string(calls), "resize p1 90x20")
	where, err := shell.Folder(t.Context())
	require.NoError(t, err)
	assert.Equal(t, "/w/é x", where)
	runs, err := shell.RunsCommand(t.Context())
	require.NoError(t, err)
	assert.True(t, runs)

	require.NoError(t, shell.Stdin().Close())
	require.Eventually(t, func() bool {
		_, err := io.WriteString(shell.Stdin(), "x")
		return errors.Is(err, sandbox.ErrEarlierInputNotRead)
	}, 5*time.Second, 5*time.Millisecond)
	_, err = io.WriteString(shell.Stdin(), "x")
	require.NoError(t, err, "it says so once")
}

// msb exec starts a VM that has stopped. A question that comes late must not.
func TestAShellOfAStoppedVMStartsNothing(t *testing.T) {
	r, folder := startFake(t)
	shell, err := r.Exec(t.Context(), testRef, "p1", sandbox.Command{Args: []string{"vim"}, Terminal: &sandbox.TerminalSize{Columns: 80, Rows: 24}})
	require.NoError(t, err)
	defer shell.Close() //nolint:errcheck // The VM has ended.
	go func() { _, _ = io.Copy(io.Discard, shell.Stdout()) }()
	ask := func() {
		_, err := shell.Folder(t.Context())
		require.ErrorIs(t, err, sandbox.ErrNotRunning)
		_, err = shell.RunsCommand(t.Context())
		require.ErrorIs(t, err, sandbox.ErrNotRunning)
		require.ErrorIs(t, shell.Resize(t.Context(), sandbox.TerminalSize{Columns: 90, Rows: 20}), sandbox.ErrNotRunning)
	}
	require.NoError(t, r.Stop(t.Context(), testRef, 0))
	ask()
	require.NoError(t, r.Start(t.Context(), testRef))
	ask()
	calls, err := os.ReadFile(filepath.Join(folder, "calls.log")) //nolint:gosec // The test's own.
	require.NoError(t, err)
	for _, question := range []string{"folder", "runs-command", "resize"} {
		assert.NotContains(t, string(calls), "minke-guest "+question)
	}
}

func TestAProgramThatWasEndedCannotKeepItsStream(t *testing.T) {
	r, _ := startFake(t)
	silent, err := r.Exec(t.Context(), testRef, "p1", sandbox.Command{Args: []string{"silent"}})
	require.NoError(t, err)
	defer silent.Close() //nolint:errcheck // It has ended.
	// Its end only waits until somebody reads.
	unread, err := r.Exec(t.Context(), testRef, "p1", sandbox.Command{Args: []string{"much"}})
	require.NoError(t, err)
	defer unread.Close() //nolint:errcheck // It has ended.
	other, err := r.Exec(t.Context(), testRef, "p2", sandbox.Command{Args: []string{"silent"}})
	require.NoError(t, err)
	defer other.Close() //nolint:errcheck // The VM ends.
	otherEnded := make(chan struct{})
	go func() { _, _ = other.Wait(); close(otherEnded) }()

	require.NoError(t, r.KillProcesses(t.Context(), testRef, "p1", 0))
	ended := make(chan error, 1)
	go func() { _, err := silent.Wait(); ended <- err }()
	select {
	case err := <-ended:
		require.Error(t, err, "nobody knows how")
	case <-time.After(10 * time.Second):
		t.Fatal("it still has its stream")
	}
	<-time.After(killedTimeout) // By now it would have lost its stream too.
	go func() { _, _ = io.Copy(io.Discard, unread.Stderr()) }()
	output, err := io.ReadAll(unread.Stdout())
	require.NoError(t, err)
	assert.Len(t, output, muchOutput)
	code, err := unread.Wait()
	require.NoError(t, err)
	assert.Equal(t, 3, code)
	select {
	case <-otherEnded:
		t.Fatal("this one was not ended")
	default:
	}
}

func TestAVMWithoutDockerSaysWhy(t *testing.T) {
	r, _ := startFake(t)
	assert.Equal(t, "The image has no Docker", r.vm(testRef).current().dockerProblem)
	require.NoError(t, r.Start(t.Context(), testRef), "it runs already")
}

func TestAMissingImage(t *testing.T) {
	r, folder := newFake(t)
	spec := testSpec
	spec.Image = "missing:1"
	err := r.Create(t.Context(), testRef, spec)
	require.ErrorContains(t, err, "no image missing:1 for VMs")
	require.ErrorContains(t, err, "no such host")
	calls, err := os.ReadFile(filepath.Join(folder, "calls.log")) //nolint:gosec // The test's own.
	require.NoError(t, err)
	assert.NotContains(t, string(calls), "create")
}

// saveImage writes an archive of the older layout, and returns its path and the image's ID.
func saveImage(t *testing.T, config string) (path, id string) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "agent.tar")
	file, err := os.Create(path) //nolint:gosec // The test's own.
	require.NoError(t, err)
	out := tar.NewWriter(file)
	for _, entry := range [][2]string{{"c.json", config}, {"manifest.json", `[{"Config":"c.json","RepoTags":["cgundlach13/minke-vm-agent:0.1.0"],"Layers":[]}]`}} {
		require.NoError(t, out.WriteHeader(&tar.Header{Name: entry[0], Size: int64(len(entry[1])), Mode: 0o600}))
		_, err = io.WriteString(out, entry[1])
		require.NoError(t, err)
	}
	require.NoError(t, errors.Join(out.Close(), file.Close()))
	return path, fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(config)))
}

func TestImportsAnImage(t *testing.T) {
	r, folder := newFake(t)
	put := func(name, content string) {
		require.NoError(t, os.WriteFile(filepath.Join(folder, name), []byte(content), 0o600))
	}
	path, id := saveImage(t, `{"architecture":"arm64","os":"linux"}`)
	put("id", id)
	for _, name := range []string{"image.minke-local_p1+old", "image.minke-local_p1+busy", "image.minke-local_p2+old", "image.app+1"} {
		put(name, "")
	}
	spec := testSpec
	spec.ImageArchive, spec.Image = path, "minke-local/p1:"+id[7:23]
	require.NoError(t, r.Create(t.Context(), testRef, spec))
	loaded, err := os.ReadFile(filepath.Join(folder, "loaded.tar")) //nolint:gosec // The test's own.
	require.NoError(t, err)
	assert.NotContains(t, string(loaded), "minke-vm-agent", "it cannot replace the default image")
	images, err := filepath.Glob(filepath.Join(folder, "image.*"))
	require.NoError(t, err)
	assert.Len(t, images, 4, "only the project's old one is gone, as far as no VM uses it")
	assert.NoFileExists(t, filepath.Join(folder, "image.minke-local_p1+old"))

	// It is there now, so the file is not needed.
	require.NoError(t, os.Remove(path))
	require.NoError(t, r.Create(t.Context(), testRef, spec))
}

func TestAnImageThatWasReplacedMeanwhile(t *testing.T) {
	r, folder := newFake(t)
	path, _ := saveImage(t, `{"architecture":"arm64","os":"linux"}`)
	spec := testSpec
	spec.ImageArchive, spec.Image = path, "minke-local/p1:0123456789abcdef"
	require.ErrorContains(t, r.Create(t.Context(), testRef, spec), "replaced just now")
	assert.NoFileExists(t, filepath.Join(folder, "loaded.tar"))

	// msb has another opinion of what it has loaded.
	path, id := saveImage(t, `{"architecture":"arm64","os":"linux"}`)
	require.NoError(t, os.WriteFile(filepath.Join(folder, "id"), []byte("sha256:other"), 0o600))
	spec.ImageArchive, spec.Image = path, "minke-local/p1:"+id[7:23]
	require.ErrorContains(t, r.Create(t.Context(), testRef, spec), "replaced just now")
	images, err := filepath.Glob(filepath.Join(folder, "image.*"))
	require.NoError(t, err)
	assert.Empty(t, images)
}

func TestTheUsersEnvironmentStaysOutside(t *testing.T) {
	t.Setenv("SECRET_OF_THE_USER", "x")
	r, _ := newFake(t)
	for _, variable := range r.command("list").Env {
		assert.NotContains(t, variable, "SECRET_OF_THE_USER")
	}
}

func TestParseSample(t *testing.T) {
	sample, err := parseSample("1048576\n3000\n5173\n")
	require.NoError(t, err)
	assert.Equal(t, sandbox.Sample{MemoryUsed: 1048576, Listening: []int{3000, 5173}}, sample)
	// An agent that is root can print anything.
	for _, printed := range []string{"", "x", "-1", "1\n0", "1\n65536", "1\nrm"} {
		_, err := parseSample(printed)
		require.Error(t, err, printed)
	}
}

func TestLimitedBufferLimitsAProgram(t *testing.T) {
	buffer := &limitedBuffer{limit: 100}
	program := exec.Command("head", "-c", "1000000", "/dev/zero")
	program.Stdout = buffer
	require.NoError(t, program.Run())
	assert.Len(t, buffer.Bytes(), 100)
}

func hang(t *testing.T, folder string) (release func()) {
	t.Helper()
	path := filepath.Join(folder, "hangs")
	require.NoError(t, os.WriteFile(path, nil, 0o600))
	release = func() { _ = os.Remove(path) }
	t.Cleanup(release)
	return release
}

func TestAStopThatWasCutOffIsNotStopped(t *testing.T) {
	r, folder := startFake(t)
	release := hang(t, folder)
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	require.Error(t, r.Stop(ctx, testRef, 0))
	facts, err := r.Inspect(t.Context(), testRef)
	require.NoError(t, err)
	assert.Equal(t, sandbox.StateMustStop, facts.State, "the VM still runs")
	_, err = r.Exec(t.Context(), testRef, "p", sandbox.Command{Args: []string{"program"}})
	require.ErrorIs(t, err, sandbox.ErrNotRunning)

	release()
	require.NoError(t, r.Stop(t.Context(), testRef, 0))
	facts, err = r.Inspect(t.Context(), testRef)
	require.NoError(t, err)
	assert.Equal(t, sandbox.StateStopped, facts.State)
	require.NoError(t, r.Start(t.Context(), testRef))
}

func TestAVMThatSomebodyElseStartedMustStop(t *testing.T) {
	r, folder := newFake(t)
	require.NoError(t, r.Create(t.Context(), testRef, testSpec))
	require.NoError(t, os.WriteFile(filepath.Join(folder, nameOf(testRef)), []byte(statusRunning), 0o600))
	facts, err := r.Inspect(t.Context(), testRef)
	require.NoError(t, err)
	assert.Equal(t, sandbox.StateMustStop, facts.State)
}

// Minke has 5 seconds to close, also when msb does not answer.
func TestACanceledStartGivesUpSoon(t *testing.T) {
	r, folder := newFake(t)
	require.NoError(t, r.Create(t.Context(), testRef, testSpec))
	ctx, cancel := context.WithCancel(t.Context())
	result := make(chan error, 1)
	go func() { result <- r.Start(ctx, testRef) }()
	waitForCall(t, folder, "run ")
	hang(t, folder)
	cancel()
	begin := time.Now()
	require.Error(t, <-result)
	assert.Less(t, time.Since(begin), 4*time.Second)
	// What still hangs would write into the folder while the test deletes it.
	require.NoError(t, os.Remove(filepath.Join(folder, "hangs")))
	require.NoError(t, r.Stop(t.Context(), testRef, 0))
}

func waitForCall(t *testing.T, folder, call string) {
	t.Helper()
	require.Eventually(t, func() bool {
		calls, _ := os.ReadFile(filepath.Join(folder, "calls.log")) //nolint:gosec // The test's own.
		return strings.Contains(string(calls), call)
	}, 5*time.Second, 5*time.Millisecond)
}

func TestADownloadHoldsUpNobodyElse(t *testing.T) {
	r, folder := newFake(t)
	slow := testSpec
	slow.Image = "slow:1"
	ctx, cancel := context.WithCancel(t.Context())
	first := make(chan error, 1)
	go func() { first <- r.Create(ctx, testRef, slow) }()
	waitForCall(t, folder, "pull")

	other := testRef
	other.ID = "s2"
	require.NoError(t, r.Create(t.Context(), other, testSpec), "its image is there")
	other.ID = "s3"
	soon, stop := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer stop()
	begin := time.Now()
	require.ErrorIs(t, r.Create(soon, other, slow), context.DeadlineExceeded)
	assert.Less(t, time.Since(begin), 3*time.Second, "who waits for the same one can give up")
	cancel()
	require.ErrorIs(t, <-first, context.Canceled)
}

// Every VM sees the helper's folder.
func TestADefinitionIsInNoFile(t *testing.T) {
	r, _ := startFake(t)
	files, err := os.ReadDir(r.helper)
	require.NoError(t, err)
	require.Len(t, files, 2)
	assert.Equal(t, "minke-guest", files[0].Name())
	assert.Equal(t, guest.ShellSettingsName, files[1].Name())
}

// The script gets an archive of the test's instead of a download.
func TestFetchScriptRepairs(t *testing.T) {
	folder := t.TempDir()
	home, bin, files := filepath.Join(folder, "home"), filepath.Join(folder, "bin"), filepath.Join(folder, "files")
	for _, name := range []string{bin, files} {
		require.NoError(t, os.Mkdir(name, 0o700))
	}
	put := func(path, content string) {
		require.NoError(t, os.WriteFile(path, []byte(content), 0o700)) //nolint:gosec // A program.
	}
	put(filepath.Join(files, "msb"), "msb")
	put(filepath.Join(files, "libkrunfw.5.dylib"), "kernel")
	archive := filepath.Join(folder, "archive.tgz")
	require.NoError(t, exec.Command("tar", "-czf", archive, "-C", files, ".").Run()) //nolint:gosec // The test's own.
	put(filepath.Join(bin, "curl"), "#!/bin/sh\nwhile [ \"$1\" != -o ]; do shift; done\ncp '"+archive+"' \"$2\"\n")
	put(filepath.Join(bin, "shasum"), "#!/bin/sh\ncat > /dev/null\n")
	target := filepath.Join(home, "runtime", version)
	fetch := func() string {
		script := exec.Command("bash", "../../../../scripts/fetch-microsandbox.sh")
		script.Env = append(os.Environ(), "MINKE_MICROSANDBOX_HOME="+home, "PATH="+bin+":"+os.Getenv("PATH"))
		output, err := script.CombinedOutput()
		require.NoError(t, err, string(output))
		for name := range checksums {
			assert.FileExists(t, filepath.Join(target, name))
		}
		assert.NoDirExists(t, filepath.Join(target, "files"))
		return string(output)
	}
	assert.Contains(t, fetch(), "fetched")
	assert.Contains(t, fetch(), "is there")
	for name := range checksums {
		require.NoError(t, os.Remove(filepath.Join(target, name)))
		assert.Contains(t, fetch(), "fetched", name)
	}
}
