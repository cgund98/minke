package projects

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	apiv1 "github.com/cgund98/minke/backend/api/v1/projects"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
	sandboxconfig "github.com/cgund98/minke/backend/internal/domain/sandbox/config"
	"github.com/cgund98/minke/backend/internal/domain/skill"
	"github.com/cgund98/minke/backend/internal/presentation/httpapi/problems"
)

func (c *Controller) registerSandboxConfig(api huma.API) {
	const path = "/api/v1/projects/{projectId}/sandbox-config"
	huma.Register(api, huma.Operation{
		OperationID: "get-sandbox-config", Method: http.MethodGet, Path: path,
		Summary: "Read how a project wants its sandboxes, from its .minke/sandbox.toml and the defaults", Tags: []string{"Projects"},
	}, c.SandboxConfig)
	huma.Register(api, huma.Operation{
		OperationID: "change-sandbox-config", Method: http.MethodPut, Path: path,
		Summary:     "Write a project's .minke/sandbox.toml",
		Description: "Values that stay the same keep their lines and comments. Sandboxes get the change when they next start an agent.",
		Tags:        []string{"Projects"},
	}, c.ChangeSandboxConfig)
	huma.Register(api, huma.Operation{
		OperationID: "approve-sandbox-config", Method: http.MethodPost, Path: path + "/approve",
		Summary: "Agree to what a project's .minke/sandbox.toml runs", Tags: []string{"Projects"},
	}, c.ApproveSandboxConfig)

	const defaults = "/api/v1/sandbox-defaults"
	huma.Register(api, huma.Operation{
		OperationID: "get-sandbox-defaults", Method: http.MethodGet, Path: defaults,
		Summary: "Read the user's own defaults for the sandboxes of all projects", Tags: []string{"Projects"},
	}, c.SandboxDefaults)
	huma.Register(api, huma.Operation{
		OperationID: "change-sandbox-defaults", Method: http.MethodPut, Path: defaults,
		Summary: "Write the user's own defaults for the sandboxes of all projects", Tags: []string{"Projects"},
	}, c.ChangeSandboxDefaults)
	huma.Register(api, huma.Operation{
		OperationID: "list-sandbox-runtimes", Method: http.MethodGet, Path: "/api/v1/sandbox-runtimes",
		Summary: "Say what can run sandboxes on this computer now", Tags: []string{"Projects"},
	}, c.SandboxRuntimes)
}

// SandboxConfig handles GET /api/v1/projects/{projectId}/sandbox-config.
func (c *Controller) SandboxConfig(ctx context.Context, in *apiv1.SandboxConfigInput) (*apiv1.SandboxConfigOutput, error) {
	state, err := c.configs.Get(ctx, in.ProjectID)
	if in.Runtime != "" {
		state = state.InRuntime(sandbox.RuntimeName(in.Runtime))
	}
	return c.toSandboxConfig(ctx)(state, err)
}

// ChangeSandboxConfig handles PUT /api/v1/projects/{projectId}/sandbox-config.
func (c *Controller) ChangeSandboxConfig(ctx context.Context, in *apiv1.ChangeSandboxConfigInput) (*apiv1.SandboxConfigOutput, error) {
	s := in.Body.Settings
	return c.toSandboxConfig(ctx)(c.configs.Change(ctx, in.ProjectID, in.Body.ExpectedRevision, sandboxconfig.Settings{
		Image: s.Image, ImageArchive: s.ImageArchive, Runtime: (*sandbox.RuntimeName)(s.Runtime), MemoryMB: s.MemoryMB, CPUs: s.CPUs,
		Setup: s.Setup, Copy: s.Copy, Caches: s.Caches, Env: s.Env, Skills: s.Skills, Agents: s.Agents,
	}))
}

// ApproveSandboxConfig handles POST /api/v1/projects/{projectId}/sandbox-config/approve.
func (c *Controller) ApproveSandboxConfig(ctx context.Context, in *apiv1.ApproveSandboxConfigInput) (*apiv1.SandboxConfigOutput, error) {
	return c.toSandboxConfig(ctx)(c.configs.Approve(ctx, in.ProjectID, in.Body.Revision))
}

func (c *Controller) toSandboxConfig(ctx context.Context) func(sandboxconfig.State, error) (*apiv1.SandboxConfigOutput, error) {
	return func(state sandboxconfig.State, err error) (*apiv1.SandboxConfigOutput, error) {
		if err != nil {
			return nil, problems.From(ctx, err)
		}
		s := state.Settings
		body := apiv1.SandboxConfig{
			Path: state.Path, Exists: state.Exists, Revision: state.Revision, Approved: state.Approved,
			Settings: apiv1.SandboxSettings{
				Image: s.Image, ImageArchive: s.ImageArchive, Runtime: (*string)(s.Runtime), MemoryMB: s.MemoryMB, CPUs: s.CPUs,
				Setup: s.Setup, Copy: s.Copy, Caches: s.Caches, Env: s.Env, Skills: s.Skills, Agents: s.Agents,
			},
			Defaults:            toDefaults(state.Defaults),
			ImageArchiveCommand: c.configs.BuildCommand(state),
			AgentNotes:          toAgentNotes(state.AgentNotes),
		}
		if problem := state.NewSessionProblem(); problem != nil {
			body.Problem = problem.Error()
		}
		if found := state.Config.Archive; found.ID != "" {
			body.ImageArchive = &apiv1.ImageArchive{ID: found.ID, SizeBytes: found.SizeBytes, BuiltAt: found.BuiltAt}
		}
		if state.Invalid == nil {
			c := state.Config
			body.Effective = &apiv1.EffectiveSandboxSettings{
				Image: c.ImageFor(c.Runtime), Runtime: string(c.Runtime), MemoryMB: c.MemoryMB, CPUs: c.CPUs,
				Setup: orEmpty(c.Setup), Copy: orEmpty(c.Copy), Caches: orEmpty(c.Caches), Env: c.Env,
			}
			if body.Effective.Env == nil {
				body.Effective.Env = map[string]string{}
			}
		}
		return &apiv1.SandboxConfigOutput{Body: body}, nil
	}
}

// SandboxDefaults handles GET /api/v1/sandbox-defaults.
func (c *Controller) SandboxDefaults(ctx context.Context, _ *struct{}) (*apiv1.SandboxDefaultsOutput, error) {
	return toDefaultsFile(ctx)(c.configs.Defaults(ctx))
}

// ChangeSandboxDefaults handles PUT /api/v1/sandbox-defaults.
func (c *Controller) ChangeSandboxDefaults(ctx context.Context, in *apiv1.ChangeSandboxDefaultsInput) (*apiv1.SandboxDefaultsOutput, error) {
	s := in.Body.Settings
	return toDefaultsFile(ctx)(c.configs.ChangeDefaults(ctx, in.Body.ExpectedRevision, sandboxconfig.Settings{
		Image: s.Image, Runtime: (*sandbox.RuntimeName)(s.Runtime), MemoryMB: s.MemoryMB, CPUs: s.CPUs,
		Skills: s.Skills, Agents: s.Agents, HostClaudePath: s.HostClaudePath,
	}))
}

func toDefaultsFile(ctx context.Context) func(sandboxconfig.DefaultsState, error) (*apiv1.SandboxDefaultsOutput, error) {
	return func(state sandboxconfig.DefaultsState, err error) (*apiv1.SandboxDefaultsOutput, error) {
		if err != nil {
			return nil, problems.From(ctx, err)
		}
		s := state.Settings
		body := apiv1.SandboxDefaultsFile{
			Path: state.Path, Exists: state.Exists, Revision: state.Revision,
			Settings: apiv1.SandboxDefaultSettings{Image: s.Image, Runtime: (*string)(s.Runtime), MemoryMB: s.MemoryMB, CPUs: s.CPUs, Skills: s.Skills, Agents: s.Agents, HostClaudePath: s.HostClaudePath},
			Defaults: toDefaults(state.BuiltIn), FoundClaudePath: state.FoundClaude, AgentNotes: toAgentNotes(state.AgentNotes),
		}
		if state.Invalid != nil {
			body.Problem = state.Invalid.Error()
		}
		return &apiv1.SandboxDefaultsOutput{Body: body}, nil
	}
}

// SandboxRuntimes handles GET /api/v1/sandbox-runtimes.
func (c *Controller) SandboxRuntimes(context.Context, *struct{}) (*apiv1.SandboxRuntimesOutput, error) {
	all := []apiv1.SandboxRuntime{}
	for name, health := range c.runtimes.Runtimes() {
		all = append(all, apiv1.SandboxRuntime{Runtime: string(name), Available: health.Up, Reason: health.Reason})
	}
	slices.SortFunc(all, func(a, b apiv1.SandboxRuntime) int { return strings.Compare(a.Runtime, b.Runtime) })
	return &apiv1.SandboxRuntimesOutput{Body: apiv1.SandboxRuntimeList{Runtimes: all}}, nil
}

func toDefaults(d sandboxconfig.Defaults) apiv1.SandboxDefaults {
	return apiv1.SandboxDefaults{Image: d.Image, VMImage: d.VMImage, Runtime: string(d.Runtime), MemoryMB: d.MemoryMB, CPUs: d.CPUs}
}

func orEmpty(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}

func toAgentNotes(notes []skill.Note) []apiv1.AgentNote {
	var out []apiv1.AgentNote
	for _, n := range notes {
		out = append(out, apiv1.AgentNote{Entry: n.Entry, FromProject: n.FromProject, Message: n.Message})
	}
	return out
}
