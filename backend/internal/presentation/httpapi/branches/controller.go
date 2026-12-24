// Package branches serves the branches of sessions.
package branches

import (
	"context"
	"net/http"
	"slices"

	"github.com/danielgtaylor/huma/v2"

	apiv1 "github.com/cgund98/minke/backend/api/v1/branches"
	"github.com/cgund98/minke/backend/internal/domain/branch"
	"github.com/cgund98/minke/backend/internal/presentation/httpapi/problems"
)

// Controller answers requests about branches.
type Controller struct{ branches *branch.Service }

// NewController returns a Controller.
func NewController(branches *branch.Service) *Controller { return &Controller{branches: branches} }

// RegisterRoutes registers the routes.
func (c *Controller) RegisterRoutes(api huma.API) {
	operation := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: "/api/v1/sessions/{sessionId}" + path, Summary: summary, Tags: []string{"Branches"}}
	}
	huma.Register(api, operation("get-branch", http.MethodGet, "/branch", "Read the branch of a session"), c.Get)
	huma.Register(api, operation("get-changes", http.MethodGet, "/changes", "Get what has changed, line by line"), c.Changes)
	huma.Register(api, operation("do-branch-steps", http.MethodPost, "/branch/steps",
		"Commit, fold, squash, reword, and push. A step that a hook or origin stops is a problem in the answer"), c.Steps)
	huma.Register(api, operation("undo-branch-step", http.MethodPost, "/branch/undo",
		"Take back the last fold, squash, or new message. Files stay as they are"), c.Undo)
	huma.Register(api, operation("write-commit-message", http.MethodPost, "/branch/message",
		"Let the agent write a commit message from the changes. It commits nothing"), c.WriteMessage)
	huma.Register(api, operation("bring-in-commits", http.MethodPost, "/branch/bring-in",
		"Put what somebody else has pushed together with the branch"), c.BringIn)
}

// Get handles GET /api/v1/sessions/{sessionId}/branch.
func (c *Controller) Get(ctx context.Context, in *apiv1.SessionInput) (*apiv1.StateOutput, error) {
	return answer(ctx)(c.branches.Get(ctx, in.SessionID))
}

// Steps handles POST /api/v1/sessions/{sessionId}/branch/steps.
func (c *Controller) Steps(ctx context.Context, in *apiv1.StepsInput) (*apiv1.StateOutput, error) {
	steps := branch.Steps{
		Shape: branch.Shape(in.Body.Shape), Push: branch.PushKind(in.Body.Push), SkipHooks: in.Body.SkipHooks,
		Expected: branch.Expected(in.Body.Expected),
	}
	if in.Body.Message != nil {
		steps.Message = branch.Message(*in.Body.Message)
	}
	return answer(ctx)(c.branches.Do(ctx, in.SessionID, steps))
}

// Undo handles POST /api/v1/sessions/{sessionId}/branch/undo.
func (c *Controller) Undo(ctx context.Context, in *apiv1.ExpectedInput) (*apiv1.StateOutput, error) {
	return answer(ctx)(c.branches.Undo(ctx, in.SessionID, branch.Expected(in.Body)))
}

// BringIn handles POST /api/v1/sessions/{sessionId}/branch/bring-in.
func (c *Controller) BringIn(ctx context.Context, in *apiv1.ExpectedInput) (*apiv1.StateOutput, error) {
	return answer(ctx)(c.branches.BringIn(ctx, in.SessionID, branch.Expected(in.Body)))
}

// WriteMessage handles POST /api/v1/sessions/{sessionId}/branch/message.
func (c *Controller) WriteMessage(ctx context.Context, in *apiv1.MessageInput) (*apiv1.MessageOutput, error) {
	message, err := c.branches.WriteMessage(ctx, in.SessionID, branch.Shape(in.Body.Shape))
	if err != nil {
		return nil, problems.From(ctx, err)
	}
	return &apiv1.MessageOutput{Body: apiv1.CommitMessage(message)}, nil
}

func answer(ctx context.Context) func(branch.State, error) (*apiv1.StateOutput, error) {
	return func(state branch.State, err error) (*apiv1.StateOutput, error) {
		if err != nil {
			return nil, problems.From(ctx, err)
		}
		return &apiv1.StateOutput{Body: toState(state)}, nil
	}
}

// Changes handles GET /api/v1/sessions/{sessionId}/changes.
func (c *Controller) Changes(ctx context.Context, in *apiv1.DiffInput) (*apiv1.DiffOutput, error) {
	diffs, err := c.branches.Diff(ctx, in.SessionID, branch.Scope(in.Scope))
	if err != nil {
		return nil, problems.From(ctx, err)
	}
	files := make([]apiv1.DiffFile, len(diffs))
	for i, diff := range diffs {
		hunks := make([]apiv1.DiffHunk, len(diff.Hunks))
		for j, hunk := range diff.Hunks {
			hunks[j] = apiv1.DiffHunk(hunk)
		}
		files[i] = apiv1.DiffFile{ChangedFile: apiv1.ChangedFile(diff.FileChange), TooLarge: diff.TooLarge, Hunks: hunks}
	}
	return &apiv1.DiffOutput{Body: apiv1.BranchDiff{Files: files}}, nil
}

func toState(s branch.State) apiv1.BranchState {
	state := apiv1.BranchState{
		Name: s.Name, Base: s.Base, BaseExists: s.BaseExists, Head: s.Head, Origin: s.Origin, HasOrigin: s.HasOrigin,
		Files: toFiles(s.Files), Commits: toCommits(s, s.Commits), Replaced: toCommits(s, s.Replaced), Theirs: toCommits(s, s.Theirs),
		Blocked: s.Blocked, CanRewrite: s.CanRewrite, CanReword: s.CanReword, Undoable: s.Undoable,
		CommitDraft: apiv1.CommitMessage(s.CommitDraft), SquashDraft: apiv1.CommitMessage(s.SquashDraft),
		Busy: s.Busy, AgentWorks: s.AgentWorks,
	}
	if s.Problem != nil {
		state.Problem = &apiv1.BranchProblem{Kind: string(s.Problem.Kind), Message: s.Problem.Message, Output: s.Problem.Output}
	}
	return state
}

func toCommits(s branch.State, commits []branch.Commit) []apiv1.BranchCommit {
	list := make([]apiv1.BranchCommit, len(commits))
	for i, commit := range commits {
		list[i] = apiv1.BranchCommit{
			SHA: commit.SHA, CommitMessage: apiv1.CommitMessage(commit.Message), Author: commit.AuthorName,
			Ours: s.IsOurs(commit), Ahead: slices.Contains(s.AheadOfOrigin, commit.SHA), Files: toFiles(commit.Files),
		}
	}
	return list
}

func toFiles(files []branch.FileChange) []apiv1.ChangedFile {
	list := make([]apiv1.ChangedFile, len(files))
	for i, file := range files {
		list[i] = apiv1.ChangedFile(file)
	}
	return list
}
