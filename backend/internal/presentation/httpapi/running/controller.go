// Package running serves what quitting would cut off.
package running

import (
	"context"
	"maps"
	"net/http"
	"slices"

	"github.com/danielgtaylor/huma/v2"

	apiv1 "github.com/cgund98/minke/backend/api/v1/running"
	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
	"github.com/cgund98/minke/backend/internal/domain/terminal"
)

// Controller answers what runs in all sessions.
type Controller struct {
	overview  *agent.OverviewService
	sandboxes *sandbox.Service
	terminals *terminal.Service
}

// NewController returns a Controller.
func NewController(overview *agent.OverviewService, sandboxes *sandbox.Service, terminals *terminal.Service) *Controller {
	return &Controller{overview: overview, sandboxes: sandboxes, terminals: terminals}
}

// RegisterRoutes registers the route.
func (c *Controller) RegisterRoutes(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "get-running", Method: http.MethodGet, Path: "/api/v1/running",
		Summary: "What would be cut off if Minke quit now: agents at work, sandboxes that start, and commands in terminals", Tags: []string{"Running"},
	}, c.Get)
}

// Get handles GET /api/v1/running. It answers within about a second.
func (c *Controller) Get(ctx context.Context, _ *struct{}) (*apiv1.Output, error) {
	out := &apiv1.Output{Body: apiv1.Running{Agents: c.overview.WorkingSessions(), Sandboxes: []string{}, Terminals: []apiv1.SessionTerminals{}}}
	for _, id := range c.sandboxes.Starting() {
		if !slices.Contains(out.Body.Agents, id) { // Its agent waits for the sandbox.
			out.Body.Sandboxes = append(out.Body.Sandboxes, id)
		}
	}
	commands := c.terminals.RunningCommands(ctx)
	for _, id := range slices.Sorted(maps.Keys(commands)) {
		out.Body.Terminals = append(out.Body.Terminals, apiv1.SessionTerminals{SessionID: id, Commands: commands[id]})
	}
	return out, nil
}
