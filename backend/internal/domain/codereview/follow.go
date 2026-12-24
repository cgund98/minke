package codereview

import (
	"context"
	"errors"
	"time"

	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

const (
	// tick is how often to see whether it is time to ask.
	tick = 5 * time.Second
	// askAgain is the least time between two questions for the same person.
	askAgain = 10 * time.Second

	soonInterval    = 15 * time.Second
	usualInterval   = time.Minute
	patientInterval = 5 * time.Minute
	// freshFor is how long after a push things are expected to happen.
	freshFor = 2 * time.Minute
)

// schedule is when to ask about a repository again.
type schedule struct {
	next    time.Time
	running bool
}

// follow asks the hosts, as no host can call a desktop app. When no window is open,
// nobody is asked.
func (s *Service) follow() {
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	for {
		if s.bus.HasSubscribers() {
			s.askDue()
		}
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) askDue() {
	all, err := s.sessions.List(s.ctx)
	if err != nil {
		if s.ctx.Err() == nil {
			s.logger.Error("could not list the sessions to follow", "error", err)
		}
		return
	}
	byRepository := map[string][]worktree.Worktree{}
	for _, w := range all {
		if w.State == worktree.StateCreated && !s.isOver(w.SessionID) {
			byRepository[w.Repository] = append(byRepository[w.Repository], w)
		}
	}
	for repository, sessions := range byRepository {
		if !s.begin(repository) {
			continue
		}
		s.start(func() {
			ctx, cancel := context.WithTimeout(s.ctx, askTimeout)
			defer cancel()
			if err := s.look(ctx, repository, sessions, false); err != nil && s.ctx.Err() == nil {
				s.logger.Info("could not follow the code reviews of a repository", "error", err)
			}
		})
	}
}

// isOver says whether nothing more is expected. Its window still asks.
func (s *Service) isOver(sessionID string) bool {
	review := s.known(sessionID).review
	return review != nil && review.Status != StatusOpen
}

func (s *Service) begin(repository string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	at := s.repositories[repository]
	if at == nil {
		at = &schedule{}
		s.repositories[repository] = at
	}
	if at.running || time.Now().Before(at.next) {
		return false
	}
	at.running = true
	return true
}

// soon lets the next questions about a repository not wait.
func (s *Service) soon(repository string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if at := s.repositories[repository]; at != nil && time.Until(at.next) > soonInterval {
		at.next = time.Now().Add(soonInterval)
	}
}

// look asks the host about sessions of one repository. again is for a person who waits:
// then something that failed before is tried again.
func (s *Service) look(ctx context.Context, repository string, sessions []worktree.Worktree, again bool) error {
	defer s.asking.Lock(repository)()
	return s.ask(ctx, repository, sessions, again)
}

func (s *Service) ask(ctx context.Context, repository string, sessions []worktree.Worktree, again bool) error {
	slow, err := s.askHost(ctx, repository, sessions, again)
	if !again {
		s.plan(repository, sessions, slow || err != nil)
	}
	var refused *RefusedError
	if errors.As(err, &refused) { // Such as an organization that wants another sign-in.
		err = &UnavailableError{Availability: AvailabilityUnreachable, Hint: refused.Message}
	}
	var unavailable *UnavailableError
	if !errors.As(err, &unavailable) {
		return err
	}
	for _, w := range sessions {
		stored, err := s.repository.GetByID(ctx, w.SessionID)
		if err != nil {
			return err
		}
		s.change(w.SessionID, stored.Sent, func(f *followed) {
			f.availability, f.hint, f.askedAt = unavailable.Availability, unavailable.Hint, time.Now()
		})
	}
	return nil
}

func (s *Service) plan(repository string, sessions []worktree.Worktree, patient bool) {
	interval := usualInterval
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, w := range sessions {
		f := s.followed[w.SessionID]
		if f == nil {
			continue
		}
		if time.Since(f.pushedAt) < freshFor || f.review != nil && countChecks(*f.review, f.isCurrent, f.pushedAt, time.Now()).Running > 0 {
			interval = soonInterval
		}
	}
	if patient {
		interval = patientInterval
	}
	if at := s.repositories[repository]; at != nil {
		at.next, at.running = time.Now().Add(interval), false
	}
}

func (s *Service) askHost(ctx context.Context, repository string, sessions []worktree.Worktree, again bool) (slow bool, err error) {
	project, err := s.host.Find(ctx, repository)
	if err != nil {
		return false, err
	}
	var asked []*question
	var wanted []Wanted
	for _, w := range sessions {
		q := &question{Worktree: w}
		if q.stored, err = s.repository.GetByID(ctx, w.SessionID); err != nil {
			return false, err
		}
		if q.origin, q.held, err = s.positionOf(ctx, w.SessionID); err != nil {
			s.logger.Info("could not read where a branch is", "session", w.SessionID, "error", err)
			continue // Such as a worktree that is gone.
		}
		if q.origin == "" && q.stored.Number == 0 {
			if err := s.store(ctx, q, nil); err != nil { // It was never pushed.
				return false, err
			}
			continue
		}
		asked = append(asked, q)
		wanted = append(wanted, Wanted{Branch: w.Branch, Number: q.stored.Number})
	}
	if len(asked) == 0 {
		return false, nil
	}
	found, slow, err := s.host.List(ctx, project, wanted)
	if err != nil {
		return slow, err
	}
	for i, q := range asked {
		if err := s.take(ctx, project, q, found[i], again); err != nil {
			return slow, err
		}
	}
	return slow, nil
}

// question is a session that the host is asked about.
type question struct {
	worktree.Worktree
	stored Stored
	origin string
	held   []string
}

func (s *Service) positionOf(ctx context.Context, sessionID string) (origin string, held []string, err error) {
	position, err := s.branches.Position(ctx, sessionID)
	return position.Origin, position.Held, err
}

// take stores the answer about one session, and reads the rest of it if that is new.
func (s *Service) take(ctx context.Context, project Project, q *question, found []Review, again bool) error {
	listed := choose(found, q.stored.Number, q.held)
	if listed == nil {
		return s.store(ctx, q, nil)
	}
	review := *listed
	known := s.known(q.SessionID).review
	unchanged := known != nil && known.Number == review.Number && known.Version == review.Version
	if unchanged && !again && !isRunning(*known) {
		review = *known
	} else {
		var err error
		if review, err = s.host.Read(ctx, project, listed.Number); err != nil {
			return err
		}
		review.Version = listed.Version
	}
	status := review.Status
	if status == StatusOpen {
		status = "" // It may change while Minke is closed.
	}
	if review.Number != q.stored.Number || status != q.stored.Status {
		if err := s.repository.UpdateReview(ctx, q.SessionID, review.Number, status); err != nil {
			return err
		}
	}
	if err := s.store(ctx, q, &review); err != nil {
		return err
	}
	if review.Status == StatusOpen && review.Head != q.origin {
		s.branches.HostSaw(q.SessionID, review.Head, again)
	}
	if review.Status == StatusOpen && review.Base == q.BaseBranch {
		s.branches.HostSawBase(q.SessionID, listed.BaseHead)
	}
	return nil
}

func isRunning(review Review) bool {
	for _, check := range review.Checks {
		if check.Status == CheckRunning {
			return true
		}
	}
	return false
}

func (s *Service) store(ctx context.Context, q *question, review *Review) error {
	stored, err := s.repository.GetByID(ctx, q.SessionID) // Feedback may have been sent while the host was asked.
	if err != nil {
		return err
	}
	s.change(q.SessionID, stored.Sent, func(f *followed) {
		now := time.Now()
		f.availability, f.hint, f.checkedAt, f.askedAt = AvailabilityReady, "", now, now
		f.review, f.isCurrent = review, review != nil && review.Head == q.origin
	})
	return nil
}
