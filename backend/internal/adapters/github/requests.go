package github

import (
	"context"
	_ "embed" // For the queries.
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/cgund98/minke/backend/internal/domain/codereview"
)

const (
	// fewCalls is when to ask less. GitHub allows 5000 an hour, and the person's own tools
	// need some of them.
	fewCalls = 500
	// atOnce is how many sessions one query covers.
	atOnce = 25

	maxLogLines = 200
	maxLogBytes = 16 << 10
)

//go:embed list.graphql
var listedFragment string

//go:embed read.graphql
var readQuery string

func (h Host) query(ctx context.Context, project codereview.Project, query string, variables map[string]any, into any) error {
	variables["owner"], variables["name"] = project.Owner, project.Name
	out, err := h.run(ctx, map[string]any{"query": query, "variables": variables},
		"api", "graphql", "--hostname", project.Server, "--input", "-")
	var failed *commandError
	if errors.As(err, &failed) && onlyMissesNumbers(failed.stdout) {
		out, err = failed.stdout, nil
	}
	if err != nil {
		return explain(err)
	}
	envelope := struct{ Data any }{Data: into}
	if err := json.Unmarshal([]byte(out), &envelope); err != nil {
		return fmt.Errorf("read GitHub's answer: %w", err)
	}
	return nil
}

// onlyMissesNumbers says whether everything is there except pull requests that no longer
// exist, such as after a repository was made anew.
func onlyMissesNumbers(out string) bool {
	var said answer
	if json.Unmarshal([]byte(out), &said) != nil || len(said.errors()) == 0 {
		return false
	}
	for _, each := range said.errors() {
		if len(each.Path) != 2 || each.Type != "NOT_FOUND" {
			return false
		}
	}
	return true
}

// List asks for everything in one query, by an alias for each branch and number.
func (h Host) List(ctx context.Context, project codereview.Project, wanted []codereview.Wanted) (found [][]codereview.Review, slow bool, err error) {
	for start := 0; start < len(wanted); start += atOnce {
		part, few, err := h.list(ctx, project, wanted[start:min(start+atOnce, len(wanted))])
		if err != nil {
			return nil, slow || few, err
		}
		found, slow = append(found, part...), slow || few
	}
	return found, slow, nil
}

func (h Host) list(ctx context.Context, project codereview.Project, wanted []codereview.Wanted) ([][]codereview.Review, bool, error) {
	var parameters, fields strings.Builder
	variables := map[string]any{}
	for i, w := range wanted {
		fmt.Fprintf(&parameters, ", $b%d: String!", i)
		fmt.Fprintf(&fields, " b%d: pullRequests(headRefName: $b%d, last: 10) { nodes { ...listed } }", i, i)
		variables["b"+strconv.Itoa(i)] = w.Branch
		if w.Number != 0 {
			fmt.Fprintf(&parameters, ", $n%d: Int!", i)
			fmt.Fprintf(&fields, " n%d: pullRequest(number: $n%d) { ...listed }", i, i)
			variables["n"+strconv.Itoa(i)] = w.Number
		}
	}
	query := "query ($owner: String!, $name: String!" + parameters.String() + ") { rateLimit { remaining } " +
		"repository(owner: $owner, name: $name) { isFork" + fields.String() + " } }\n" + listedFragment
	var data struct {
		RateLimit  *struct{ Remaining int }
		Repository map[string]json.RawMessage
	}
	if err := h.query(ctx, project, query, variables, &data); err != nil {
		return nil, false, err
	}
	slow := data.RateLimit != nil && data.RateLimit.Remaining < fewCalls // A server of one's own may have no limit.
	if data.Repository == nil {
		return nil, slow, &codereview.UnavailableError{
			Availability: codereview.AvailabilityUnknownHost, Hint: "GitHub shows no repository " + project.Owner + "/" + project.Name + " to you.",
		}
	}
	if string(data.Repository["isFork"]) == "true" {
		return nil, slow, &codereview.UnavailableError{
			Availability: codereview.AvailabilityFork, Hint: "Origin is a fork. Open the code review on GitHub.",
		}
	}
	found := make([][]codereview.Review, len(wanted))
	for i := range wanted {
		var branch struct{ Nodes []pullRequest }
		if err := json.Unmarshal(data.Repository["b"+strconv.Itoa(i)], &branch); err != nil {
			return nil, slow, fmt.Errorf("read GitHub's answer: %w", err)
		}
		if known, ok := data.Repository["n"+strconv.Itoa(i)]; ok {
			var one *pullRequest
			if err := json.Unmarshal(known, &one); err != nil {
				return nil, slow, fmt.Errorf("read GitHub's answer: %w", err)
			}
			if one != nil {
				branch.Nodes = append(branch.Nodes, *one)
			}
		}
		for _, one := range branch.Nodes {
			if !one.IsCrossRepository { // A fork may use the same name.
				found[i] = append(found[i], one.toReview(""))
			}
		}
	}
	return found, slow, nil
}

// Read returns a pull request with everything that belongs to it.
func (h Host) Read(ctx context.Context, project codereview.Project, number int) (codereview.Review, error) {
	var data struct {
		Viewer     struct{ Login string }
		Repository *struct{ PullRequest *pullRequest }
	}
	if err := h.query(ctx, project, readQuery, map[string]any{"number": number}, &data); err != nil {
		return codereview.Review{}, err
	}
	if data.Repository == nil || data.Repository.PullRequest == nil {
		return codereview.Review{}, &codereview.RefusedError{Message: "GitHub has no such pull request."}
	}
	return data.Repository.PullRequest.toReview(data.Viewer.Login), nil
}

func (h Host) rest(ctx context.Context, project codereview.Project, method, path string, body any) (string, error) {
	out, err := h.run(ctx, body, "api", "--hostname", project.Server, "--method", method,
		"repos/"+project.Owner+"/"+project.Name+"/"+path, "--input", "-")
	return out, explain(err)
}

// Create opens a pull request.
func (h Host) Create(ctx context.Context, project codereview.Project, review codereview.NewReview) (int, error) {
	out, err := h.rest(ctx, project, "POST", "pulls", map[string]any{
		"title": review.Title, "body": review.Body, "head": review.Branch, "base": review.Base, "draft": review.Draft,
	})
	if err != nil {
		return 0, err
	}
	var created struct{ Number int }
	if err := json.Unmarshal([]byte(out), &created); err != nil || created.Number == 0 {
		return 0, fmt.Errorf("read the new pull request: %w", err)
	}
	return created.Number, nil
}

// Retarget changes the branch that a pull request goes into.
func (h Host) Retarget(ctx context.Context, project codereview.Project, number int, base string) error {
	_, err := h.rest(ctx, project, "PATCH", "pulls/"+strconv.Itoa(number), map[string]any{"base": base})
	return err
}

// Log returns the end of the log of an Actions job.
func (h Host) Log(ctx context.Context, project codereview.Project, logID string) (string, error) {
	args := []string{"api", "--hostname", project.Server, "repos/" + project.Owner + "/" + project.Name + "/actions/jobs/" + logID + "/logs"}
	out, err := h.run(ctx, nil, append(args, "--allow-escape-sequences")...)
	var failed *commandError
	if errors.As(err, &failed) && strings.Contains(failed.stderr, "unknown flag") {
		out, err = h.run(ctx, nil, args...) // An older gh, which prints them anyway.
	}
	if err != nil {
		return "", explain(err)
	}
	return endOfLog(out), nil
}

var (
	escapeSequence = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)
	lineTime       = regexp.MustCompile(`(?m)^\x{FEFF}?\d{4}-\d\d-\d\dT[\d:.]+Z ?`)
)

func endOfLog(log string) string {
	log = lineTime.ReplaceAllString(strings.ReplaceAll(log, "\r", ""), "")
	log = strings.TrimSpace(escapeSequence.ReplaceAllString(log, ""))
	lines := strings.Split(log, "\n")
	if len(lines) > maxLogLines {
		lines = lines[len(lines)-maxLogLines:]
	}
	log = strings.Join(lines, "\n")
	if len(log) > maxLogBytes {
		log = log[len(log)-maxLogBytes:]
	}
	return strings.ToValidUTF8(log, "")
}
