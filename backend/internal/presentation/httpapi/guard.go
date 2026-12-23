package httpapi

import (
	"crypto/subtle"
	"net"
	"net/http"
	"slices"
	"strings"
)

// Guard rejects requests that do not come from Minke's own window. Any web page
// the user visits can send requests to a loopback port, so listening on
// 127.0.0.1 is not enough by itself.
//
//   - Host must be a loopback name, which stops DNS rebinding.
//   - Origin, when present, must be allowed. A request without one must not be
//     marked cross-site by the browser.
//   - The bearer token must match, unless token is empty (development).
func Guard(token string, allowedOrigins []string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !isLoopbackHost(r.Host) {
				http.Error(w, "host not allowed", http.StatusForbidden)
				return
			}

			origin := r.Header.Get("Origin")
			if origin == "" {
				if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
					http.Error(w, "origin not allowed", http.StatusForbidden)
					return
				}
			} else {
				if !slices.Contains(allowedOrigins, origin) {
					http.Error(w, "origin not allowed", http.StatusForbidden)
					return
				}
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Add("Vary", "Origin")
				// A preflight carries no token, and answers nothing but these headers.
				if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
					w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE")
					w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
					w.Header().Set("Access-Control-Max-Age", "600")
					w.WriteHeader(http.StatusNoContent)
					return
				}
			}

			if token != "" {
				got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
				if !ok || subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
					http.Error(w, "missing or wrong token", http.StatusUnauthorized)
					return
				}
			}

			next.ServeHTTP(w, r)
		})
	}
}

func isLoopbackHost(hostport string) bool {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		host = hostport
	}
	return host == "127.0.0.1" || host == "localhost"
}
