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
	addr    string
	stdin   io.WriteCloser
	logFile string
	exited  chan struct{}
	exitErr error
}

// startServer starts minke-api and waits until it is ready. When the test ends,
// the server must stop cleanly. Its log is printed if the test failed.
func startServer(t *testing.T) *server {
	t.Helper()
	require.NoError(t, dependOnSources(), "read sources")
	s := &server{
		logFile: filepath.Join(t.TempDir(), "api.log"),
		exited:  make(chan struct{}),
	}
	cmd := exec.Command(binary, "--allow-origin", origin, "--log-file", s.logFile)
	stderr := new(bytes.Buffer)
	cmd.Stderr = stderr
	var err error
	s.stdin, err = cmd.StdinPipe()
	require.NoError(t, err)
	stdoutReader, stdoutWriter := io.Pipe()
	cmd.Stdout = stdoutWriter
	require.NoError(t, cmd.Start())
	go func() {
		s.exitErr = cmd.Wait()
		_ = stdoutWriter.Close()
		close(s.exited)
	}()
	t.Cleanup(func() {
		s.send(t, `{"event":"shutdown"}`)
		s.waitForCleanExit(t)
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
