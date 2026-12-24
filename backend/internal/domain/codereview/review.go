// Package codereview follows the code reviews of the sessions' branches: it finds and
// opens them, says what is new, and sends that to the agent. It knows no host by name.
// Merging is the business of the host.
package codereview

import (
	"errors"
	"time"
)

// Project is a repository on a review host.
type Project struct{ Server, Owner, Name string }

// Status is what became of a code review.
type Status string

// The statuses.
const (
	StatusOpen   Status = "open"
	StatusMerged Status = "merged"
	StatusClosed Status = "closed"
)

// Decision is what the reviewers say.
type Decision string

// The decisions.
const (
	DecisionNone             Decision = "none" // Nobody has to review it.
	DecisionAwaited          Decision = "awaited"
	DecisionApproved         Decision = "approved"
	DecisionChangesRequested Decision = "changes_requested"
)

// NeedsRebase is what keeps the host from merging, and a rebase solves.
type NeedsRebase string

// The reasons.
const (
	NeedsRebaseNot       NeedsRebase = ""
	NeedsRebaseConflicts NeedsRebase = "conflicts"
	NeedsRebaseBehind    NeedsRebase = "behind"
)

// Review is a code review as its host describes it.
type Review struct {
	Number      int
	Reference   string // As the host writes it, such as "#219".
	Title       string
	URL         string
	Draft       bool
	Base        string // The branch that it goes into.
	BaseHead    string // Its newest commit there.
	Head        string // The commit that it is at.
	Status      Status
	Decision    Decision
	NeedsRebase NeedsRebase
	// Version differs when something may have changed. A listed review has no checks and
	// no remarks yet.
	Version string
	Checks  []Check
	Remarks []Remark
}

// CheckStatus is how far a check is.
type CheckStatus string

// The statuses of checks.
const (
	CheckRunning CheckStatus = "running"
	CheckPassed  CheckStatus = "passed"
	CheckFailed  CheckStatus = "failed"
)

// Check is one that the host runs on the head.
type Check struct {
	ID     string // Another one when it runs again.
	Name   string
	Status CheckStatus
	At     time.Time
	URL    string
	Text   string // Why it failed, as far as the host says.
	File   string
	Line   int
	LogID  string // Empty: it has no log that can be read.
}

// RemarkKind is where somebody wrote something.
type RemarkKind string

// The kinds of remarks.
const (
	RemarkOnCode  RemarkKind = "on_code"
	RemarkSummary RemarkKind = "summary" // Of one person's review.
	RemarkGeneral RemarkKind = "general"
)

// Remark is what one person wrote.
type Remark struct {
	ID       string
	Kind     RemarkKind
	Author   string
	Own      bool // By the person who is signed in.
	Bot      bool
	Outside  bool // Its author does not belong to the project. Anyone can write in a public one.
	At       time.Time
	Began    time.Time // When its thread did. Zero without one.
	File     string
	Line     int // 0 when the code has changed since.
	Text     string
	Reply    bool
	Resolved bool
}

// Availability is why there may be nothing to show.
type Availability string

// The availabilities.
const (
	AvailabilityReady        Availability = "ready"
	AvailabilityNotInstalled Availability = "not_installed"
	AvailabilitySignedOut    Availability = "signed_out"
	AvailabilityUnknownHost  Availability = "unknown_host"
	AvailabilityFork         Availability = "fork"
	AvailabilityUnreachable  Availability = "unreachable"
)

// UnavailableError is a host that gave no answer.
type UnavailableError struct {
	Availability Availability
	Hint         string // What to do about it, for people.
}

func (e *UnavailableError) Error() string { return e.Hint }

// RefusedError is what the host has refused, in its own words.
type RefusedError struct{ Message string }

func (e *RefusedError) Error() string { return e.Message }

// Errors of the Service.
var (
	ErrReviewChanged = errors.New("the code review has changed since it was shown")
	ErrNoReview      = errors.New("the branch has no open code review")
)
