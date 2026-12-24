package api

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/api/v1/projects"
	"github.com/cgund98/minke/backend/api/v1/running"
	"github.com/cgund98/minke/backend/api/v1/sessions"
)

func (s *server) running(t *testing.T) running.Running {
	t.Helper()
	return decode[running.Running](t, s.do(t, http.MethodGet, "/api/v1/running", nil, nil), http.StatusOK)
}

func TestRunning(t *testing.T) {
	t.Parallel()
	s, _ := startTerminalServer(t)
	nothing := running.Running{Agents: []string{}, Sandboxes: []string{}, Terminals: []running.SessionTerminals{}}
	assert.Equal(t, nothing, s.running(t))

	s.control(t, "start")
	first, second := s.openTab(t, "first"), s.openTab(t, "second")
	first.reads(`(\$)`)
	second.reads(`(\$)`)
	assert.Equal(t, nothing, s.running(t), "a shell at its prompt is nothing to lose")
	first.types("sleep 100\r")
	second.types("sleep 100\r")
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		assert.Equal(c, []running.SessionTerminals{{SessionID: "s1", Commands: 2}}, s.running(t).Terminals)
	}, 5*time.Second, 20*time.Millisecond)
	// A command that has only just begun may miss Ctrl+C, in any terminal. So press it again.
	ends := func(p *tab, left int) {
		t.Helper()
		require.Eventually(t, func() bool {
			p.types("\x03")
			count := 0
			for _, busy := range s.running(t).Terminals {
				count += busy.Commands
			}
			return count == left
		}, 10*time.Second, 50*time.Millisecond)
	}
	ends(first, 1)
	ends(second, 0)

	w := s.openWindow(t)
	s.sendMessage(t, "ask")
	w.untilStatus("needs_you")
	assert.Equal(t, []string{"s1"}, s.running(t).Agents)
}

// Only containers have a setup. This one says when it has begun, and waits to be let go on.
func TestDockerSandboxThatIsSetUpIsRunning(t *testing.T) {
	image := os.Getenv("MINKE_TEST_DOCKER_IMAGE")
	if image == "" {
		t.Skip("set MINKE_TEST_DOCKER_IMAGE to an image with git")
	}
	const id = "setup1"
	s := startServerIn(t, t.TempDir(), "DOCKER_HOST="+os.Getenv("DOCKER_HOST"))
	s.useContainers(t)
	t.Cleanup(func() {
		out, _ := exec.Command("docker", "ps", "-aq", "--filter", "label=dev.minke.id="+id).Output() //nolint:usetesting // The test's context has ended.
		if found := strings.Fields(string(out)); len(found) > 0 {
			_ = exec.Command("docker", append([]string{"rm", "-f"}, found...)...).Run() //nolint:gosec,usetesting // As above.
		}
	})
	project := s.openProject(t, newRepository(t))
	settings := projects.SandboxSettings{
		Image: &image, MemoryMB: new(512), CPUs: new(1),
		Setup: []string{"touch begun; until [ -e go-on ]; do sleep 0.1; done"},
	}
	decode[projects.SandboxConfig](t, s.do(t, http.MethodPut, "/api/v1/projects/"+project.ID+"/sandbox-config",
		projects.SandboxConfigChange{Settings: settings}, nil), http.StatusOK)
	path := "/api/v1/sessions/" + id
	added := decode[sessions.Session](t, s.do(t, http.MethodPut, path, sessions.NewSession{ProjectID: project.ID, Name: id, BaseBranch: "main"}, nil), http.StatusOK)

	started := make(chan error, 1)
	go func() {
		request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+s.addr+path+"/sandbox/start", nil)
		if err != nil {
			started <- err
			return
		}
		request.Header.Set("Authorization", "Bearer "+token)
		response, err := http.DefaultClient.Do(request)
		if err == nil {
			err = response.Body.Close()
		}
		started <- err
	}()
	require.Eventually(t, func() bool {
		_, err := os.Stat(filepath.Join(added.Folder, "begun"))
		return err == nil
	}, 30*time.Second, 50*time.Millisecond)
	assert.Equal(t, running.Running{Agents: []string{}, Sandboxes: []string{id}, Terminals: []running.SessionTerminals{}}, s.running(t))

	require.NoError(t, os.WriteFile(filepath.Join(added.Folder, "go-on"), nil, 0o600))
	require.NoError(t, <-started)
	assert.Empty(t, s.running(t).Sandboxes)
}
