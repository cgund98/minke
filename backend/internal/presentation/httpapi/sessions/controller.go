// Package sessions serves the sessions and their sandboxes.
package sessions

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	apiv1 "github.com/cgund98/minke/backend/api/v1/sessions"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
	"github.com/cgund98/minke/backend/internal/domain/session"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
	"github.com/cgund98/minke/backend/internal/presentation/httpapi/problems"
)

// Controller answers requests about sessions.
type Controller struct{ sessions *session.Service }

// NewController returns a Controller.
func NewController(sessions *session.Service) *Controller { return &Controller{sessions: sessions} }

// RegisterRoutes registers the routes.
func (c *Controller) RegisterRoutes(api huma.API) {
	operation := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: "/api/v1/sessions" + path, Summary: summary, Tags: []string{"Sessions"}}
	}
	huma.Register(api, operation("list-sessions", http.MethodGet, "", "List the sessions"), c.List)
	huma.Register(api, operation("add-session", http.MethodPut, "/{sessionId}", "Add a session to a project"), c.Put)
	huma.Register(api, operation("change-session", http.MethodPatch, "/{sessionId}", "Rename a session, or move it to or from the archive"), c.Patch)
	huma.Register(api, operation("delete-session", http.MethodDelete, "/{sessionId}",
		"Stop and forget a session. Its branch and the agent's own files stay"), c.Delete)
	huma.Register(api, operation("restore-worktree", http.MethodPost, "/{sessionId}/worktree/restore",
		"Look at a worktree again, and bring it back if it was deleted. Overwrites nothing"), c.Restore)
	huma.Register(api, operation("get-sandbox", http.MethodGet, "/{sessionId}/sandbox", "Get the state of a sandbox"), c.Sandbox)
	huma.Register(api, operation("control-sandbox", http.MethodPost, "/{sessionId}/sandbox/{command}",
		"Start, stop, or renew a sandbox, and wait for the result"), c.Control)
}

// List handles GET /api/v1/sessions.
func (c *Controller) List(ctx context.Context, _ *struct{}) (*apiv1.ListOutput, error) {
	all, err := c.sessions.Sessions(ctx)
	if err != nil {
		return nil, problems.From(ctx, err)
	}
	list := make([]apiv1.Session, len(all))
	for i, s := range all {
		list[i] = toSession(s)
	}
	return &apiv1.ListOutput{Body: apiv1.SessionList{Sessions: list}}, nil
}

// Put handles PUT /api/v1/sessions/{sessionId}.
func (c *Controller) Put(ctx context.Context, in *apiv1.PutInput) (*apiv1.SessionOutput, error) {
	added, err := c.sessions.Add(ctx, in.SessionID, in.Body.ProjectID, in.Body.Name, in.Body.BaseBranch)
	if err != nil {
		return nil, problems.From(ctx, err)
	}
	return &apiv1.SessionOutput{Body: toSession(c.sessions.Describe(added))}, nil
}

// Patch handles PATCH /api/v1/sessions/{sessionId}.
func (c *Controller) Patch(ctx context.Context, in *apiv1.PatchInput) (*apiv1.SessionOutput, error) {
	changed, err := c.sessions.Change(ctx, in.SessionID, session.Changes(in.Body))
	if err != nil {
		return nil, problems.From(ctx, err)
	}
	return &apiv1.SessionOutput{Body: toSession(c.sessions.Describe(changed))}, nil
}

// Delete handles DELETE /api/v1/sessions/{sessionId}.
func (c *Controller) Delete(ctx context.Context, in *apiv1.DeleteInput) (*struct{}, error) {
	return nil, problems.From(ctx, c.sessions.Delete(ctx, in.SessionID, worktree.Removal(in.Worktree)))
}

// Restore handles POST /api/v1/sessions/{sessionId}/worktree/restore. One that could
// not be restored is not an error of the request: its status says why.
func (c *Controller) Restore(ctx context.Context, in *apiv1.SessionInput) (*apiv1.SessionOutput, error) {
	restored, err := c.sessions.RestoreWorktree(ctx, in.SessionID)
	if err != nil {
		return nil, problems.From(ctx, err)
	}
	return &apiv1.SessionOutput{Body: toSession(restored)}, nil
}

// Sandbox handles GET /api/v1/sessions/{sessionId}/sandbox.
func (c *Controller) Sandbox(ctx context.Context, in *apiv1.SessionInput) (*apiv1.SandboxOutput, error) {
	status, err := c.sessions.SandboxStatus(ctx, in.SessionID)
	if err != nil {
		return nil, problems.From(ctx, err)
	}
	return &apiv1.SandboxOutput{Body: toSandbox(status)}, nil
}

// Control handles POST /api/v1/sessions/{sessionId}/sandbox/{command}. A command
// that failed is not an error of the request: the state says why.
func (c *Controller) Control(ctx context.Context, in *apiv1.SandboxInput) (*apiv1.SandboxOutput, error) {
	err := c.sessions.ControlSandbox(ctx, in.SessionID, sandbox.CommandKind(in.Command))
	var failure *sandbox.Failure
	if err != nil && !errors.As(err, &failure) {
		return nil, problems.From(ctx, err)
	}
	return c.Sandbox(ctx, &in.SessionInput)
}

func toSession(s session.Listed) apiv1.Session {
	return apiv1.Session{
		ID: s.ID, ProjectID: s.ProjectID, Name: s.Name, Folder: s.Folder(), Archived: s.Archived, CreatedAt: s.CreatedAt,
		Branch: s.Worktree.Branch, BaseBranch: s.Worktree.BaseBranch, Worktree: ToWorktreeStatus(s.Overview),
	}
}

// ToWorktreeStatus returns the public form of what is known about a worktree.
func ToWorktreeStatus(o worktree.Overview) apiv1.WorktreeStatus {
	status := apiv1.WorktreeStatus{Condition: string(o.Condition), Failure: o.Failure, NothingLeft: o.NothingLeft}
	if o.Summary != nil {
		summary := apiv1.BranchSummary(*o.Summary)
		status.Summary = &summary
	}
	return status
}

func toSandbox(s sandbox.Status) apiv1.SandboxState {
	state := apiv1.SandboxState{
		Phase: string(s.Phase), Operation: string(s.Operation), Stage: string(s.Stage),
		StopCause: string(s.StopCause), Isolated: s.Isolated,
	}
	if !s.Since.IsZero() {
		state.Since = &s.Since
	}
	if f := s.Failure; f != nil {
		state.Failure = &apiv1.SandboxFailure{Stage: string(f.Stage), Message: f.Message, Log: f.Log, At: f.At}
	}
	return state
}
