// Package projects serves the projects.
package projects

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	apiv1 "github.com/cgund98/minke/backend/api/v1/projects"
	"github.com/cgund98/minke/backend/internal/domain/project"
	"github.com/cgund98/minke/backend/internal/presentation/httpapi/problems"
)

// Controller answers requests about projects.
type Controller struct{ projects *project.Service }

// NewController returns a Controller.
func NewController(projects *project.Service) *Controller { return &Controller{projects: projects} }

// RegisterRoutes registers the routes.
func (c *Controller) RegisterRoutes(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "list-projects", Method: http.MethodGet, Path: "/api/v1/projects",
		Summary: "List the projects, the most recently used first", Tags: []string{"Projects"},
	}, c.List)
	huma.Register(api, huma.Operation{
		OperationID: "open-project", Method: http.MethodPost, Path: "/api/v1/projects",
		Summary: "Open a Git repository as a project. One that is a project already is returned", Tags: []string{"Projects"},
	}, c.Open)
}

// List handles GET /api/v1/projects.
func (c *Controller) List(ctx context.Context, _ *struct{}) (*apiv1.ListOutput, error) {
	all, err := c.projects.Projects(ctx)
	if err != nil {
		return nil, problems.From(ctx, err)
	}
	list := make([]apiv1.Project, len(all))
	for i, p := range all {
		list[i] = toProject(p)
	}
	return &apiv1.ListOutput{Body: apiv1.ProjectList{Projects: list}}, nil
}

// Open handles POST /api/v1/projects.
func (c *Controller) Open(ctx context.Context, in *apiv1.OpenInput) (*apiv1.ProjectOutput, error) {
	opened, err := c.projects.Open(ctx, in.Body.Folder)
	if err != nil {
		return nil, problems.From(ctx, err)
	}
	return &apiv1.ProjectOutput{Body: toProject(opened)}, nil
}

func toProject(p project.Project) apiv1.Project {
	return apiv1.Project{ID: p.ID, Name: p.Name(), Folder: p.Folder, CreatedAt: p.CreatedAt, LastUsedAt: p.LastUsedAt}
}
