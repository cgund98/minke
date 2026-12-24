// Package codereviews serves the code reviews of sessions.
package codereviews

import (
	"context"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/cgund98/minke/backend/api/v1/branches"
	apiv1 "github.com/cgund98/minke/backend/api/v1/codereviews"
	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/branch"
	"github.com/cgund98/minke/backend/internal/domain/codereview"
	"github.com/cgund98/minke/backend/internal/presentation/httpapi/problems"
)

// Controller answers requests about code reviews.
type Controller struct{ reviews *codereview.Service }

// NewController returns a Controller.
func NewController(reviews *codereview.Service) *Controller { return &Controller{reviews: reviews} }

// RegisterRoutes registers the routes.
func (c *Controller) RegisterRoutes(api huma.API) {
	operation := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: "/api/v1/sessions/{sessionId}/code-review" + path, Summary: summary, Tags: []string{"Code reviews"}}
	}
	huma.Register(api, operation("get-code-review", http.MethodGet, "", "Get the code review of a session's branch"), c.Get)
	huma.Register(api, operation("create-code-review", http.MethodPost, "", "Open a code review for what was pushed"), c.Create)
	huma.Register(api, operation("send-feedback", http.MethodPost, "/feedback", "Send remarks and failed checks to the agent"), c.SendFeedback)
	huma.Register(api, operation("retarget-code-review", http.MethodPost, "/retarget",
		"Try again to point the code review at the source branch"), c.Retarget)
}

// Get handles GET /api/v1/sessions/{sessionId}/code-review.
func (c *Controller) Get(ctx context.Context, in *apiv1.StateInput) (*apiv1.StateOutput, error) {
	return answer(ctx)(c.reviews.Get(ctx, in.SessionID, in.Ask))
}

// Create handles POST /api/v1/sessions/{sessionId}/code-review.
func (c *Controller) Create(ctx context.Context, in *apiv1.CreateInput) (*apiv1.StateOutput, error) {
	return answer(ctx)(c.reviews.Create(ctx, in.SessionID, codereview.Text(in.Body.CodeReviewText), in.Body.Draft, branch.Expected(in.Body.Expected)))
}

// SendFeedback handles POST /api/v1/sessions/{sessionId}/code-review/feedback.
func (c *Controller) SendFeedback(ctx context.Context, in *apiv1.FeedbackInput) (*apiv1.StateOutput, error) {
	return answer(ctx)(c.reviews.SendFeedback(ctx, in.SessionID, agent.MessageID(strings.ToLower(in.Body.MessageID)), in.Body.ItemIDs))
}

// Retarget handles POST /api/v1/sessions/{sessionId}/code-review/retarget.
func (c *Controller) Retarget(ctx context.Context, in *branches.SessionInput) (*apiv1.StateOutput, error) {
	return answer(ctx)(c.reviews.Retarget(ctx, in.SessionID))
}

func answer(ctx context.Context) func(codereview.State, error) (*apiv1.StateOutput, error) {
	return func(state codereview.State, err error) (*apiv1.StateOutput, error) {
		if err != nil {
			return nil, problems.From(ctx, err)
		}
		return &apiv1.StateOutput{Body: toState(state)}, nil
	}
}

func toState(s codereview.State) apiv1.CodeReviewState {
	state := apiv1.CodeReviewState{
		Availability: string(s.Availability), Host: apiv1.ReviewHost{Name: s.Host, Hint: s.Hint},
		Checks: apiv1.ReviewChecks{
			Running: s.Checks.Running, Passed: s.Checks.Passed, Failed: s.Checks.Failed, Waiting: s.Checks.Waiting, Failing: append([]string{}, s.Checks.Failing...),
		},
		Feedback: make([]apiv1.ReviewFeedback, len(s.Feedback)), Retargets: s.Retargets, DraftText: apiv1.CodeReviewText(s.Draft),
		BaseMissing: s.BaseMissing, Problem: s.Problem, Busy: s.Busy,
	}
	if !s.CheckedAt.IsZero() {
		state.CheckedAt = &s.CheckedAt
	}
	if r := s.Review; r != nil {
		state.CodeReview = &apiv1.CodeReview{
			Number: r.Number, Reference: r.Reference, Title: r.Title, URL: r.URL, Draft: r.Draft, Base: r.Base, Head: r.Head,
			Status: string(r.Status), Decision: string(r.Decision), NeedsRebase: string(r.NeedsRebase),
		}
	}
	for i, item := range s.Feedback {
		kind := "comment"
		if item.Check {
			kind = "check"
		}
		state.Feedback[i] = apiv1.ReviewFeedback{
			ID: item.ID, Kind: kind, From: item.From, At: item.At, File: item.File, Line: item.Line, Text: item.Text, Outside: item.Outside, Sent: item.Sent,
		}
	}
	return state
}
