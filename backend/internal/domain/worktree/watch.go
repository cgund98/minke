package worktree

import (
	"context"
	"errors"
	"slices"
	"time"
)

const (
	lookInterval = 5 * time.Second
	// confirmDelay is when a surprise has to be there still. A checkout or an unzip may
	// replace a folder for a moment.
	confirmDelay = 2 * time.Second
)

// watch looks at each worktree, and each project folder that a session works in, every few
// seconds, until Minke closes. It asks Git only about worktrees that have changed.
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
	folders, err := s.repository.ListProjectFolders(ctx)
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
	var surprisingFolders []string
	for _, f := range folders {
		if _, surprising := s.compare(f.SessionID, s.glanceAt(f)); surprising {
			surprisingFolders = append(surprisingFolders, f.SessionID)
		}
	}
	if len(surprises)+len(surprisingFolders) == 0 {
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
	if len(surprisingFolders) > 0 {
		failures = append(failures, s.confirmFolders(ctx, surprisingFolders))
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
	return s.compare(w.SessionID, s.git.Glance(w))
}

func (s *Service) compare(sessionID string, glance Glance) (_ Glance, surprising bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.jobs[sessionID] != nil {
		return glance, false
	}
	before, known := s.glances[sessionID]
	if !known && glance.looksReady() {
		s.glances[sessionID] = glance
		return glance, false
	}
	condition := s.overviews[sessionID].Condition
	isBack := glance.looksReady() && (condition == ConditionMissing || condition == ConditionProjectMissing)
	return glance, !known || glance != before || isBack
}

// confirmFolders is confirm for sessions that work in a project's folder. Without it, they
// have nothing: their agent is stopped, or it would go on in the Trash.
func (s *Service) confirmFolders(ctx context.Context, sessionIDs []string) error {
	folders, err := s.repository.ListProjectFolders(ctx) // Some may be deleted by now.
	if err != nil {
		return err
	}
	var failures []error
	for _, f := range folders {
		if !slices.Contains(sessionIDs, f.SessionID) {
			continue
		}
		glance, surprising := s.compare(f.SessionID, s.glanceAt(f))
		if !surprising {
			continue
		}
		status := glance.projectFolderStatus()
		s.setStatus(f.SessionID, status)
		s.logger.Info("the project folder of a session has changed", "session", f.SessionID, "condition", status.Condition)
		if status.Condition != ConditionReady {
			if err := s.stopSandbox(ctx, f.SessionID); err != nil {
				failures = append(failures, err)
				continue // Tried again.
			}
		}
		s.mu.Lock()
		s.glances[f.SessionID] = glance
		s.mu.Unlock()
	}
	return errors.Join(failures...)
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
