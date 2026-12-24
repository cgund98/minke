// Package codereviews is what the API says about the code review of a session's branch.
package codereviews

import (
	"time"

	"github.com/cgund98/minke/backend/api/v1/branches"
)

// ReviewHost is where code reviews live.
type ReviewHost struct {
	Name string `json:"name" doc:"Such as GitHub"`
	Hint string `json:"hint,omitempty" doc:"What to do when it is not ready. Text between backticks is code"`
}

// CodeReview is a pull request, a merge request, or whatever the host calls it.
type CodeReview struct {
	Number      int    `json:"number"`
	Reference   string `json:"reference" doc:"The number as the host writes it, such as #219"`
	Title       string `json:"title"`
	URL         string `json:"url,omitempty"`
	Draft       bool   `json:"draft"`
	Base        string `json:"base" doc:"The branch that it goes into"`
	Head        string `json:"head" doc:"The commit that the host has"`
	Status      string `json:"status" enum:"open,merged,closed"`
	Decision    string `json:"decision" enum:"none,awaited,approved,changes_requested" doc:"What the reviewers say. none: nobody has to review it"`
	NeedsRebase string `json:"needsRebase,omitempty" enum:"conflicts,behind" doc:"What keeps the host from merging it, and a rebase solves"`
}

// ReviewChecks counts the checks of the newest commit.
type ReviewChecks struct {
	Running int      `json:"running"`
	Passed  int      `json:"passed"`
	Failed  int      `json:"failed"`
	Waiting bool     `json:"waiting" doc:"None has reported on the newest commit yet"`
	Failing []string `json:"failing" nullable:"false" doc:"What the failed ones are called"`
}

// ReviewFeedback is a remark or a failed check.
type ReviewFeedback struct {
	ID      string    `json:"id"`
	Kind    string    `json:"kind" enum:"comment,check"`
	From    string    `json:"from" doc:"Who wrote it, or what the check is called"`
	At      time.Time `json:"at"`
	File    string    `json:"file,omitempty"`
	Line    int       `json:"line,omitempty" doc:"Missing when the code has changed since"`
	Text    string    `json:"text"`
	Outside bool      `json:"outside" doc:"Its author does not belong to the project"`
	Sent    bool      `json:"sent" doc:"The agent was sent it"`
}

// CodeReviewText is a title and a description.
type CodeReviewText struct {
	Title string `json:"title" maxLength:"1000"`
	Body  string `json:"body" maxLength:"60000"`
}

// CodeReviewState is everything about the code review of a session.
type CodeReviewState struct {
	Availability string           `json:"availability" enum:"ready,not_installed,signed_out,unknown_host,fork,unreachable" doc:"Why there may be nothing to show"`
	Host         ReviewHost       `json:"host"`
	CheckedAt    *time.Time       `json:"checkedAt,omitempty" doc:"When the host last answered"`
	CodeReview   *CodeReview      `json:"codeReview,omitempty" doc:"Missing when there is none"`
	Checks       ReviewChecks     `json:"checks"`
	Feedback     []ReviewFeedback `json:"feedback" nullable:"false" doc:"What is new or was sent, the oldest first"`
	Retargets    string           `json:"retargets,omitempty" doc:"The branch that the next push points the code review at"`
	DraftText    CodeReviewText   `json:"draftText" doc:"A suggestion for a new one"`
	BaseMissing  bool             `json:"baseMissing" doc:"Origin does not have the source branch, so none can be opened"`
	Problem      string           `json:"problem,omitempty" doc:"Why it could not be pointed at another branch"`
	Busy         string           `json:"busy,omitempty"`
}

// NewCodeReview is what to open.
type NewCodeReview struct {
	CodeReviewText
	Draft    bool                    `json:"draft"`
	Expected branches.ExpectedBranch `json:"expected"`
}

// FeedbackSelection is what to send to the agent.
type FeedbackSelection struct {
	MessageID string   `json:"messageId" format:"uuid" doc:"Chosen by the sender. The same one again sends nothing twice"`
	ItemIDs   []string `json:"itemIds" nullable:"false" minItems:"1" maxItems:"200"`
}

// StateInput is the request of GET /api/v1/sessions/{sessionId}/code-review.
type StateInput struct {
	branches.SessionInput
	Ask bool `query:"ask" doc:"Ask the host first, unless it just was asked"`
}

// CreateInput is the request of POST /api/v1/sessions/{sessionId}/code-review.
type CreateInput struct {
	branches.SessionInput
	Body NewCodeReview
}

// FeedbackInput is the request of POST /api/v1/sessions/{sessionId}/code-review/feedback.
type FeedbackInput struct {
	branches.SessionInput
	Body FeedbackSelection
}

// StateOutput is a response with the code review as it is now.
type StateOutput struct{ Body CodeReviewState }
