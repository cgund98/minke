package api

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/api/v1/projects"
	"github.com/cgund98/minke/backend/api/v1/running"
	"github.com/cgund98/minke/backend/api/v1/sessions"
	"github.com/cgund98/minke/backend/api/v1/terminals"
)

func TestDockerTerminals(t *testing.T) {
	image := os.Getenv("MINKE_TEST_DOCKER_IMAGE")
	if image == "" {
		t.Skip("set MINKE_TEST_DOCKER_IMAGE to an image with git")
	}
	t.Cleanup(func() {
		for _, id := range terminalSessions {
			out, _ := exec.Command("docker", "ps", "-aq", "--filter", "label=dev.minke.id="+id).Output() //nolint:gosec,usetesting // The test's context has ended.
			if found := strings.Fields(string(out)); len(found) > 0 {
				_ = exec.Command("docker", append([]string{"rm", "-f"}, found...)...).Run() //nolint:gosec,usetesting // As above.
			}
		}
	})
	testIsolatedTerminals(t, isolatingRuntime{name: "docker", image: image, env: []string{"DOCKER_HOST=" + os.Getenv("DOCKER_HOST")}})
}

func TestMicroVMTerminals(t *testing.T) {
	image := os.Getenv("MINKE_TEST_MICROVM_IMAGE")
	if image == "" {
		t.Skip("set MINKE_TEST_MICROVM_IMAGE to an image with git")
	}
	home, msb := microsandboxProgram(t)
	loadForVMs(t, msb, image)
	t.Cleanup(func() { removeVMs(msb, terminalSessions...) })
	testIsolatedTerminals(t, isolatingRuntime{name: "microvm", image: image, env: []string{"MINKE_MICROSANDBOX_HOME=" + home}})
}

// terminalSessions are the IDs that testIsolatedTerminals uses.
var terminalSessions = []string{"terminals1", "terminals2"}

// Two sessions of one project each run a server on the same port, from a terminal.
func testIsolatedTerminals(t *testing.T, runtime isolatingRuntime) {
	t.Helper()
	ids := terminalSessions
	s := startServerIn(t, t.TempDir(), runtime.env...)
	s.useContainers(t)
	project := s.openProject(t, newRepository(t))
	decode[projects.SandboxConfig](t, s.do(t, http.MethodPut, "/api/v1/projects/"+project.ID+"/sandbox-config",
		projects.SandboxConfigChange{Settings: projects.SandboxSettings{Image: &runtime.image, Runtime: &runtime.name, MemoryMB: new(512), CPUs: new(1)}}, nil), http.StatusOK)

	var shells []*tab
	for _, id := range ids {
		path := "/api/v1/sessions/" + id
		added := decode[sessions.Session](t, s.do(t, http.MethodPut, path, sessions.NewSession{ProjectID: project.ID, Name: id, BaseBranch: "main"}, nil), http.StatusOK)
		state := decode[sessions.SandboxState](t, s.do(t, http.MethodPost, path+"/sandbox/start", nil, nil), http.StatusOK)
		require.Equal(t, "running", state.Phase, "%+v", state.Failure)
		shell := s.openTabAt(t, path+"/terminals/a")
		shells = append(shells, shell)
		assert.Equal(t, "$ ", shell.reads(`^(?:\x1b\[\?2004h)?([^\r\n]*\$ )`), "the prompt does not repeat what the window says")
		shell.types("mkdir -p src/api; cd src/api\r")
		shell.reads(`(src/api \$ )`)
		shell.types("cd /etc\r")
		shell.reads(`(/etc \$ )`)
		shell.types("cd - >/dev/null; cd ../..; echo =$(pwd)=\r")
		assert.Equal(t, added.Folder, shell.reads(`=(/.*)=`))
		shell.types(`perl -e 'use IO::Socket::INET; my $s = IO::Socket::INET->new(Listen => 5, LocalAddr => "127.0.0.1", LocalPort => 5173); print "rea", "dy\n";` +
			` while (my $c = $s->accept) { <$c>; print $c "HTTP/1.0 200 OK\r\n\r\n` + id + `"; close $c }'` + "\r")
		shell.reads(`(ready)`)
	}
	outside := map[int]bool{}
	for _, id := range ids {
		var details sessions.SandboxDetails
		require.Eventually(t, func() bool {
			details = decode[sessions.SandboxDetails](t, s.do(t, http.MethodGet, "/api/v1/sessions/"+id+"/sandbox/details", nil, nil), http.StatusOK)
			return len(details.Ports) == 1
		}, 10*time.Second, 50*time.Millisecond)
		assert.Equal(t, 5173, details.Ports[0].Inside)
		outside[details.Ports[0].Outside] = true
		reached, err := http.Get(fmt.Sprint("http://127.0.0.1:", details.Ports[0].Outside)) //nolint:noctx // A test.
		require.NoError(t, err)
		body, err := io.ReadAll(reached.Body)
		require.NoError(t, err)
		require.NoError(t, reached.Body.Close())
		assert.Equal(t, id, string(body))
	}
	assert.Len(t, outside, 2)
	busy := s.running(t)
	assert.Equal(t, []running.SessionTerminals{{SessionID: ids[0], Commands: 1}, {SessionID: ids[1], Commands: 1}}, busy.Terminals)

	// Ctrl+C reaches the server, and typing is quick here too.
	shell := shells[0]
	shell.types("\x03")
	shell.types("echo $((40+2)); cat\r")
	shell.reads(`(42)\r\n`)
	var delays []time.Duration
	for range 50 {
		begin := time.Now()
		shell.types("x")
		shell.reads(`(x)`)
		delays = append(delays, time.Since(begin))
	}
	slices.Sort(delays)
	t.Logf("a key comes back after %s, and the slowest of 20 after %s", delays[25], delays[47])
	assert.Less(t, delays[25], 100*time.Millisecond)
	shell.types("\r\x04")
	require.Eventually(t, func() bool {
		busy := s.running(t)
		return len(busy.Terminals) == 1 && busy.Terminals[0].SessionID == ids[1]
	}, 5*time.Second, 50*time.Millisecond)
	shell.types("exit 3\r")
	assert.Equal(t, terminals.TerminalEnded{Reason: "exited", ExitCode: new(3)}, shell.ends())

	begin := time.Now()
	s.send(t, `{"event":"shutdown"}`)
	s.waitForCleanExit(t)
	assert.Less(t, time.Since(begin), 5*time.Second)
}
