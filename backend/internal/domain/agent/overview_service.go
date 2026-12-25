package agent

import (
	"context"
	"crypto/rand"
	"slices"
	"sync"
	"time"

	"github.com/cgund98/minke/backend/internal/domain/events"
)

const issueCheckInterval = 30 * time.Second

// SessionSummary is a session's row in the list of all sessions.
type SessionSummary struct {
	ID              string
	Status          SessionStatus
	Since           time.Time
	Activity        string
	Hold            HoldReason
	WaitingMessages int
	OpenRequests    int         // What the agent has asked and nobody has answered.
	BackgroundTasks int         // What goes on after a turn, also one that failed.
	Problem         ProblemKind // Why the last turn failed. Empty: it did not.
	Retrying        bool        // The agent tries a failed request again by itself.
}

// OverviewRow is one row of the list of all sessions.
type OverviewRow struct {
	Session *SessionSummary
	Issue   *AppWideIssue
}

// OverviewService holds what concerns all sessions: the list of them, and the
// problem that holds all of them. The Supervisors report to it.
type OverviewService struct {
	events *events.Bus
	list   *RevisionedList[OverviewRow]

	mu          sync.Mutex // Guards what follows. Never held during I/O or a wait.
	summaries   map[string]SessionSummary
	issue       *AppWideIssue
	issueSolved func() // Lets every session look again.
}

// NewOverviewService returns an OverviewService without sessions.
func NewOverviewService(bus *events.Bus) *OverviewService {
	return &OverviewService{
		events: bus, list: NewRevisionedList[OverviewRow](),
		summaries: map[string]SessionSummary{}, issueSolved: func() {},
	}
}

// Overview returns all sessions and app-wide issues. An event tells each change.
func (s *OverviewService) Overview() ListSnapshot[OverviewRow] { return s.list.Snapshot() }

// WorkingSessions returns the IDs of the sessions whose agent would be cut off now: it has
// a turn or a background task under way, waits for an answer, or is about to start.
func (s *OverviewService) WorkingSessions() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := []string{}
	for id, summary := range s.summaries {
		busy := summary.Status == StatusWorking || summary.Status == StatusSettingUp
		if busy || summary.OpenRequests > 0 || summary.BackgroundTasks > 0 {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// RetryIssue goes on in spite of an app-wide issue. Messages that wait go out by
// themselves. It returns the sessions without any, whose turn the issue has cut:
// they have to be asked to continue.
func (s *OverviewService) RetryIssue(issueID string) (cut []string, err error) {
	solved := s.solveIf(func(issue AppWideIssue) bool {
		if issue.ID != issueID {
			return false
		}
		for id, summary := range s.summaries {
			if summary.Problem == issue.Kind && summary.WaitingMessages == 0 {
				cut = append(cut, id)
			}
		}
		return true
	})
	if !solved {
		return nil, ErrNoIssue
	}
	return cut, nil
}

func (s *OverviewService) setSummary(summary SessionSummary) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.summaries[summary.ID] == summary {
		return
	}
	s.summaries[summary.ID] = summary
	s.publishLocked()
}

// addSummary keeps the summary that is there, which may be of a running agent.
func (s *OverviewService) addSummary(summary SessionSummary) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, known := s.summaries[summary.ID]; known {
		return
	}
	s.summaries[summary.ID] = summary
	s.publishLocked()
}

// endSummary says that nothing runs or waits in a session any more.
func (s *OverviewService) endSummary(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	before, known := s.summaries[id]
	ended := SessionSummary{ID: id, Status: StatusStopped, Since: before.Since}
	if !known || before == ended {
		return
	}
	ended.Since = wallClock()
	s.summaries[id] = ended
	s.publishLocked()
}

func (s *OverviewService) removeSummary(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.summaries, id)
	s.publishLocked()
}

func (s *OverviewService) hasIssue() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.issue != nil
}

// reportIssue shows an app-wide problem once, whoever finds it.
func (s *OverviewService) reportIssue(problem Problem) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.issue != nil && s.issue.Kind == problem.Kind {
		return
	}
	s.issue = &AppWideIssue{ID: rand.Text(), Since: wallClock(), Problem: problem}
	s.publishLocked()
}

// solveIssue ends the app-wide issue, whichever it is.
func (s *OverviewService) solveIssue() {
	s.solveIf(func(AppWideIssue) bool { return true })
}

// solveIf ends the app-wide issue if it is the one meant, and says whether it was.
func (s *OverviewService) solveIf(meant func(AppWideIssue) bool) bool {
	s.mu.Lock()
	if s.issue == nil || !meant(*s.issue) {
		s.mu.Unlock()
		return false
	}
	s.issue = nil
	s.publishLocked()
	solved := s.issueSolved
	s.mu.Unlock()
	solved() // Without the lock, because it takes that of the Supervisors.
	return true
}

// whenIssueSolved sets what to call after an issue has ended.
func (s *OverviewService) whenIssueSolved(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.issueSolved = f
}

// watchIssue ends a usage limit when its time has come, until ctx ends. It compares
// the wall clock, because a timer pauses while the computer sleeps.
func (s *OverviewService) watchIssue(ctx context.Context) {
	tick := time.NewTicker(issueCheckInterval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			s.solveIf(func(issue AppWideIssue) bool { return issueIsOver(issue, wallClock()) })
		}
	}
}

// publishLocked shows the sessions and the issue to the windows.
func (s *OverviewService) publishLocked() {
	if change, changed := s.list.ReplaceRows(buildOverviewRows(s.summaries, s.issue)); changed {
		s.events.Publish(NewOverviewChanged(change)) // Never waits. In order, thanks to the lock.
	}
}

func issueIsOver(issue AppWideIssue, now time.Time) bool {
	return !issue.ResetsAt.IsZero() && !now.Before(issue.ResetsAt)
}

func buildOverviewRows(summaries map[string]SessionSummary, issue *AppWideIssue) []Row[OverviewRow] {
	rows := make([]Row[OverviewRow], 0, len(summaries)+1)
	for id, summary := range summaries {
		rows = append(rows, Row[OverviewRow]{Key: "session:" + id, Value: OverviewRow{Session: &summary}})
	}
	if issue != nil {
		rows = append(rows, Row[OverviewRow]{Key: "issue:" + issue.ID, Value: OverviewRow{Issue: issue}})
	}
	return rows
}
