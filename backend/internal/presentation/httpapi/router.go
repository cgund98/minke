// Package httpapi serves the domain over HTTP on a loopback address.
package httpapi

import (
	"log/slog"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"

	"github.com/cgund98/minke/backend/internal/presentation/httpapi/problems"
)

// Options configures the router.
type Options struct {
	Logger *slog.Logger
	// Version is the version of the binary.
	Version string
	// Token is what every request must carry. Empty turns the check off.
	Token string
	// AllowedOrigins are the page origins that may call the API.
	AllowedOrigins []string
}

// Router is a Chi router with a Huma API mounted on it.
type Router struct {
	mux *chi.Mux
	api huma.API
}

// NewRouter creates a router with the logging and guard middleware.
func NewRouter(opts Options) *Router {
	mux := chi.NewRouter()
	mux.Use(RequestLogger(opts.Logger), Guard(opts.Token, opts.AllowedOrigins))

	mux.NotFound(func(w http.ResponseWriter, r *http.Request) {
		problems.Write(w, r, http.StatusNotFound, "there is nothing at this path")
	})
	mux.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
			if mux.Match(chi.NewRouteContext(), method, r.URL.Path) {
				w.Header().Add("Allow", method)
			}
		}
		problems.Write(w, r, http.StatusMethodNotAllowed, "this path does not support "+r.Method)
	})

	config := huma.DefaultConfig("Minke API", opts.Version)
	// The default hook adds a "$schema" property to every response.
	config.CreateHooks = nil
	config.Transformers = append(config.Transformers, problems.AddInstance)

	return &Router{mux: mux, api: humachi.New(mux, config)}
}

// API returns the Huma API that controllers register on.
func (r *Router) API() huma.API { return r.api }

// ServeHTTP implements http.Handler.
func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request) { r.mux.ServeHTTP(w, req) }
