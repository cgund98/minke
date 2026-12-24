package api

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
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

// buildImage puts this test binary, as Claude's CLI, into the image that
// MINKE_TEST_DOCKER_IMAGE names. It pulls nothing.
func buildImage(t *testing.T) string {
	t.Helper()
	base := os.Getenv("MINKE_TEST_DOCKER_IMAGE")
	if base == "" {
		t.Skip("set MINKE_TEST_DOCKER_IMAGE to an image with git")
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
	image := "minke-test-" + strings.ToLower(uuid.NewString())
	run(nil, "docker", "build", "-q", "--pull=false", "-t", image, folder)
	t.Cleanup(func() { _ = exec.Command("docker", "image", "rm", "-f", image).Run() }) //nolint:usetesting // The test's context has ended.
	return image
}

func TestAgentInAContainer(t *testing.T) {
	image := buildImage(t)
	appPath, tokens := t.TempDir(), t.TempDir()
	tokenFile := filepath.Join(tokens, "claude-token")
	const secret = "fake-token-3141592"
	require.NoError(t, os.WriteFile(tokenFile, []byte(secret+"\n"), 0o600))
	env := []string{"DOCKER_HOST=" + os.Getenv("DOCKER_HOST"), "MINKE_CLAUDE_TOKEN_FILE=" + tokenFile}
	s := startServerIn(t, appPath, env...)
	s.useContainers(t)
	t.Cleanup(func() {
		out, _ := exec.Command("docker", "ps", "-aq", "--filter", "label=dev.minke.id=s1").Output() //nolint:usetesting // As above.
		if ids := strings.Fields(string(out)); len(ids) > 0 {
			_ = exec.Command("docker", append([]string{"rm", "-f"}, ids...)...).Run() //nolint:gosec,usetesting // As above.
		}
	})

	folder := newRepository(t)
	require.NoError(t, os.WriteFile(filepath.Join(folder, ".env.local"), []byte("LOCAL=1\n"), 0o600))
	path := "/api/v1/projects/" + s.openProject(t, folder).ID + "/sandbox-config"
	settings := projects.SandboxSettings{
		Image: &image, MemoryMB: new(512), CPUs: new(1), Env: map[string]string{"FROM_FILE": "yes"},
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
	assert.Equal(t, "minke-s1-g1", details.Name)
	assert.Equal(t, 512, details.MemoryLimitMB)
	assert.Positive(t, *details.MemoryUsedMB)
	assert.Equal(t, "current", details.Settings)
	assert.True(t, details.Setup[0].Done)
	assert.Contains(t, details.Mounts, sessions.SandboxMount{Purpose: "Worktree", Path: worktree, Access: "write"})

	// The token is where only the agent sees it.
	inspected, err := exec.CommandContext(t.Context(), "docker", "inspect", "minke-s1-g1").CombinedOutput()
	require.NoError(t, err, string(inspected))
	assert.NotContains(t, string(inspected), secret)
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
	assert.Error(t, exec.CommandContext(t.Context(), "docker", "inspect", "minke-s1-g1").Run(), "the old one is gone")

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
	running, err := exec.CommandContext(t.Context(), "docker", "ps", "-q", "--filter", "label=dev.minke.id=s1").Output()
	require.NoError(t, err)
	assert.Empty(t, string(running))
	s = startServerIn(t, appPath, env...)
	s.useContainers(t)
	assert.Equal(t, "twice", ask("echo $FROM_FILE"))
	require.Equal(t, http.StatusNoContent, s.do(t, http.MethodDelete, session+"?worktree=discard", nil, nil).status)
	require.Eventually(t, func() bool {
		left, err := exec.CommandContext(t.Context(), "docker", "ps", "-aq", "--filter", "label=dev.minke.id=s1").Output()
		return err == nil && len(left) == 0
	}, 10*time.Second, 100*time.Millisecond)
}
