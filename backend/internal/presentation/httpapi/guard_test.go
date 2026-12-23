package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGuard(t *testing.T) {
	const (
		token  = "0123456789abcdef0123456789abcdef"
		origin = "tauri://localhost"
	)
	auth := map[string]string{"Authorization": "Bearer " + token}

	tests := map[string]struct {
		noToken bool // the API runs in development
		method  string
		host    string
		headers map[string]string
		want    int
	}{
		"token":            {headers: auth, want: http.StatusOK},
		"no token":         {want: http.StatusUnauthorized},
		"wrong token":      {headers: map[string]string{"Authorization": "Bearer nope"}, want: http.StatusUnauthorized},
		"bare token":       {headers: map[string]string{"Authorization": token}, want: http.StatusUnauthorized},
		"allowed origin":   {headers: map[string]string{"Authorization": "Bearer " + token, "Origin": origin}, want: http.StatusOK},
		"other origin":     {headers: map[string]string{"Authorization": "Bearer " + token, "Origin": "https://evil.example"}, want: http.StatusForbidden},
		"null origin":      {headers: map[string]string{"Authorization": "Bearer " + token, "Origin": "null"}, want: http.StatusForbidden},
		"rebound host":     {host: "evil.example:1441", headers: auth, want: http.StatusForbidden},
		"lookalike host":   {host: "127.0.0.1.evil.example", headers: auth, want: http.StatusForbidden},
		"preflight":        {method: http.MethodOptions, headers: map[string]string{"Origin": origin, "Access-Control-Request-Method": "GET"}, want: http.StatusNoContent},
		"other preflight":  {method: http.MethodOptions, headers: map[string]string{"Origin": "https://evil.example", "Access-Control-Request-Method": "GET"}, want: http.StatusForbidden},
		"plain OPTIONS":    {method: http.MethodOptions, headers: map[string]string{"Origin": origin}, want: http.StatusUnauthorized},
		"dev":              {noToken: true, want: http.StatusOK},
		"dev same origin":  {noToken: true, headers: map[string]string{"Sec-Fetch-Site": "same-origin"}, want: http.StatusOK},
		"dev image tag":    {noToken: true, headers: map[string]string{"Sec-Fetch-Site": "cross-site"}, want: http.StatusForbidden},
		"dev other origin": {noToken: true, headers: map[string]string{"Origin": "http://localhost:3000"}, want: http.StatusForbidden},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			method, host, want := tt.method, tt.host, token
			if method == "" {
				method = http.MethodGet
			}
			if host == "" {
				host = "127.0.0.1:1441"
			}
			if tt.noToken {
				want = ""
			}
			req := httptest.NewRequest(method, "/api/v1/health", nil)
			req.Host = host
			for key, value := range tt.headers {
				req.Header.Set(key, value)
			}
			rec := httptest.NewRecorder()
			ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })

			Guard(want, []string{origin})(ok).ServeHTTP(rec, req)

			require.Equal(t, tt.want, rec.Code, rec.Body)
		})
	}
}
