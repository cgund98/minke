package httpapi

import (
	"log/slog"
	"net/http"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"

	"github.com/cgund98/minke/backend/internal/observability"
	"github.com/cgund98/minke/backend/internal/presentation/httpapi/problems"
)

// isTyping is true for the requests that a terminal sends all the time.
func isTyping(requested string) bool {
	return strings.Contains(requested, "/terminals/") && slices.Contains([]string{"input", "size", "drawn"}, path.Base(requested))
}

// RequestLogger logs each request and puts a logger with its ID on the context.
// It logs the path without the query, which may carry private values. A GET that had
// nothing new to answer is left to the debug level: windows ask every few seconds. So is
// what a terminal sends with each key.
func RequestLogger(root *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			id := uuid.NewString()
			logger := root.With("request_id", id)
			r = r.WithContext(problems.WithRequestID(observability.SetLoggerOnContext(r.Context(), logger), id))
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)

			next.ServeHTTP(ww, r)

			level := slog.LevelInfo
			if ww.Status() == http.StatusNoContent && (r.Method == http.MethodGet || isTyping(r.URL.Path)) {
				level = slog.LevelDebug
			}
			logger.Log(r.Context(), level, "request",
				"method", r.Method,
				"path", r.URL.Path,
				"status", ww.Status(),
				"duration_ms", time.Since(start).Milliseconds(),
			)
		})
	}
}
