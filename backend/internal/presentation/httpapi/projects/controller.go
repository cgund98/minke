// Package projects serves the projects.
package projects

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	apiv1 "github.com/cgund98/minke/backend/api/v1/projects"
	"github.com/cgund98/minke/backend/internal/domain/project"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
	sandboxconfig "github.com/cgund98/minke/backend/internal/domain/sandbox/config"
	"github.com/cgund98/minke/backend/internal/presentation/httpapi/problems"
)

// Controller answers requests about projects.
type Controller struct {
	projects *project.Service
	branches BranchLister
	configs  *sandboxconfig.Service
	runtimes SandboxRuntimes
}

// BranchLister lists the branches that a session can start from.
type BranchLister interface {
	Branches(ctx context.Context, projectID string) (names []string, byDefault string, err error)
}

// SandboxRuntimes knows what can run sandboxes on this computer.
type SandboxRuntimes interface {
	Runtimes() map[sandbox.RuntimeName]sandbox.Health
}

// NewController returns a Controller.
func NewController(projects *project.Service, branches BranchLister, configs *sandboxconfig.Service, runtimes SandboxRuntimes) *Controller {
	return &Controller{projects: projects, branches: branches, configs: configs, runtimes: runtimes}
}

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
	huma.Register(api, huma.Operation{
		OperationID: "list-branches", Method: http.MethodGet, Path: "/api/v1/projects/{projectId}/branches",
		Summary: "List the local branches of a project, the one with the newest commit first", Tags: []string{"Projects"},
	}, c.ListBranches)
	c.registerSandboxConfig(api)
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

// ListBranches handles GET /api/v1/projects/{projectId}/branches.
func (c *Controller) ListBranches(ctx context.Context, in *apiv1.ProjectInput) (*apiv1.BranchListOutput, error) {
	names, byDefault, err := c.branches.Branches(ctx, in.ProjectID)
	if err != nil {
		return nil, problems.From(ctx, err)
	}
	if names == nil {
		names = []string{}
	}
	return &apiv1.BranchListOutput{Body: apiv1.BranchList{Branches: names, Default: byDefault}}, nil
}

func toProject(p project.Project) apiv1.Project {
	return apiv1.Project{ID: p.ID, Name: p.Name(), Folder: p.Folder, CreatedAt: p.CreatedAt, LastUsedAt: p.LastUsedAt}
}
