package github

import (
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/cgund98/minke/backend/internal/domain/codereview"
)

type list[T any] struct{ Nodes []T }

type author struct {
	Login    string
	TypeName string `json:"__typename"`
}

type written struct {
	ID                string
	Body              string
	CreatedAt         time.Time
	SubmittedAt       time.Time
	State             string
	AuthorAssociation string
	Author            *author // Nil when the account was deleted.
}

type thread struct {
	IsResolved, IsOutdated bool
	Path                   string
	Line                   int
	Comments               lastComments
}

type lastComments struct {
	TotalCount int
	Nodes      []written
}

type check struct {
	TypeName string `json:"__typename"`
	ID       string

	// Of a CheckRun.
	DatabaseID  int64 `json:"databaseId"`
	Name        string
	Status      string
	Conclusion  string
	StartedAt   time.Time
	CompletedAt time.Time
	DetailsURL  string `json:"detailsUrl"`
	Title       string
	CheckSuite  struct {
		App         *struct{ Slug string }
		WorkflowRun *workflowRun // Only of Actions.
	}
	Annotations list[struct {
		Path, AnnotationLevel, Message string
		Location                       struct{ Start struct{ Line int } }
	}]
	Steps list[struct{ Name, Conclusion string }]

	// Of a StatusContext.
	Context     string
	State       string
	Description string
	CreatedAt   time.Time
	TargetURL   string `json:"targetUrl"`
}

type workflowRun struct {
	Event    string
	Workflow struct{ Name string }
}

type checkList struct {
	PageInfo struct{ HasNextPage bool }
	Nodes    []check
}

type pullRequest struct {
	Number            int
	Title, URL        string
	IsDraft           bool
	State             string
	IsCrossRepository bool
	BaseRefName       string
	HeadRefOid        string
	BaseRef           *struct{ Target struct{ Oid string } } // Nil if it was deleted.
	UpdatedAt         string
	ReviewDecision    string
	Mergeable         string
	MergeStateStatus  string
	ReviewThreads     list[thread]
	Reviews           list[written]
	Comments          list[written]
	Commits           list[struct {
		Commit struct {
			StatusCheckRollup *struct {
				State    string
				Contexts checkList
			}
		}
	}]
}

// toReview translates. viewer is who is signed in.
func (p pullRequest) toReview(viewer string) codereview.Review {
	review := codereview.Review{
		Number: p.Number, Reference: Host{}.Reference(p.Number), Title: p.Title, URL: p.URL, Draft: p.IsDraft,
		Base: p.BaseRefName, Head: p.HeadRefOid, Status: codereview.StatusOpen, Decision: codereview.DecisionNone,
	}
	if p.BaseRef != nil {
		review.BaseHead = p.BaseRef.Target.Oid
	}
	switch p.State {
	case "MERGED":
		review.Status = codereview.StatusMerged
	case "CLOSED":
		review.Status = codereview.StatusClosed
	}
	switch p.ReviewDecision {
	case "APPROVED":
		review.Decision = codereview.DecisionApproved
	case "CHANGES_REQUESTED":
		review.Decision = codereview.DecisionChangesRequested
	case "REVIEW_REQUIRED":
		review.Decision = codereview.DecisionAwaited
	}
	switch {
	case p.Mergeable == "CONFLICTING":
		review.NeedsRebase = codereview.NeedsRebaseConflicts
	case p.MergeStateStatus == "BEHIND":
		review.NeedsRebase = codereview.NeedsRebaseBehind
	}
	resolved, rollup := 0, ""
	for _, t := range p.ReviewThreads.Nodes {
		if t.IsResolved {
			resolved++
		}
		review.Remarks = append(review.Remarks, t.toRemarks(viewer)...)
	}
	for _, r := range p.Reviews.Nodes {
		if r.State != "PENDING" { // Only its author sees that one.
			review.Remarks = append(review.Remarks, r.toRemark(codereview.RemarkSummary, viewer))
		}
	}
	for _, c := range p.Comments.Nodes {
		review.Remarks = append(review.Remarks, c.toRemark(codereview.RemarkGeneral, viewer))
	}
	for _, commit := range p.Commits.Nodes {
		if checks := commit.Commit.StatusCheckRollup; checks != nil {
			rollup = checks.State
			review.Checks = append(review.Checks, checks.Contexts.toChecks(checks.State, p)...)
		}
	}
	// Resolving a thread and a check that ends do not count as an update for GitHub.
	review.Version = fmt.Sprint(p.UpdatedAt, p.HeadRefOid, p.State, p.ReviewDecision, p.Mergeable, p.MergeStateStatus, rollup, resolved)
	return review
}

// toChecks leaves out runs that a newer one of the same check has replaced, as GitHub's own
// page does. When there are more checks than were read, state tells about the others.
func (l checkList) toChecks(state string, p pullRequest) []codereview.Check {
	newest := map[string]int{}
	var kept []check
	for _, c := range l.Nodes {
		if c.TypeName == "StatusContext" { // GitHub has only the newest.
			kept = append(kept, c)
			continue
		}
		key := c.Name
		if c.CheckSuite.App != nil {
			key += "\x00" + c.CheckSuite.App.Slug
		}
		if run := c.CheckSuite.WorkflowRun; run != nil {
			key += "\x00" + run.Workflow.Name + "\x00" + run.Event
		}
		if i, ok := newest[key]; !ok {
			newest[key] = len(kept)
			kept = append(kept, c)
		} else if !c.StartedAt.Before(kept[i].StartedAt) {
			kept[i] = c
		}
	}
	checks := make([]codereview.Check, len(kept))
	for i, c := range kept {
		checks[i] = c.toCheck()
	}
	rest := statusOf(state)
	if l.PageInfo.HasNextPage && rest != codereview.CheckPassed &&
		!slices.ContainsFunc(checks, func(c codereview.Check) bool { return c.Status == rest }) {
		checks = append(checks, codereview.Check{
			ID: "more-" + p.HeadRefOid, Name: "Another check", Status: rest, URL: p.URL + "/checks", At: p.updatedAt(),
			Text: "There are more checks than Minke reads. GitHub's page shows which one it is.",
		})
	}
	return checks
}

func (p pullRequest) updatedAt() time.Time {
	at, _ := time.Parse(time.RFC3339, p.UpdatedAt) // Only for the order.
	return at
}

// insiders are those whom the project trusts to write to it, or has at least invited.
var insiders = []string{"OWNER", "MEMBER", "COLLABORATOR"}

func (w written) toRemark(kind codereview.RemarkKind, viewer string) codereview.Remark {
	remark := codereview.Remark{
		ID: w.ID, Kind: kind, Author: "ghost", At: w.CreatedAt, Text: w.Body, Outside: !slices.Contains(insiders, w.AuthorAssociation),
	}
	if remark.At.IsZero() {
		remark.At = w.SubmittedAt
	}
	if w.Author != nil {
		remark.Author, remark.Own, remark.Bot = w.Author.Login, w.Author.Login == viewer, w.Author.TypeName == "Bot"
	}
	remark.Outside = remark.Outside && !remark.Own
	return remark
}

func (t thread) toRemarks(viewer string) []codereview.Remark {
	remarks := make([]codereview.Remark, len(t.Comments.Nodes))
	for i, comment := range t.Comments.Nodes {
		remarks[i] = comment.toRemark(codereview.RemarkOnCode, viewer)
		remarks[i].File, remarks[i].Reply, remarks[i].Resolved = t.Path, i > 0 || t.Comments.TotalCount > len(remarks), t.IsResolved
		remarks[i].Began = remarks[0].At
		if !t.IsOutdated {
			remarks[i].Line = t.Line
		}
	}
	return remarks
}

func (c check) toCheck() codereview.Check {
	if c.TypeName == "StatusContext" {
		return codereview.Check{
			ID: c.ID, Name: c.Context, Status: statusOf(c.State), At: c.CreatedAt, URL: c.TargetURL, Text: orElse(c.Description, "It gives no reason."),
		}
	}
	found := codereview.Check{ID: c.ID, Name: c.Name, Status: codereview.CheckRunning, At: c.CompletedAt, URL: c.DetailsURL}
	if c.Status != "COMPLETED" {
		return found
	}
	found.Status = statusOf(c.Conclusion)
	if found.Status != codereview.CheckFailed {
		return found
	}
	if c.CheckSuite.App != nil && c.CheckSuite.App.Slug == "github-actions" {
		found.LogID = strconv.FormatInt(c.DatabaseID, 10)
	}
	for _, a := range c.Annotations.Nodes {
		// Actions itself writes to .github, that something exited with 1.
		if a.AnnotationLevel == "FAILURE" && a.Path != "" && a.Path != ".github" {
			found.File, found.Line, found.Text = a.Path, a.Location.Start.Line, a.Message
			return found
		}
	}
	for _, step := range c.Steps.Nodes {
		if statusOf(step.Conclusion) == codereview.CheckFailed {
			found.Text = "The step \"" + step.Name + "\" failed."
			return found
		}
	}
	found.Text = orElse(c.Title, "It gives no reason.")
	return found
}

func statusOf(conclusion string) codereview.CheckStatus {
	switch conclusion {
	case "FAILURE", "ERROR", "TIMED_OUT", "CANCELLED", "ACTION_REQUIRED", "STARTUP_FAILURE": //nolint:misspell // GitHub's spelling.
		return codereview.CheckFailed
	case "PENDING", "EXPECTED":
		return codereview.CheckRunning
	}
	return codereview.CheckPassed
}

func orElse(text, other string) string {
	if text == "" {
		return other
	}
	return text
}
