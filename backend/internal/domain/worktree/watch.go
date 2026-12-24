package worktree

import (
	"context"
	"errors"
	"time"
)

const (
	lookInterval = 5 * time.Second
	// confirmDelay is when a surprise has to be there still. A checkout or an unzip may
	// replace a folder for a moment.
	confirmDelay = 2 * time.Second
)

// watch looks at each worktree every few seconds, until Minke closes. It asks Git only
// about those that have changed.
func (s *Service) watch() {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-timer.C:
		}
		if err := s.lookAtAll(s.ctx); err != nil && s.ctx.Err() == nil {
			s.logger.Error("could not look at the worktrees", "error", err)
		}
		timer.Reset(lookInterval)
	}
}

func (s *Service) lookAtAll(ctx context.Context) error {
	all, err := s.repository.List(ctx)
	if err != nil {
		return err
	}
	repositories := map[string]bool{}
	var surprises []Worktree
	for _, w := range all {
		if !repositories[w.Repository] {
			repositories[w.Repository] = true
			if err := s.git.KeepIgnored(w.Repository); err != nil {
				s.logger.Warn("could not keep the worktrees out of the project's Git", "error", err)
			}
		}
		if _, surprising := s.look(w); surprising {
			surprises = append(surprises, w)
		}
	}
	if len(surprises) == 0 {
		return nil
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(confirmDelay):
	}
	var failures []error
	for _, w := range surprises {
		failures = append(failures, s.confirm(ctx, w.SessionID))
	}
	return errors.Join(failures...)
}

// look compares a glance with the last one that was dealt with. Somebody else may have found
// a worktree missing that came back before the next look. That glance is not new, but what
// everybody was told is wrong.
func (s *Service) look(w Worktree) (glance Glance, surprising bool) {
	if w.State != StateCreated {
		return glance, false
	}
	glance = s.git.Glance(w)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.jobs[w.SessionID] != nil {
		return glance, false
	}
	before, known := s.glances[w.SessionID]
	if !known && glance.looksReady() {
		s.glances[w.SessionID] = glance
		return glance, false
	}
	isBack := glance.looksReady() && s.overviews[w.SessionID].Condition == ConditionMissing
	return glance, !known || glance != before || isBack
}

// confirm looks again, and stops what runs in a worktree that is gone. A program whose
// folder was moved to the Trash goes on writing there, and the chat would look normal.
// When the whole project is gone, its files are only away with it.
//
// It remembers the glance only then. Others find out the condition too, such as a window
// that reads the branch, but they stop nothing. What fails is tried again.
func (s *Service) confirm(ctx context.Context, sessionID string) error {
	w, err := s.repository.GetByID(ctx, sessionID)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	glance, surprising := s.look(w)
	if !surprising {
		return nil
	}
	status, err := s.inspect(ctx, w)
	if err != nil {
		return err
	}
	s.logger.Info("a worktree has changed", "session", sessionID, "condition", status.Condition)
	if status.Condition != ConditionReady && status.Condition != ConditionProjectMissing {
		if err := s.stopSandbox(ctx, sessionID); err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.glances[sessionID] = glance
	return nil
}
