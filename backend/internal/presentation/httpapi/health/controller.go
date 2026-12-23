// Package health serves the health endpoint.
package health

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	apiv1 "github.com/cgund98/minke/backend/api/v1/health"
	"github.com/cgund98/minke/backend/internal/domain/events"
	"github.com/cgund98/minke/backend/internal/domain/health"
)

// Controller answers health requests.
type Controller struct {
	version string
	bus     *events.Bus
}

// NewController returns a Controller that reports version, and publishes each
// check on bus.
func NewController(version string, bus *events.Bus) *Controller {
	return &Controller{version: version, bus: bus}
}

// RegisterRoutes registers the health route.
func (c *Controller) RegisterRoutes(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "get-health",
		Method:      http.MethodGet,
		Path:        "/api/v1/health",
		Summary:     "Check that the API is running",
		Tags:        []string{"Health"},
	}, c.Get)
}

// Get handles GET /api/v1/health.
func (c *Controller) Get(_ context.Context, _ *struct{}) (*apiv1.GetOutput, error) {
	c.bus.Publish(health.NewChecked(c.version))
	return &apiv1.GetOutput{Body: apiv1.Health{Status: "ok", Version: c.version}}, nil
}
