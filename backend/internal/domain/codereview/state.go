package codereview

import (
	"slices"
	"strings"
	"time"

	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/branch"
)

// waitForChecks is how long after a push no check at all means that none has begun yet.
const waitForChecks = time.Minute

// State is everything about a session's code review that people see.
type State struct {
	Availability Availability
	Hint         string
	Host         string
	CheckedAt    time.Time // Zero: never.
	Review       *Review   // Nil when there is none.
	Checks       CheckCounts
	Feedback     []FeedbackItem
	// Retargets is the branch that the next push points the code review at, or "".
	Retargets   string
	Draft       Text
	BaseMissing bool // Origin does not have the source branch, so none can be opened.
	Problem     string
	Busy        string
}

// Text is a title and a description.
type Text struct{ Title, Body string }

// CheckCounts are the checks of the head.
type CheckCounts struct {
	Running, Passed, Failed int
	Waiting                 bool // None has reported on the newest commit yet.
	Failing                 []string
}

// FeedbackItem is something that the agent can be asked to deal with.
type FeedbackItem struct {
	ID      string
	Check   bool
	From    string
	At      time.Time
	File    string
	Line    int
	Text    string
	Outside bool
	Sent    bool

	message agent.MessageID
	began   time.Time
	url     string
	logID   string
}

// Summary is what a list of sessions shows.
type Summary struct {
	Reference        string
	Status           Status
	Approved         bool
	Comments, Failed int // Not sent yet.
}

// feedbackOf returns what is new and what was sent, the oldest first.
func feedbackOf(review Review, isCurrent bool, sent map[string]agent.MessageID) []FeedbackItem {
	var items []FeedbackItem
	add := func(item FeedbackItem, isNew bool) {
		item.message, item.Sent = sent[item.ID], sent[item.ID] != ""
		if isNew || item.Sent {
			items = append(items, item)
		}
	}
	open := review.Status == StatusOpen
	for _, remark := range review.Remarks {
		add(FeedbackItem{
			ID: remark.ID, From: remark.Author, At: remark.At, File: remark.File, Line: remark.Line, Text: remark.Text, Outside: remark.Outside, began: remark.Began,
		}, open && isNews(remark))
	}
	for _, check := range review.Checks {
		if check.Status != CheckFailed {
			continue
		}
		add(FeedbackItem{
			ID: check.ID, Check: true, From: check.Name, At: check.At, File: check.File, Line: check.Line, Text: check.Text, url: check.URL, logID: check.LogID,
		}, open && isCurrent)
	}
	// A thread stays together, at the place of its first remark.
	slices.SortStableFunc(items, func(a, b FeedbackItem) int { return a.place().Compare(b.place()) })
	return items
}

func (i FeedbackItem) place() time.Time {
	if i.began.IsZero() {
		return i.At
	}
	return i.began
}

// isNews says whether somebody expects something to happen because of a remark. A person
// can review their own work, so what they write on the code counts, but not their replies.
func isNews(remark Remark) bool {
	switch remark.Kind {
	case RemarkOnCode:
		return !remark.Resolved && (!remark.Own || !remark.Reply)
	case RemarkSummary:
		return !remark.Own && strings.TrimSpace(remark.Text) != ""
	case RemarkGeneral:
		return !remark.Own && !remark.Bot // Bots report again with every push.
	}
	return false
}

func countChecks(review Review, isCurrent bool, pushed, now time.Time) CheckCounts {
	if !isCurrent && review.Status == StatusOpen {
		return CheckCounts{Waiting: true}
	}
	var counts CheckCounts
	for _, check := range review.Checks {
		switch check.Status {
		case CheckRunning:
			counts.Running++
		case CheckPassed:
			counts.Passed++
		case CheckFailed:
			counts.Failed++
			counts.Failing = append(counts.Failing, check.Name)
		}
	}
	counts.Waiting = len(review.Checks) == 0 && review.Status == StatusOpen && now.Sub(pushed) < waitForChecks
	return counts
}

func summarize(review *Review, isCurrent bool, sent map[string]agent.MessageID) *Summary {
	if review == nil {
		return nil
	}
	summary := &Summary{Reference: review.Reference, Status: review.Status, Approved: review.Decision == DecisionApproved}
	for _, item := range feedbackOf(*review, isCurrent, sent) {
		switch {
		case item.Sent:
		case item.Check:
			summary.Failed++
		default:
			summary.Comments++
		}
	}
	return summary
}

// choose finds the code review of a branch: an open one, or else the one that is known,
// or else one that ended with a commit of this very branch. A name can be used again.
func choose(found []Review, known int, held []string) *Review {
	newest := func(fits func(Review) bool) *Review {
		var best *Review
		for i, review := range found {
			if fits(review) && (best == nil || review.Number > best.Number) {
				best = &found[i]
			}
		}
		return best
	}
	for _, fits := range []func(Review) bool{
		func(r Review) bool { return r.Status == StatusOpen },
		func(r Review) bool { return r.Number == known },
		func(r Review) bool { return slices.Contains(held, r.Head) },
	} {
		if review := newest(fits); review != nil {
			return review
		}
	}
	return nil
}

// draftText suggests a title and a description.
func draftText(commits []branch.Commit, template string) Text {
	if len(commits) == 0 {
		return Text{Body: template}
	}
	text := Text{Title: commits[len(commits)-1].Subject, Body: template}
	if strings.TrimSpace(template) != "" {
		return text
	}
	var why string
	var what strings.Builder
	for _, commit := range slices.Backward(commits) {
		if why == "" {
			why = strings.TrimSpace(commit.Body)
		}
		what.WriteString("- " + commit.Subject + "\n")
	}
	text.Body = "## What\n\n" + what.String()
	if why != "" {
		text.Body = "## Why\n\n" + why + "\n\n" + text.Body
	}
	text.Body = strings.TrimSpace(text.Body)
	return text
}
