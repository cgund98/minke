package api

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// The rules have a unit test beside httpapi.Guard. These requests show that the
// guard is in front of the real routes.
func TestAccess(t *testing.T) {
	t.Parallel()
	s := startServer(t)

	tests := map[string]struct {
		method, path string
		header       map[string]string
		want         int
	}{
		"no token":           {path: "/api/v1/health", header: map[string]string{"Authorization": ""}, want: http.StatusUnauthorized},
		"wrong token":        {path: "/api/v1/health", header: map[string]string{"Authorization": "Bearer nope"}, want: http.StatusUnauthorized},
		"another website":    {path: "/api/v1/health", header: map[string]string{"Origin": "https://evil.example"}, want: http.StatusForbidden},
		"rebound host":       {path: "/api/v1/health", header: map[string]string{"Host": "evil.example"}, want: http.StatusForbidden},
		"document, no token": {path: "/openapi.json", header: map[string]string{"Authorization": ""}, want: http.StatusUnauthorized},
		"unknown, no token":  {path: "/nope", header: map[string]string{"Authorization": ""}, want: http.StatusUnauthorized},
		"unknown":            {path: "/nope", want: http.StatusNotFound},
		"another method":     {method: http.MethodPost, path: "/api/v1/health", want: http.StatusMethodNotAllowed},
		"Minke's window":     {path: "/api/v1/health", header: map[string]string{"Origin": origin}, want: http.StatusOK},
		"its preflight": {
			method: http.MethodOptions, path: "/api/v1/health",
			header: map[string]string{"Authorization": "", "Origin": origin, "Access-Control-Request-Method": "GET"},
			want:   http.StatusNoContent,
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			method := tt.method
			if method == "" {
				method = http.MethodGet
			}
			res := s.do(t, method, tt.path, nil, tt.header)
			require.Equal(t, tt.want, res.status, string(res.body))
			if tt.want >= http.StatusBadRequest {
				requireProblem(t, res, tt.want, "")
			}
		})
	}
}

func TestProblemsNameTheRequestInTheLog(t *testing.T) {
	t.Parallel()
	s := startServer(t)

	res := s.do(t, http.MethodPost, "/api/v1/sessions", nil, nil)

	problem := requireProblem(t, res, http.StatusMethodNotAllowed, "")
	require.Equal(t, []string{http.MethodGet}, res.header.Values("Allow"))
	require.Eventually(t, func() bool {
		return strings.Contains(s.log(t), "request_id="+strings.TrimPrefix(problem.Instance, "urn:uuid:"))
	}, 5*time.Second, 10*time.Millisecond, "the line is written after the answer")
}
