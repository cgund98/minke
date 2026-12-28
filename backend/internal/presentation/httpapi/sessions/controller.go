// Package sessions serves the sessions and their sandboxes.
package sessions

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	apiv1 "github.com/cgund98/minke/backend/api/v1/sessions"
	skillsv1 "github.com/cgund98/minke/backend/api/v1/skills"
	"github.com/cgund98/minke/backend/internal/domain/codereview"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
	"github.com/cgund98/minke/backend/internal/domain/session"
	"github.com/cgund98/minke/backend/internal/domain/terminal"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
	"github.com/cgund98/minke/backend/internal/presentation/httpapi/problems"
)

// Controller answers requests about sessions.
type Controller struct {
	sessions  *session.Service
	reviews   *codereview.Service
	terminals *terminal.Service
}

// NewController returns a Controller.
func NewController(sessions *session.Service, reviews *codereview.Service, terminals *terminal.Service) *Controller {
	return &Controller{sessions: sessions, reviews: reviews, terminals: terminals}
}

// RegisterRoutes registers the routes.
func (c *Controller) RegisterRoutes(api huma.API) {
	operation := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: "/api/v1/sessions" + path, Summary: summary, Tags: []string{"Sessions"}}
	}
	huma.Register(api, operation("list-sessions", http.MethodGet, "", "List the sessions"), c.List)
	huma.Register(api, operation("add-session", http.MethodPut, "/{sessionId}", "Add a session to a project"), c.Put)
	huma.Register(api, operation("change-session", http.MethodPatch, "/{sessionId}", "Rename a session, or move it to or from the archive"), c.Patch)
	deleting := operation("delete-session", http.MethodDelete, "/{sessionId}",
		"Begin to delete a session, or go on with it. Its branch and the agent's own files stay")
	deleting.DefaultStatus = http.StatusAccepted
	huma.Register(api, deleting, c.Delete)
	huma.Register(api, operation("cancel-deletion", http.MethodPost, "/{sessionId}/deletion/cancel",
		"Keep a session after all, if nothing of it is deleted yet"), c.CancelDeletion)
	huma.Register(api, operation("restore-worktree", http.MethodPost, "/{sessionId}/worktree/restore",
		"Look at a worktree again, and bring it back if it was deleted. Overwrites nothing"), c.Restore)
	huma.Register(api, operation("get-sandbox", http.MethodGet, "/{sessionId}/sandbox", "Get the state of a sandbox"), c.Sandbox)
	huma.Register(api, operation("get-sandbox-details", http.MethodGet, "/{sessionId}/sandbox/details",
		"Measure a sandbox, and open its servers on this computer"), c.SandboxDetails)
	huma.Register(api, operation("list-session-skills", http.MethodGet, "/{sessionId}/skills",
		"List the skills that a message can ask for, and which of them the sandbox has"), c.Skills)
	huma.Register(api, operation("get-skill-file", http.MethodGet, "/{sessionId}/skills/{name}/file",
		"Read the SKILL.md of a skill of the session"), c.SkillFile)
	huma.Register(api, huma.Operation{
		OperationID: "list-project-skills", Method: http.MethodGet, Path: "/api/v1/projects/{projectId}/skills", Tags: []string{"Projects"},
		Summary: "List the skills that sessions of a project can ask for",
	}, c.ProjectSkills)
	huma.Register(api, operation("control-sandbox", http.MethodPost, "/{sessionId}/sandbox/{command}",
		"Start, stop, or renew a sandbox, and wait for the result"), c.Control)
	huma.Register(api, operation("change-sandbox-runtime", http.MethodPut, "/{sessionId}/sandbox/runtime",
		"Give a session a sandbox of another kind, and wait until it runs. The worktree and the conversation stay"), c.SwitchSandbox)
}

// List handles GET /api/v1/sessions.
func (c *Controller) List(ctx context.Context, _ *struct{}) (*apiv1.ListOutput, error) {
	all, err := c.sessions.Sessions(ctx)
	if err != nil {
		return nil, problems.From(ctx, err)
	}
	list := make([]apiv1.Session, len(all))
	for i, s := range all {
		list[i] = c.toSession(s)
	}
	return &apiv1.ListOutput{Body: apiv1.SessionList{Sessions: list}}, nil
}

// Put handles PUT /api/v1/sessions/{sessionId}.
func (c *Controller) Put(ctx context.Context, in *apiv1.PutInput) (*apiv1.SessionOutput, error) {
	added, err := c.sessions.Add(ctx, session.NewSession{
		ID: in.SessionID, ProjectID: in.Body.ProjectID, Name: in.Body.Name, BaseBranch: in.Body.BaseBranch,
		Runtime: sandbox.RuntimeName(in.Body.Runtime), InProject: in.Body.Location == locationProject,
	})
	if err != nil {
		return nil, problems.From(ctx, err)
	}
	return &apiv1.SessionOutput{Body: c.toSession(c.sessions.Describe(added))}, nil
}

// Patch handles PATCH /api/v1/sessions/{sessionId}.
func (c *Controller) Patch(ctx context.Context, in *apiv1.PatchInput) (*apiv1.SessionOutput, error) {
	changed, err := c.sessions.Change(ctx, in.SessionID, session.Changes(in.Body))
	if err != nil {
		return nil, problems.From(ctx, err)
	}
	return &apiv1.SessionOutput{Body: c.toSession(c.sessions.Describe(changed))}, nil
}

// Delete handles DELETE /api/v1/sessions/{sessionId}.
func (c *Controller) Delete(ctx context.Context, in *apiv1.DeleteInput) (*struct{}, error) {
	return nil, problems.From(ctx, c.sessions.Delete(ctx, in.SessionID, worktree.Removal(in.Worktree)))
}

// CancelDeletion handles POST /api/v1/sessions/{sessionId}/deletion/cancel.
func (c *Controller) CancelDeletion(ctx context.Context, in *apiv1.SessionInput) (*struct{}, error) {
	return nil, problems.From(ctx, c.sessions.CancelDeletion(ctx, in.SessionID))
}

// Restore handles POST /api/v1/sessions/{sessionId}/worktree/restore. One that could
// not be restored is not an error of the request: its status says why.
func (c *Controller) Restore(ctx context.Context, in *apiv1.SessionInput) (*apiv1.SessionOutput, error) {
	restored, err := c.sessions.RestoreWorktree(ctx, in.SessionID)
	if err != nil {
		return nil, problems.From(ctx, err)
	}
	return &apiv1.SessionOutput{Body: c.toSession(restored)}, nil
}

// Sandbox handles GET /api/v1/sessions/{sessionId}/sandbox.
func (c *Controller) Sandbox(ctx context.Context, in *apiv1.SessionInput) (*apiv1.SandboxOutput, error) {
	status, err := c.sessions.SandboxStatus(ctx, in.SessionID)
	if err != nil {
		return nil, problems.From(ctx, err)
	}
	return &apiv1.SandboxOutput{Body: ToSandboxState(status)}, nil
}

// SandboxDetails handles GET /api/v1/sessions/{sessionId}/sandbox/details.
func (c *Controller) SandboxDetails(ctx context.Context, in *apiv1.SessionInput) (*apiv1.SandboxDetailsOutput, error) {
	details, err := c.sessions.SandboxDetails(ctx, in.SessionID)
	if err != nil {
		return nil, problems.From(ctx, err)
	}
	return &apiv1.SandboxDetailsOutput{Body: toSandboxDetails(details)}, nil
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

// SwitchSandbox handles PUT /api/v1/sessions/{sessionId}/sandbox/runtime. When the session
// has moved and the new sandbox does not work, the state says why, as for Control.
func (c *Controller) SwitchSandbox(ctx context.Context, in *apiv1.SandboxRuntimeInput) (*apiv1.SandboxOutput, error) {
	err := c.sessions.SwitchSandbox(ctx, in.SessionID, sandbox.RuntimeName(in.Body.Runtime))
	var kept *session.SwitchError
	var failure *sandbox.Failure
	if err != nil && (errors.As(err, &kept) || !errors.As(err, &failure)) {
		return nil, problems.From(ctx, err)
	}
	return c.Sandbox(ctx, &in.SessionInput)
}

func (c *Controller) toSession(s session.Listed) apiv1.Session {
	terminals := []apiv1.SessionTerminal{}
	for _, t := range c.terminals.List(s.ID) {
		terminals = append(terminals, apiv1.SessionTerminal(t))
	}
	session := apiv1.Session{
		ID: s.ID, ProjectID: s.ProjectID, Name: s.Name, Folder: s.Folder(), Archived: s.Archived, CreatedAt: s.CreatedAt,
		Location: locationProject, Worktree: ToWorktreeStatus(s.Overview),
		Isolated:   s.Runtime != "" && s.Runtime.Isolated(),
		Runtime:    string(s.Runtime),
		CodeReview: ToCodeReviewSummary(c.reviews.Summary(s.ID)),
		Terminals:  terminals,
		Deletion:   ToDeletion(s.Deletion),
	}
	if w := s.Worktree; w != nil {
		session.Location, session.Branch, session.BaseBranch = locationWorktree, w.Branch, w.BaseBranch
	}
	return session
}

// ToDeletion returns the public form, or nil when there is none.
func ToDeletion(d *session.Deletion) *apiv1.Deletion {
	if d == nil {
		return nil
	}
	deletion := &apiv1.Deletion{State: string(d.State), CanCancel: d.CanCancel}
	if p := d.Problem; p != nil {
		deletion.Problem = &apiv1.DeletionProblem{
			Kind: string(p.Kind), Message: p.Message, Folder: p.Folder, Files: p.Losses.Files, Commits: p.Losses.Commits,
		}
	}
	return deletion
}

const (
	locationWorktree = "worktree"
	locationProject  = "project"
)

// ToWorktreeStatus returns the public form of what is known about a worktree.
func ToWorktreeStatus(o worktree.Overview) apiv1.WorktreeStatus {
	status := apiv1.WorktreeStatus{Condition: string(o.Condition), Failure: o.Failure, NothingLeft: o.NothingLeft}
	if o.Summary != nil {
		summary := apiv1.BranchSummary(*o.Summary)
		status.Summary = &summary
	}
	return status
}

// ToCodeReviewSummary returns the public form, or nil when there is no code review.
func ToCodeReviewSummary(summary *codereview.Summary) *apiv1.CodeReviewSummary {
	if summary == nil {
		return nil
	}
	return &apiv1.CodeReviewSummary{
		Reference: summary.Reference, Status: string(summary.Status), Approved: summary.Approved, Comments: summary.Comments, Failed: summary.Failed,
	}
}

func toSandboxDetails(d session.SandboxDetails) apiv1.SandboxDetails {
	details := apiv1.SandboxDetails{
		RuntimeName: d.RuntimeName, Name: d.Name, Image: d.Spec.Image,
		MemoryLimitMB: d.Spec.MemoryMB, CPUs: d.Spec.CPUs,
		Ports: []apiv1.SandboxPort{}, Mounts: []apiv1.SandboxMount{}, Setup: []apiv1.SetupCommand{},
		Settings: string(d.Settings), SettingsProblem: d.SettingsProblem, DockerProblem: d.DockerProblem, SkillsChanged: d.SkillsChanged,
	}
	if d.Name != "" { // Otherwise it is Minke's own, and nobody can look for it.
		details.ID = d.ID
	}
	if d.MemoryUsed > 0 {
		details.MemoryUsedMB = new(int(d.MemoryUsed >> 20))
	}
	for _, p := range d.Ports {
		details.Ports = append(details.Ports, apiv1.SandboxPort(p))
	}
	for _, m := range d.Spec.Mounts {
		mount := apiv1.SandboxMount{Purpose: m.Purpose, Path: m.Source, Access: "write"}
		if m.ReadOnly {
			mount.Access = "read"
		}
		if m.Volume {
			mount.Path = m.Target
		}
		details.Mounts = append(details.Mounts, mount)
	}
	for i, command := range d.Setup {
		details.Setup = append(details.Setup, apiv1.SetupCommand{Command: command, Done: i < d.SetupDone})
	}
	return details
}

// ToSandboxState returns the public form of a sandbox's status.
func ToSandboxState(s sandbox.Status) apiv1.SandboxState {
	state := apiv1.SandboxState{
		Elsewhere: s.Elsewhere, Reason: s.Reason,
		Phase: string(s.Phase), Operation: string(s.Operation), Stage: string(s.Stage),
		StopCause: string(s.StopCause), Runtime: string(s.Runtime), Isolated: s.Runtime.Isolated(),
	}
	if !s.Since.IsZero() {
		state.Since = &s.Since
	}
	if f := s.Failure; f != nil {
		state.Failure = &apiv1.SandboxFailure{Stage: string(f.Stage), Message: f.Message, Log: f.Log, At: f.At}
	}
	return state
}

// ProjectSkills handles GET /api/v1/projects/{projectId}/skills.
func (c *Controller) ProjectSkills(ctx context.Context, in *skillsv1.ProjectInput) (*skillsv1.ListOutput, error) {
	items, err := c.sessions.ProjectSkills(ctx, in.ProjectID)
	if err != nil {
		return nil, problems.From(ctx, err)
	}
	return &skillsv1.ListOutput{Body: toSkillList(items)}, nil
}

// Skills handles GET /api/v1/sessions/{sessionId}/skills.
func (c *Controller) Skills(ctx context.Context, in *apiv1.SessionInput) (*skillsv1.ListOutput, error) {
	items, err := c.sessions.SessionSkills(ctx, in.SessionID)
	if err != nil {
		return nil, problems.From(ctx, err)
	}
	return &skillsv1.ListOutput{Body: toSkillList(items)}, nil
}

// SkillFile handles GET /api/v1/sessions/{sessionId}/skills/{name}/file.
func (c *Controller) SkillFile(ctx context.Context, in *skillsv1.FileInput) (*skillsv1.FileOutput, error) {
	text, err := c.sessions.SkillFile(ctx, in.SessionID, in.Name)
	if err != nil {
		return nil, problems.From(ctx, err)
	}
	return &skillsv1.FileOutput{Body: skillsv1.SkillText{Kind: "text", Text: strings.ToValidUTF8(text, "\uFFFD")}}, nil
}

func toSkillList(items []session.SkillItem) skillsv1.SkillList {
	list := skillsv1.SkillList{Skills: make([]skillsv1.Skill, len(items))}
	for i, item := range items {
		list.Skills[i] = skillsv1.Skill{
			Name: item.Name, Description: item.Description, ArgumentHint: item.ArgumentHint, Group: string(item.Group),
			Source: item.Source, HasFile: item.File != "", Available: item.Available,
			Problems: nonNil(item.Problems), Warnings: nonNil(item.Warnings),
		}
	}
	return list
}

func nonNil(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}
