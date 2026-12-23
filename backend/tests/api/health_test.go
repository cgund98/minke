package api

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/api/v1/health"
)

func TestHealth(t *testing.T) {
	t.Parallel()
	s := startServer(t)

	got := decode[health.Health](t, s.do(t, http.MethodGet, "/api/v1/health", nil, nil), http.StatusOK)

	require.Equal(t, health.Health{Status: "ok", Version: "dev"}, got)
}
