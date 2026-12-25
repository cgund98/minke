package api

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/api/v1/attachments"
	"github.com/cgund98/minke/backend/api/v1/branches"
	"github.com/cgund98/minke/backend/api/v1/chat"
	"github.com/cgund98/minke/backend/api/v1/projects"
	"github.com/cgund98/minke/backend/api/v1/sessions"
)

// buildImage puts this test binary, as Claude's CLI, into the image that a variable names.
// It pulls nothing.
func buildImage(t *testing.T, variable string) string {
	t.Helper()
	base := os.Getenv(variable)
	if base == "" {
		t.Skip("set " + variable + " to an image with git")
	}
	run := func(env []string, name string, args ...string) string {
		command := exec.CommandContext(t.Context(), name, args...)
		command.Env = append(os.Environ(), env...)
		out, err := command.CombinedOutput()
		require.NoError(t, err, string(out))
		return strings.TrimSpace(string(out))
	}
	architecture := run(nil, "docker", "image", "inspect", "--format", "{{.Architecture}}", base)
	folder := t.TempDir()
	run([]string{"CGO_ENABLED=0", "GOOS=linux", "GOARCH=" + architecture}, "go", "test", "-c", "-o", filepath.Join(folder, "claude"), ".")
	require.NoError(t, os.WriteFile(filepath.Join(folder, "Dockerfile"),
		[]byte("FROM "+base+"\nENV "+fakeClaudeVariable+"=1\nRUN rm -f /usr/local/bin/claude\nCOPY claude /usr/local/bin/claude\n"), 0o600))
	image := "minke-test-" + strings.ToLower(uuid.NewString()) + ":1"
	run(nil, "docker", "build", "-q", "--pull=false", "-t", image, folder)
	t.Cleanup(func() { _ = exec.Command("docker", "image", "rm", "-f", image).Run() }) //nolint:usetesting // The test's context has ended.
	return image
}

// isolatingRuntime is what differs between containers and VMs for the test of an agent.
type isolatingRuntime struct {
	name  string // In the settings.
	image string
	env   []string // Of the API.
	// inspect prints all that the runtime tells about a sandbox.
	inspect func(name string) (string, error)
	// list prints the sandboxes with this ID, and only those that run, if wanted.
	list func(id string, onlyRunning bool) (string, error)
	// remove deletes what a failed test leaves of a sandbox.
	remove func(id string)
}

var sandboxName = regexp.MustCompile(`^minke-(?:[a-z0-9]{8}-)?([0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12})-g[0-9]+$`)

// sandboxID returns the ID of the session's sandbox, which runs. It is removed at the end of
// the test, if it is still there.
func (s *server) sandboxID(t *testing.T, session string, remove func(id string)) string {
	t.Helper()
	details := decode[sessions.SandboxDetails](t, s.do(t, http.MethodGet, session+"/sandbox/details", nil, nil), http.StatusOK)
	found := sandboxName.FindStringSubmatch(details.Name)
	require.NotNil(t, found, "%q", details.Name)
	t.Cleanup(func() { remove(found[1]) })
	return found[1]
}

func removeContainers(id string) {
	out, _ := exec.Command("docker", "ps", "-aq", "--filter", "label=dev.minke.id="+id).Output() //nolint:gosec,usetesting // The test's context has ended.
	if found := strings.Fields(string(out)); len(found) > 0 {
		_ = exec.Command("docker", append([]string{"rm", "-f"}, found...)...).Run() //nolint:gosec,usetesting // As above.
	}
}

func TestAgentInAContainer(t *testing.T) {
	image := buildImage(t, "MINKE_TEST_DOCKER_IMAGE")
	docker := func(args ...string) (string, error) {
		out, err := exec.Command("docker", args...).CombinedOutput() //nolint:usetesting // Also at the end of the test.
		return strings.TrimSpace(string(out)), err
	}
	testIsolatedAgent(t, isolatingRuntime{
		name: "docker", image: image, env: []string{"DOCKER_HOST=" + os.Getenv("DOCKER_HOST")},
		inspect: func(name string) (string, error) { return docker("inspect", name) },
		list: func(id string, onlyRunning bool) (string, error) {
			if onlyRunning {
				return docker("ps", "-q", "--filter", "label=dev.minke.id="+id)
			}
			return docker("ps", "-aq", "--filter", "label=dev.minke.id="+id)
		},
		remove: removeContainers,
	})
}

type msbCommand func(args ...string) (string, error)

// microsandboxProgram returns where VMs are kept, and how to call the program that runs them.
func microsandboxProgram(t *testing.T) (home string, msb msbCommand) {
	t.Helper()
	home = os.Getenv("MINKE_MICROSANDBOX_HOME")
	if home == "" {
		userHome, err := os.UserHomeDir()
		require.NoError(t, err)
		home = filepath.Join(userHome, ".minke", "microsandbox")
	}
	programs, err := filepath.Glob(filepath.Join(home, "runtime", "*", "msb"))
	require.NoError(t, err)
	require.NotEmpty(t, programs, "make microvm-runtime")
	return home, func(args ...string) (string, error) {
		c := exec.Command(programs[len(programs)-1], args...) //nolint:gosec,usetesting // Also at the end of the test.
		c.Env = []string{"HOME=" + home, "MSB_HOME=" + home, "PATH=/usr/bin:/bin"}
		out, err := c.CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
}

// loadForVMs gives an image of Docker's to microsandbox, unless that has it.
func loadForVMs(t *testing.T, msb msbCommand, image string) {
	t.Helper()
	if _, err := msb("image", "inspect", image); err == nil {
		return
	}
	saved := filepath.Join(t.TempDir(), "image.tar")
	out, err := exec.CommandContext(t.Context(), "docker", "save", "-o", saved, image).CombinedOutput()
	require.NoError(t, err, string(out))
	printed, err := msb("load", "--quiet", "--tag", image, "--input", saved)
	require.NoError(t, err, printed)
}

// removeVM removes the VM of a test, and its disks.
func removeVM(msb msbCommand, id string) {
	if names, _ := msb("list", "--quiet", "--label", "dev.minke.id="+id); names != "" {
		_, _ = msb(append([]string{"remove", "--force"}, strings.Fields(names)...)...)
	}
	volumes, _ := msb("volume", "list", "--quiet")
	for _, name := range strings.Fields(volumes) {
		if strings.Contains(name, "."+id+".") {
			_, _ = msb("volume", "remove", name)
		}
	}
}

func TestAgentInAVM(t *testing.T) {
	image := buildImage(t, "MINKE_TEST_MICROVM_IMAGE")
	home, msb := microsandboxProgram(t)
	loadForVMs(t, msb, image)
	list := func(id string, onlyRunning bool) (string, error) {
		args := []string{"list", "--quiet", "--label", "dev.minke.id=" + id}
		if onlyRunning {
			args = append(args, "--running")
		}
		return msb(args...)
	}
	t.Cleanup(func() {
		printed, err := msb("image", "remove", "--force", image)
		assert.NoError(t, err, printed)
	})
	ids := testIsolatedAgent(t, isolatingRuntime{
		name: "microvm", image: image, env: []string{"MINKE_MICROSANDBOX_HOME=" + home},
		inspect: func(name string) (string, error) { return msb("inspect", name, "--format", "json") },
		list:    list,
		remove:  func(id string) { removeVM(msb, id) },
	})
	volumes, err := msb("volume", "list")
	require.NoError(t, err)
	for _, id := range ids {
		assert.NotContains(t, volumes, "."+id+".", "its disk is gone with it")
	}
}

// testIsolatedAgent returns the IDs of the sandboxes that there were.
func testIsolatedAgent(t *testing.T, runtime isolatingRuntime) []string {
	t.Helper()
	image := runtime.image
	appPath, tokens := t.TempDir(), t.TempDir()
	tokenFile := filepath.Join(tokens, "claude-token")
	const secret = "fake-token-3141592"
	require.NoError(t, os.WriteFile(tokenFile, []byte(secret+"\n"), 0o600))
	env := append(runtime.env, "MINKE_CLAUDE_TOKEN_FILE="+tokenFile)
	s := startServerIn(t, appPath, env...)
	s.useContainers(t)

	folder := newRepository(t)
	require.NoError(t, os.WriteFile(filepath.Join(folder, ".env.local"), []byte("LOCAL=1\n"), 0o600))
	path := "/api/v1/projects/" + s.openProject(t, folder).ID + "/sandbox-config"
	settings := projects.SandboxSettings{
		Image: &image, Runtime: &runtime.name, MemoryMB: new(512), CPUs: new(1), Env: map[string]string{"FROM_FILE": "yes"},
		Copy: []string{".env.local"}, Setup: []string{`echo "setup ${CLAUDE_CODE_OAUTH_TOKEN:-without a token}" > ~/setup`},
	}
	config := decode[projects.SandboxConfig](t, s.do(t, http.MethodPut, path, projects.SandboxConfigChange{Settings: settings}, nil), http.StatusOK)
	worktree := s.addSession(t, folder)
	var w *window
	ask := func(script string) string {
		t.Helper()
		w = s.openWindow(t) // A stream of its own each time, because each has a limit.
		before := len(w.texts())
		s.sendMessage(t, "sh "+script)
		w.until(func(head chat.ChatHead) bool { return head.Status == "idle" && len(w.texts()) >= before+2 })
		texts := w.texts()
		return texts[len(texts)-1]
	}

	assert.Equal(t, "Linux "+worktree+" yes", ask("echo $(uname) $(pwd) $FROM_FILE"))
	id := s.sandboxID(t, session, runtime.remove)
	// In a container, nobody is asked before a command runs.
	w = s.openWindow(t)
	before := len(w.texts())
	s.sendMessage(t, "ask")
	w.until(func(head chat.ChatHead) bool {
		assert.Empty(t, head.Requests)
		return head.Status == "needs_you" || head.Status == "idle" && len(w.texts()) >= before+3
	})
	assert.Equal(t, []string{"> ask", "$ make: ran", "Done"}, w.texts()[before:])
	assert.Equal(t, "LOCAL=1\nsetup without a token\n"+secret, ask("cat .env.local ~/setup; echo $CLAUDE_CODE_OAUTH_TOKEN"))
	assert.NotContains(t, ask("git status --porcelain; touch .git "+folder+"/.git/hooks/pre-commit "+folder+"/new"), "?? .git")
	assert.NoFileExists(t, filepath.Join(folder, ".git/hooks/pre-commit"))
	assert.NoFileExists(t, filepath.Join(folder, "new"))
	// Sent while the container runs: the folder is there from the start.
	attached := decode[attachments.Attachment](t, s.attach(t, session, uuid.NewString(), "a b.txt", strings.NewReader("attached")), http.StatusOK)
	res := s.do(t, http.MethodPut, session+"/messages/"+uuid.NewString(), chat.MessageDraft{Text: "say seen", Attachments: []string{attached.ID}}, nil)
	require.Equal(t, http.StatusAccepted, res.status, string(res.body))
	assert.Equal(t, "attached", ask("cat '"+attached.Path+"'"))
	ask("echo x > '" + attached.Path + "'; rm -rf '" + filepath.Dir(attached.Path) + "'; echo tried")
	kept, err := os.ReadFile(attached.Path)
	require.NoError(t, err)
	assert.Equal(t, "attached", string(kept))
	ask("echo made > made.txt; echo ok")
	assert.FileExists(t, filepath.Join(worktree, "made.txt"))

	// A repository that it makes can name programs. The user's Git must not start them.
	ran := filepath.Join(t.TempDir(), "ran")
	plant := `printf '#!/bin/sh\necho x >> ` + ran + `\ncat\n' > run.sh; chmod +x run.sh; git init -q nested; cd nested; echo a > a; git add a;` +
		` git -c user.name=T -c user.email=t@example.com commit -qm nested; echo "* filter=x" > .gitattributes;` +
		` git config core.fsmonitor "$OLDPWD/run.sh"; git config filter.x.clean "$OLDPWD/run.sh"; echo b > a; echo planted`
	require.Equal(t, "planted", ask(plant))
	s.step(t, branches.BranchSteps{Shape: "commit", Message: &branches.CommitMessage{Subject: "Nested"}})
	require.Equal(t, "again", ask("echo c > nested/a; echo again"))
	s.branch(t)
	assert.Equal(t, "nested", askGit(t, worktree, "ls-tree", "--name-only", "HEAD", "nested"))
	assert.NoFileExists(t, ran)

	state := decode[sessions.SandboxState](t, s.do(t, http.MethodGet, session+"/sandbox", nil, nil), http.StatusOK)
	assert.Equal(t, "running", state.Phase)
	assert.True(t, state.Isolated)

	// A server that listens on localhost in the container is reached from here.
	const server = `use IO::Socket::INET; my $s = IO::Socket::INET->new(Listen => 5, LocalAddr => "127.0.0.1", LocalPort => 5173);` +
		` while (my $c = $s->accept) { <$c>; print $c "HTTP/1.0 200 OK\r\n\r\nfrom inside"; close $c }`
	require.Equal(t, "ok", ask("nohup perl -e '"+server+"' >/dev/null 2>&1 & echo ok"))
	getDetails := func() sessions.SandboxDetails {
		return decode[sessions.SandboxDetails](t, s.do(t, http.MethodGet, session+"/sandbox/details", nil, nil), http.StatusOK)
	}
	var details sessions.SandboxDetails
	require.Eventually(t, func() bool { details = getDetails(); return len(details.Ports) == 1 }, 10*time.Second, 50*time.Millisecond)
	assert.Equal(t, 5173, details.Ports[0].Inside)
	reached, err := http.Get(fmt.Sprint("http://127.0.0.1:", details.Ports[0].Outside)) //nolint:noctx // A test.
	require.NoError(t, err)
	body, err := io.ReadAll(reached.Body)
	require.NoError(t, err)
	require.NoError(t, reached.Body.Close())
	assert.Equal(t, "from inside", string(body))
	assert.Regexp(t, id+"-g1$", details.Name)
	assert.Empty(t, details.DockerProblem)
	assert.Equal(t, 512, details.MemoryLimitMB)
	assert.Positive(t, *details.MemoryUsedMB)
	assert.Equal(t, "current", details.Settings)
	assert.True(t, details.Setup[0].Done)
	assert.Contains(t, details.Mounts, sessions.SandboxMount{Purpose: "Worktree", Path: worktree, Access: "write"})

	// The token is where only the agent sees it.
	inspected, err := runtime.inspect(details.Name)
	require.NoError(t, err, inspected)
	assert.NotContains(t, inspected, secret)
	assert.NotContains(t, s.log(t), secret)
	database, err := os.ReadFile(filepath.Join(appPath, "db/minke.db"))
	require.NoError(t, err)
	assert.NotContains(t, string(database), secret)

	// A change counts when the next agent starts, and the conversation goes on.
	settings = config.Settings
	settings.Env = map[string]string{"FROM_FILE": "changed"}
	decode[projects.SandboxConfig](t, s.do(t, http.MethodPut, path,
		projects.SandboxConfigChange{ExpectedRevision: config.Revision, Settings: settings}, nil), http.StatusOK)
	assert.Equal(t, "yes", ask("echo $FROM_FILE"), "the agent that runs is left alone")
	assert.Equal(t, "changed", getDetails().Settings)
	res = s.do(t, http.MethodPost, session+"/sandbox/stop", nil, nil)
	require.Equal(t, http.StatusOK, res.status, string(res.body))
	assert.Equal(t, "changed", ask("echo $FROM_FILE"))
	assert.Contains(t, w.texts(), "Linux "+worktree+" yes")
	_, err = runtime.inspect(details.Name)
	require.Error(t, err, "the old one is gone")

	// Edited by hand: nothing runs until somebody approves it.
	res = s.do(t, http.MethodPost, session+"/sandbox/stop", nil, nil)
	require.Equal(t, http.StatusOK, res.status, string(res.body))
	writeSandboxFile(t, folder, strings.Replace(readSandboxFile(t, folder), "changed", "by hand", 1))
	held := s.do(t, http.MethodPost, session+"/sandbox/start", nil, nil)
	assert.Contains(t, string(held.body), "approve")
	edited := decode[projects.SandboxConfig](t, s.do(t, http.MethodGet, path, nil, nil), http.StatusOK)
	decode[projects.SandboxConfig](t, s.do(t, http.MethodPost, path+"/approve", projects.SandboxConfigApproval{Revision: edited.Revision}, nil), http.StatusOK)
	assert.Equal(t, "by hand", ask("echo $FROM_FILE"))

	// The same while the sandbox runs, and only its agent has ended. The message is held.
	w = s.openWindow(t)
	s.sendMessage(t, "crash")
	w.until(func(head chat.ChatHead) bool { return head.Hold == "turn_failed" })
	writeSandboxFile(t, folder, strings.Replace(readSandboxFile(t, folder), "by hand", "twice", 1))
	w = s.openWindow(t)
	s.sendMessage(t, "sh echo $FROM_FILE")
	w.until(func(head chat.ChatHead) bool { return head.Hold == "setup_failed" })
	assert.Contains(t, w.rows["head"].Head.Problem.Message, "approve")
	edited = decode[projects.SandboxConfig](t, s.do(t, http.MethodGet, path, nil, nil), http.StatusOK)
	decode[projects.SandboxConfig](t, s.do(t, http.MethodPost, path+"/approve", projects.SandboxConfigApproval{Revision: edited.Revision}, nil), http.StatusOK)
	require.Less(t, s.do(t, http.MethodPost, session+"/messages/release", nil, nil).status, 300)
	w = s.openWindow(t)
	w.until(func(head chat.ChatHead) bool { return head.Status == "idle" })
	assert.Contains(t, w.texts(), "twice")

	// Closing stops the container in time, and the next Minke finds it again.
	begin := time.Now()
	s.send(t, `{"event":"shutdown"}`)
	s.waitForCleanExit(t)
	assert.Less(t, time.Since(begin), 6*time.Second)
	running, err := runtime.list(id, true)
	require.NoError(t, err)
	assert.Empty(t, running)
	s = startServerIn(t, appPath, env...)
	s.useContainers(t)
	assert.Equal(t, "twice", ask("echo $FROM_FILE"))

	// Out of the sandbox and into another one. The conversation goes along.
	moveTo := func(name string) {
		t.Helper()
		moved := decode[sessions.SandboxState](t, s.do(t, http.MethodPut, session+"/sandbox/runtime", sessions.SandboxRuntimeChoice{Runtime: name}, nil), http.StatusOK)
		assert.Equal(t, "running", moved.Phase, "%+v", moved.Failure)
		assert.Equal(t, name, moved.Runtime)
		assert.Equal(t, name, s.list(t)[0].Runtime)
	}
	moveTo("host")
	left, err := runtime.list(id, false)
	require.NoError(t, err)
	assert.Empty(t, left)
	assert.Equal(t, "outside", ask(`echo ${FROM_FILE:-outside}`))
	assert.Contains(t, w.texts(), "twice")
	moveTo(runtime.name)
	next := s.sandboxID(t, session, runtime.remove)
	assert.NotEqual(t, id, next)
	assert.Equal(t, "twice", ask("echo $FROM_FILE"))
	assert.Contains(t, w.texts(), "outside")
	assert.Contains(t, w.texts(), "Linux "+worktree+" yes")

	require.Equal(t, http.StatusNoContent, s.do(t, http.MethodDelete, session+"?worktree=discard", nil, nil).status)
	require.Eventually(t, func() bool {
		left, err := runtime.list(next, false)
		return err == nil && left == ""
	}, 10*time.Second, 100*time.Millisecond)
	return []string{id, next}
}
