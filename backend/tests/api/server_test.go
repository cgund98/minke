package api

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	token  = "0123456789abcdef0123456789abcdef"
	origin = "tauri://localhost"
)

// server is one running minke-api with files of its own, so tests can run in
// parallel.
type server struct {
	addr string
	// defaultsFile has the user's defaults for sandboxes.
	defaultsFile string
	stdin        io.WriteCloser
	logFile      string
	process      *os.Process
	exited       chan struct{}
	exitErr      error
	killed       bool // By the test. Then it cannot exit cleanly.
}

// kill ends the server as a crash does: it cannot clean up.
func (s *server) kill(t *testing.T) {
	t.Helper()
	s.killed = true
	require.NoError(t, s.process.Kill())
	<-s.exited
}

// startServer starts minke-api with files of its own and waits until it is ready.
// When the test ends, the server must stop cleanly. Its log is printed if the test
// failed.
func startServer(t *testing.T) *server {
	t.Helper()
	return startServerIn(t, t.TempDir())
}

// startServerIn is startServer with the files that an earlier server left in
// appPath, and with more variables.
func startServerIn(t *testing.T, appPath string, env ...string) *server {
	t.Helper()
	require.NoError(t, dependOnSources(), "read sources")
	s := &server{
		logFile:      filepath.Join(t.TempDir(), "api.log"),
		exited:       make(chan struct{}),
		defaultsFile: filepath.Join(appPath, "sandbox.toml"),
	}
	// Most tests need no container.
	require.NoError(t, os.MkdirAll(appPath, 0o700))
	require.NoError(t, os.WriteFile(s.defaultsFile, []byte("runtime = 'host'\n"), 0o600))
	// Never the one of who runs the tests, which is used when none is named.
	tokenFile := filepath.Join(appPath, "claude-token")
	require.NoError(t, os.WriteFile(tokenFile, []byte("made-up"), 0o600))
	return s.start(t, append([]string{
		"MINKE_CLAUDE_TOKEN_FILE=" + tokenFile,
		fakeClaudeVariable + "=1", "CLAUDE_CONFIG_DIR=" + filepath.Join(appPath, "claude"),
		fakeGHVariable + "=" + filepath.Join(appPath, "host.json"),
		// The tests that need Docker say so.
		"DOCKER_HOST=unix:///minke-test/none.sock",
		// So do those that need VMs.
		"MINKE_MICROSANDBOX_HOME=/minke-test/none",
	}, env...), appPath)
}

// useContainers takes the user's defaults away. Minke's own are a container.
func (s *server) useContainers(t *testing.T) {
	t.Helper()
	require.NoError(t, os.Remove(s.defaultsFile))
}

func (s *server) start(t *testing.T, env []string, appPath string) *server {
	t.Helper()
	cmd := exec.Command(binary, "--allow-origin", origin, "--log-file", s.logFile,
		"--app-path", appPath, "--claude-command", os.Args[0], "--gh-command", os.Args[0])
	cmd.Env = append(os.Environ(), env...)
	stderr := new(bytes.Buffer)
	cmd.Stderr = stderr
	var err error
	s.stdin, err = cmd.StdinPipe()
	require.NoError(t, err)
	stdoutReader, stdoutWriter := io.Pipe()
	cmd.Stdout = stdoutWriter
	require.NoError(t, cmd.Start())
	s.process = cmd.Process
	go func() {
		s.exitErr = cmd.Wait()
		_ = stdoutWriter.Close()
		close(s.exited)
	}()
	t.Cleanup(func() {
		if !s.killed {
			s.send(t, `{"event":"shutdown"}`)
			s.waitForCleanExit(t)
		}
		_ = cmd.Process.Kill()
		<-s.exited
		if t.Failed() {
			t.Logf("minke-api wrote:\n%s", stderr)
		}
	})

	s.send(t, `{"token":"`+token+`"}`)
	line, err := bufio.NewReader(stdoutReader).ReadBytes('\n')
	require.NoError(t, err, "no ready line")
	var ready struct{ Event, Addr string }
	require.NoError(t, json.Unmarshal(line, &ready), string(line))
	require.Equal(t, "ready", ready.Event)
	s.addr = ready.Addr
	return s
}

// send writes one line of the shell's protocol. The process may have exited.
func (s *server) send(t *testing.T, line string) {
	t.Helper()
	select {
	case <-s.exited:
	default:
		if _, err := io.WriteString(s.stdin, line+"\n"); err != nil {
			t.Logf("write to minke-api: %v", err)
		}
	}
}

func (s *server) waitForCleanExit(t *testing.T) {
	t.Helper()
	select {
	case <-s.exited:
		assert.NoError(t, s.exitErr, "minke-api exit")
	case <-time.After(10 * time.Second):
		assert.Fail(t, "minke-api did not stop")
	}
}

func (s *server) log(t *testing.T) string {
	t.Helper()
	log, err := os.ReadFile(s.logFile)
	require.NoError(t, err)
	return string(log)
}

// response is an answer whose body has been read.
type response struct {
	status int
	header http.Header
	body   []byte
}

// do sends a request with the token. A nil body sends none, and header values
// replace the defaults; an empty value removes one.
func (s *server) do(t *testing.T, method, path string, body any, header map[string]string) response {
	t.Helper()
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		require.NoError(t, err)
		reader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, "http://"+s.addr+path, reader)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for name, value := range header {
		switch {
		case strings.EqualFold(name, "Host"):
			req.Host = value
		case value == "":
			req.Header.Del(name)
		default:
			req.Header.Set(name, value)
		}
	}

	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = res.Body.Close() }()
	content, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	return response{status: res.StatusCode, header: res.Header, body: content}
}

// requireProblem checks that an error has the form of RFC 9457. An empty type
// means that the status says it all.
func requireProblem(t *testing.T, res response, status int, problemType string) huma.ErrorModel {
	t.Helper()
	require.Equal(t, "application/problem+json", res.header.Get("Content-Type"), string(res.body))
	problem := decode[huma.ErrorModel](t, res, status)
	assert.Equal(t, status, problem.Status)
	assert.Equal(t, problemType, problem.Type)
	assert.NotEmpty(t, problem.Detail)
	assert.Regexp(t, "^urn:uuid:[0-9a-f-]{36}$", problem.Instance)
	if problemType == "" {
		assert.Equal(t, http.StatusText(status), problem.Title)
	} else {
		assert.NotEmpty(t, problem.Title)
	}
	return problem
}

// decode checks the status and reads the JSON body. Unknown fields are an error,
// so a type in api/v1 cannot fall behind what the API sends.
func decode[T any](t *testing.T, res response, status int) T {
	t.Helper()
	var value T
	require.Equal(t, status, res.status, string(res.body))
	decoder := json.NewDecoder(bytes.NewReader(res.body))
	decoder.DisallowUnknownFields()
	require.NoError(t, decoder.Decode(&value), string(res.body))
	return value
}
