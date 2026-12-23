package api

import (
	"net/http"
	"testing"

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
