package api

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/api/v1/branches"
	"github.com/cgund98/minke/backend/api/v1/codereviews"
	"github.com/cgund98/minke/backend/api/v1/problems"
	"github.com/cgund98/minke/backend/api/v1/sessions"
)

// hosted is a server whose session has an origin that looks like GitHub.
type hosted struct {
	*server
	folder, origin, hub string
}

func startHosted(t *testing.T) hosted {
	t.Helper()
	appPath := t.TempDir()
	s := startServerIn(t, appPath)
	folder, origin := s.addSessionWithOrigin(t)
	const address = "https://github.com/acme/app.git"
	runGit(t, folder, "config", "url."+origin+".insteadOf", address)
	runGit(t, folder, "remote", "set-url", "origin", address)
	return hosted{server: s, folder: folder, origin: origin, hub: filepath.Join(appPath, "host.json")}
}

func (h hosted) change(change func(*fakeGitHub)) {
	hub := readGitHub(h.hub)
	change(&hub)
	hub.write(h.hub)
}

func (h hosted) review(t *testing.T) codereviews.CodeReviewState {
	t.Helper()
	return decode[codereviews.CodeReviewState](t, h.do(t, http.MethodGet, session+"/code-review?ask=true", nil, nil), http.StatusOK)
}

// create pushes one commit and opens a code review for it.
func (h hosted) create(t *testing.T) codereviews.CodeReviewState {
	t.Helper()
	commitFile(t, h.folder, "retry.ts", "1\n", "Retry")
	state := h.step(t, branches.BranchSteps{Push: "normal"})
	h.change(func(hub *fakeGitHub) { hub.Head = state.Head })
	return decode[codereviews.CodeReviewState](t, h.do(t, http.MethodPost, session+"/code-review", codereviews.NewCodeReview{
		CodeReviewText: codereviews.CodeReviewText{Title: "Retry", Body: "Why"}, Draft: true, Expected: expected(state),
	}, nil), http.StatusOK)
}

func TestCodeReviewFromCreatingToMerged(t *testing.T) {
	t.Parallel()
	h := startHosted(t)
	before := h.review(t)
	assert.Equal(t, "ready", before.Availability)
	assert.Equal(t, "GitHub", before.Host.Name)
	assert.Nil(t, before.CodeReview)

	created := h.create(t)
	require.NotNil(t, created.CodeReview)
	assert.Equal(t, codereviews.CodeReview{
		Number: 12, Reference: "#12", Title: "Retry", URL: "https://github.com/acme/app/pull/12", Draft: true, Base: "main",
		Head: h.branch(t).Head, Status: "open", Decision: "none",
	}, *created.CodeReview)
	assert.Equal(t, fields{"title": "Retry", "body": "Why", "head": "one", "base": "main", "draft": true}, readGitHub(h.hub).Requests[0])
	assert.Equal(t, &sessions.CodeReviewSummary{Reference: "#12", Status: "open"}, h.list(t)[0].CodeReview)

	at := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	h.change(func(hub *fakeGitHub) {
		hub.Review["updatedAt"] = "later"
		hub.Review["reviewThreads"] = fields{"nodes": []fields{{"path": "retry.ts", "line": 1, "comments": fields{"nodes": []fields{
			{"id": "r1", "body": "Why 1?", "createdAt": at, "authorAssociation": "MEMBER", "author": fields{"login": "priya"}},
		}}}}}
		hub.Review["commits"] = fields{"nodes": []fields{{"commit": fields{"statusCheckRollup": fields{"contexts": fields{"nodes": []fields{
			{"id": "k1", "databaseId": 5, "name": "test", "status": "COMPLETED", "conclusion": "FAILURE", "completedAt": at.Add(time.Hour),
				"checkSuite": fields{"app": fields{"slug": "github-actions"}}},
		}}}}}}}
	})
	var state codereviews.CodeReviewState
	require.Eventually(t, func() bool {
		state = h.review(t)
		return len(state.Feedback) == 2
	}, 30*time.Second, 100*time.Millisecond)
	assert.Equal(t, codereviews.ReviewFeedback{ID: "r1", Kind: "comment", From: "priya", At: at, File: "retry.ts", Line: 1, Text: "Why 1?"}, state.Feedback[0])
	assert.Equal(t, []string{"test"}, state.Checks.Failing)

	id := uuid.NewString()
	send := func(items ...string) response {
		return h.do(t, http.MethodPost, session+"/code-review/feedback", codereviews.FeedbackSelection{MessageID: id, ItemIDs: items}, nil)
	}
	requireProblem(t, send("gone"), http.StatusConflict, problems.TypeCodeReviewChanged)
	state = decode[codereviews.CodeReviewState](t, send("r1", "k1"), http.StatusOK)
	assert.True(t, state.Feedback[0].Sent)
	require.Eventually(t, func() bool {
		page := string(h.do(t, http.MethodGet, session+"/chat", nil, nil).body)
		return containsAll(page, "Address this feedback on review #12", "Why 1?", "expected 1, got 2")
	}, 10*time.Second, 50*time.Millisecond)

	h.change(func(hub *fakeGitHub) { hub.Review["state"], hub.Review["updatedAt"] = "MERGED", "at last" })
	require.Eventually(t, func() bool { return h.review(t).CodeReview.Status == "merged" }, 30*time.Second, 100*time.Millisecond)
	assert.Equal(t, "merged", h.list(t)[0].CodeReview.Status)
}

func TestClaudeFollowsTheTemplate(t *testing.T) {
	t.Parallel()
	h := startHosted(t)
	commitFile(t, h.folder, ".github/pull_request_template.md", "## Risks\n", "Add a template")
	message := decode[branches.CommitMessage](t, h.do(t, http.MethodPost, session+"/branch/message",
		branches.MessageRequest{Shape: "code_review"}, nil), http.StatusOK)
	assert.Equal(t, "Because it was missing.\n## Risks", message.Body)
}

func TestNoCodeReviewWithoutTheHost(t *testing.T) {
	t.Parallel()
	h := startHosted(t)
	h.change(func(hub *fakeGitHub) { hub.SignedOut = true })
	commitFile(t, h.folder, "retry.ts", "1\n", "Retry")
	state := h.step(t, branches.BranchSteps{Push: "normal"})
	review := h.review(t)
	assert.Equal(t, "signed_out", review.Availability)
	assert.Contains(t, review.Host.Hint, "gh auth login")
	assert.Equal(t, "Retry", review.DraftText.Title)
	requireProblem(t, h.do(t, http.MethodPost, session+"/code-review", codereviews.NewCodeReview{
		CodeReviewText: codereviews.CodeReviewText{Title: "Retry"}, Expected: expected(state),
	}, nil), http.StatusServiceUnavailable, problems.TypeReviewHostUnavailable)
	requireProblem(t, h.do(t, http.MethodPost, session+"/code-review/feedback",
		codereviews.FeedbackSelection{MessageID: uuid.NewString(), ItemIDs: []string{"x"}}, nil), http.StatusConflict, problems.TypeCodeReviewChanged)
}

// Minke hears of it from the host, before any push of ours is refused.
func TestATeammatesPushShowsUpEarly(t *testing.T) {
	t.Parallel()
	h := startHosted(t)
	h.create(t)
	old := h.branch(t)
	clone := filepath.Join(t.TempDir(), "clone")
	runGit(t, filepath.Dir(clone), "clone", "-q", "-b", "one", h.origin, clone)
	writeFile(t, clone, "their.txt", "x\n")
	runGit(t, clone, "add", "-A")
	runGit(t, clone, "commit", "-q", "-m", "Theirs", "--author=Priya <priya@example.com>")
	runGit(t, clone, "push", "-q")
	theirs := askGit(t, clone, "rev-parse", "HEAD")

	h.change(func(hub *fakeGitHub) { hub.Review["headRefOid"] = theirs })
	require.Eventually(t, func() bool {
		h.review(t)
		return len(h.branch(t).Theirs) == 1
	}, 30*time.Second, 100*time.Millisecond)
	assert.Equal(t, old.Head, h.branch(t).Head, "only origin's branch has moved")
	commitFile(t, h.folder, "ours.txt", "x\n", "Ours")
	stale := branches.BranchSteps{Push: "force", Expected: branches.ExpectedBranch{Head: h.branch(t).Head, Origin: old.Origin}}
	requireProblem(t, h.do(t, http.MethodPost, session+"/branch/steps", stale, nil), http.StatusConflict, problems.TypeBranchChanged)
	assert.Equal(t, theirs, askGit(t, h.origin, "rev-parse", "one"))
}

func containsAll(text string, parts ...string) bool {
	for _, part := range parts {
		if !strings.Contains(text, part) {
			return false
		}
	}
	return true
}
