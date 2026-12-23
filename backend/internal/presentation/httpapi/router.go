// Package httpapi serves the domain over HTTP on a loopback address.
package httpapi

import (
	"log/slog"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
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

	config := huma.DefaultConfig("Minke API", opts.Version)
	// The default hook adds a "$schema" property to every response.
	config.CreateHooks = nil

	return &Router{mux: mux, api: humachi.New(mux, config)}
}

// API returns the Huma API that controllers register on.
func (r *Router) API() huma.API { return r.api }

// ServeHTTP implements http.Handler.
func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request) { r.mux.ServeHTTP(w, req) }
