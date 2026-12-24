package api

import (
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStopsWhenAsked(t *testing.T) {
	t.Parallel()
	s := startServer(t)

	s.send(t, `{"event":"shutdown"}`)
	s.waitForCleanExit(t)

	log := s.log(t)
	assert.Contains(t, log, "shutdown requested")
	assert.Contains(t, log, "msg=stopped")
}

func TestStopsWhenTheShellIsGone(t *testing.T) {
	t.Parallel()
	s := startServer(t)

	require.NoError(t, s.stdin.Close())
	s.waitForCleanExit(t)

	log := s.log(t)
	assert.Contains(t, log, "stdin closed")
	assert.Contains(t, log, "msg=stopped")
}

func TestKeepsTheTokenOutOfTheLog(t *testing.T) {
	t.Parallel()
	s := startServer(t)

	s.do(t, http.MethodGet, "/api/v1/health?token="+token, nil, nil)
	s.do(t, http.MethodGet, "/api/v1/health", nil, map[string]string{"Authorization": token})

	require.NotContains(t, s.log(t), token)
}

// Browsers open connections ahead of their requests, and may never use them.
func TestShutdownDoesNotWaitForASilentConnection(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	silent, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", s.addr)
	require.NoError(t, err)
	defer func() { _ = silent.Close() }()
	// The answer to a later connection shows that the silent one was accepted.
	require.Equal(t, http.StatusOK, s.do(t, http.MethodGet, "/api/v1/health", nil, nil).status)

	begin := time.Now()
	s.send(t, `{"event":"shutdown"}`)
	s.waitForCleanExit(t)
	assert.Less(t, time.Since(begin), 3*time.Second)
}
