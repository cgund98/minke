// Package bootstrap is the composition root: it builds the adapters, services,
// and routes that minke-api serves and export-openapi describes.
package bootstrap

import (
	"github.com/cgund98/minke/backend/internal/domain/events"
	"github.com/cgund98/minke/backend/internal/presentation/httpapi"
	eventsapi "github.com/cgund98/minke/backend/internal/presentation/httpapi/events"
	"github.com/cgund98/minke/backend/internal/presentation/httpapi/health"
)

// NewRouter returns the router with every route registered.
func NewRouter(opts httpapi.Options) *httpapi.Router {
	router := httpapi.NewRouter(opts)
	bus := events.NewBus()
	eventsapi.NewController(bus).RegisterRoutes(router.API())
	health.NewController(opts.Version, bus).RegisterRoutes(router.API())
	return router
}
