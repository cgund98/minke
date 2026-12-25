package branch

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

// fetchBaseInterval is for a source branch that no host watches. A fetch can make an SSH
// agent ask the person for approval, so it only happens when they look at the branch.
const fetchBaseInterval = 10 * time.Minute

// Paused is a rebase that waits for a person. It is stored, because Git does not know what
// it was for.
type Paused struct {
	What  string // As in Undo.
	Place int
	// Head is where the branch is, and Before what undo and cancel go back to.
	Head, Before string
	Onto         string
	BaseBranch   string // The new source branch, or "".
	Origin       string
	SetAside     string // A commit with all uncommitted changes.
	// Files had a conflict when it stopped, and are as they were then.
	Files []ConflictFile
	// Looked means that the agent has had a turn since. Then it has decided about files in
	// which nothing shows that.
	Looked bool
}

// ConflictFile is a file that both sides have changed.
type ConflictFile struct {
	Path string
	Hash string // Of its content, or "" if it is not there.
	// Marked means that it has conflict markers. A file that one side has deleted never has
	// any, and neither has a binary one.
	Marked bool
}

// PausedAt is where a rebase has stopped.
type PausedAt struct {
	Commit        string
	Number, Total int            // Of the commits to make.
	Files         []ConflictFile // As they are now.
	Unmerged      []string       // Those that nobody has staged.
}

// PausedState is a paused rebase as people see it.
type PausedState struct {
	What       string
	BaseBranch string // That it goes onto, or "" if it stays on its own.
	Commit     string // That conflicts.
	// Files still have a conflict. Without any, the rebase can go on.
	Files         []string
	Number, Total int
}

func describePause(p Paused, at PausedAt) *PausedState {
	state := &PausedState{What: p.What, BaseBranch: p.BaseBranch, Commit: at.Commit, Number: at.Number, Total: at.Total}
	for _, now := range at.Files {
		if isOpen(p, now, slices.Contains(at.Unmerged, now.Path)) {
			state.Files = append(state.Files, now.Path)
		}
	}
	return state
}

// isOpen says whether a conflict is not decided yet.
func isOpen(p Paused, now ConflictFile, unmerged bool) bool {
	if now.Marked {
		return true
	}
	place := slices.IndexFunc(p.Files, func(f ConflictFile) bool { return f.Path == now.Path })
	if place < 0 || p.Files[place].Marked {
		return false
	}
	return unmerged && !p.Looked && p.Files[place].Hash == now.Hash
}

// How a paused rebase was ended, if not by Minke.
type howEnded int

const (
	endedElsewhere howEnded = iota
	endedBack               // The branch has its old commits.
	endedDone               // It has the new ones.
)

func (s Snapshot) howEnded(p Paused) howEnded {
	switch {
	case s.Operation || s.CheckedOut == "":
		return endedElsewhere
	case s.Head == p.Head || s.Head == p.Before || s.HasOldHead:
		return endedBack
	case s.RebasedTo != "":
		return endedDone
	}
	return endedElsewhere
}

// Rebase puts the branch's own commits on top of its source branch, or of another one,
// which is its source from then on.
func (s *Service) Rebase(ctx context.Context, sessionID, base string, expected Expected) (State, error) {
	return s.change(ctx, sessionID, func(state State) error {
		if err := state.checkExpected(expected); err != nil {
			return err
		}
		if !state.CanChange {
			return impossible("%s", state.Fixed)
		}
		if base == state.Name {
			return impossible("A branch cannot go onto itself.")
		}
		return nil
	}, func(ctx context.Context, w worktree.Worktree, state State) error {
		if base == "" {
			base = w.BaseBranch
		}
		if err := s.begin(ctx, w, stepRewrite, "Rebasing on "+base, state.Head); err != nil {
			return err
		}
		if state.HasOrigin {
			if err := s.fetchBase(ctx, w, base); err != nil {
				return err
			}
		}
		tip, err := s.git.BaseTip(ctx, w, base)
		if err != nil {
			return err
		}
		if tip == "" {
			return &StoppedError{Problem: Problem{Kind: ProblemCommit, Message: "There is no branch `" + base + "` any more."}}
		}
		if base == w.BaseBranch && (tip == w.BaseCommit || state.BaseTip == tip && state.BehindCount == 0) {
			return nil // It is on it already.
		}
		return s.apply(ctx, w, state, rewrite{
			What: ActionRebase, Place: -1, Onto: tip, Picks: picksOf(state.Commits), From: state.Head, Before: state.Head, BaseBranch: base,
		})
	})
}

func picksOf(commits []Commit) (picks []Pick) {
	for _, commit := range slices.Backward(commits) {
		picks = append(picks, Pick{Commits: []string{commit.SHA}, Identity: commit.SHA})
	}
	return picks
}

func (s *Service) fetchBase(ctx context.Context, w worktree.Worktree, base string) error {
	defer s.origins.Lock(w.Repository + "\x00" + base)() // Other sessions may have the same.
	err := s.git.FetchBase(ctx, w, base)
	var refused *worktree.RefusedError
	if errors.As(err, &refused) {
		return &StoppedError{Problem: Problem{
			Kind: ProblemFetch, Message: "Git could not ask origin for the newest `" + base + "`. Nothing was changed.", Output: refused.Output,
		}}
	}
	return err
}

// Opened is for a person who looks at the branch: the source branch is fetched if that was
// not done lately. It does not wait.
func (s *Service) Opened(sessionID string) {
	s.start(func() {
		if err := s.fetchBaseOf(s.ctx, sessionID, ""); err != nil && s.ctx.Err() == nil && !hasNoBranch(err) {
			s.logger.Info("could not fetch the source branch", "session", sessionID, "error", err)
		}
	})
}

// HostSawBase tells that a review host has seen the source branch at a commit. Each commit
// is fetched once.
func (s *Service) HostSawBase(sessionID, commit string) {
	if commit == "" {
		return
	}
	s.start(func() {
		if err := s.fetchBaseOf(s.ctx, sessionID, commit); err != nil && s.ctx.Err() == nil {
			s.logger.Info("could not fetch the source branch", "session", sessionID, "error", err)
		}
	})
}

// fetchBaseOf fetches when a host has seen another commit, or, without one, when the last
// time is long ago.
func (s *Service) fetchBaseOf(ctx context.Context, sessionID, seen string) error {
	ctx, cancel := context.WithTimeout(ctx, StepTimeout)
	defer cancel()
	w, err := s.ready(ctx, sessionID)
	if err != nil || w.BaseBranch == "" {
		return err
	}
	key := w.Repository + "\x00" + w.BaseBranch
	s.mu.Lock()
	last := s.bases[key]
	due := seen == "" && time.Since(last.at) > fetchBaseInterval || seen != "" && seen != last.seen
	if due || seen != "" {
		s.bases[key] = baseLook{at: time.Now(), seen: seen}
	}
	s.mu.Unlock()
	if !due {
		return nil
	}
	before, err := s.git.BaseTip(ctx, w, w.BaseBranch)
	if err != nil || before != "" && before == seen {
		return err
	}
	state, err := s.read(ctx, w)
	if err != nil || !state.HasOrigin {
		return err
	}
	if err := s.fetchBase(ctx, w, w.BaseBranch); err != nil {
		return err
	}
	after, err := s.git.BaseTip(ctx, w, w.BaseBranch)
	if err == nil && after != before {
		s.Refresh(sessionID)
	}
	return err
}

// baseLook is when a source branch was last looked at, and where a host has seen it.
type baseLook struct {
	at   time.Time
	seen string
}

// pause lets Git itself do the plan, up to the conflict. Until it is done, the branch does
// not move.
func (s *Service) pause(ctx context.Context, w worktree.Worktree, state State, r rewrite) error {
	setAside, err := s.git.SetAside(ctx, w)
	if err != nil {
		return err
	}
	p := Paused{
		What: r.What, Place: r.Place, Head: r.From, Before: r.Before, Onto: r.Onto, BaseBranch: r.BaseBranch, Origin: state.Origin, SetAside: setAside,
	}
	if err := s.repository.UpdatePaused(ctx, w.SessionID, &p); err != nil {
		return err
	}
	// From here on, a crash is answered with cancel.
	if err := s.note(ctx, w, UnfinishedStep{Kind: stepPause, Head: r.From}); err != nil {
		return err
	}
	if err := s.git.StartRebase(ctx, w, setAside, r.Onto, r.Picks); err != nil {
		if ctx.Err() != nil {
			return err
		}
		return errors.Join(err, s.abandon(ctx, w, p, false))
	}
	return s.stoppedOrDone(ctx, w, p)
}

// stoppedOrDone is for a rebase that Git has just gone on with.
func (s *Service) stoppedOrDone(ctx context.Context, w worktree.Worktree, p Paused) error {
	at, err := s.git.PausedAt(ctx, w, p.Head, nil)
	if err != nil {
		return err
	}
	if at == nil {
		head, err := s.git.HeadOf(ctx, w)
		if err != nil {
			return err
		}
		return s.finish(ctx, w, p, head)
	}
	p.Files, p.Looked = at.Files, false
	return s.repository.UpdatePaused(ctx, w.SessionID, &p)
}

// finish puts back what was set aside, once a rebase has ended at head. The branch may have
// new commits on top by now. Then nothing can be undone, as that would drop them.
func (s *Service) finish(ctx context.Context, w worktree.Worktree, p Paused, head string) error {
	back, err := s.git.PutBack(ctx, w, p.SetAside)
	if err != nil {
		return err
	}
	r := rewrite{What: p.What, Place: p.Place, Onto: p.Onto, Before: p.Before, BaseBranch: p.BaseBranch, Keep: p.What == undoFold}
	if err := s.repository.UpdateRewritten(ctx, w.SessionID, r.remember(w, p.Origin, head)); err != nil {
		return err
	}
	message := "The rebase is done."
	if len(back.Conflicts) > 0 {
		message += " Your uncommitted changes conflict with it in " + codeList(back.Conflicts) + "."
	}
	if len(back.Mine) > 0 {
		message += " It has changed " + codeList(back.Mine) + " too. Your uncommitted version is in place, and the other one in the last commit."
	}
	if len(back.Left) > 0 {
		message += " " + s.notPutBack(w, p, back.Left)
	} else if err := s.git.ForgetSetAside(ctx, w, p.SetAside); err != nil { // All of it is in the files.
		return err
	}
	if len(back.Conflicts)+len(back.Mine)+len(back.Left) == 0 {
		return nil
	}
	return &StoppedError{Problem: Problem{Kind: ProblemPutBack, Files: back.Conflicts, Message: message}}
}

func (s *Service) notPutBack(w worktree.Worktree, p Paused, left []string) string {
	return fmt.Sprintf("Some files were edited in the meantime, so your earlier changes to them were not put back: %s. They are in `%s`.",
		codeList(left), s.git.SetAsideRef(w, p.SetAside))
}

func codeList(paths []string) string { return "`" + strings.Join(paths, "`, `") + "`" }

// abandon leaves everything as it was before. overwrite is for a person who has just asked for
// that. Otherwise somebody may have gone on working, and what they wrote stays.
func (s *Service) abandon(ctx context.Context, w worktree.Worktree, p Paused, overwrite bool) error {
	left, err := s.git.CancelRebase(ctx, w, p.Head, p.SetAside, overwrite)
	if err != nil {
		return err
	}
	head, err := s.git.HeadOf(ctx, w)
	if err != nil {
		return err
	}
	if p.Before != p.Head && head == p.Head { // Changes were committed for it.
		if err := s.git.ResetTo(ctx, w, p.Before); err != nil {
			return err
		}
	}
	if err := s.repository.UpdatePaused(ctx, w.SessionID, nil); err != nil {
		return err
	}
	if len(left) > 0 {
		return &StoppedError{Problem: Problem{Kind: ProblemPutBack, Message: "The rebase was canceled. " + s.notPutBack(w, p, left)}}
	}
	return s.git.ForgetSetAside(ctx, w, p.SetAside)
}

// ContinueRebase goes on with a paused rebase, with the files as they are. It may stop
// again at the next commit.
func (s *Service) ContinueRebase(ctx context.Context, sessionID string, expected Expected) (State, error) {
	return s.changePaused(ctx, sessionID, expected, func(state State) error {
		if len(state.Paused.Files) > 0 {
			return impossible("There is still a conflict in %s.", codeList(state.Paused.Files))
		}
		return nil
	}, stepContinue, "Rebasing", func(ctx context.Context, w worktree.Worktree, p Paused) error {
		if err := s.git.ContinueRebase(ctx, w, p.SetAside); err != nil {
			return err
		}
		return s.stoppedOrDone(ctx, w, p)
	})
}

// CancelRebase ends a paused rebase. Everything is as it was before it.
func (s *Service) CancelRebase(ctx context.Context, sessionID string, expected Expected) (State, error) {
	return s.changePaused(ctx, sessionID, expected, func(State) error { return nil }, stepPause, "Canceling the rebase",
		func(ctx context.Context, w worktree.Worktree, p Paused) error { return s.abandon(ctx, w, p, true) })
}

func (s *Service) changePaused(ctx context.Context, sessionID string, expected Expected, check func(State) error, kind, words string, work func(context.Context, worktree.Worktree, Paused) error) (State, error) {
	return s.change(ctx, sessionID, func(state State) error {
		switch {
		case state.PauseLost && kind == stepPause:
			return nil
		case state.Paused == nil:
			return impossible("No rebase is paused.")
		case state.Head != expected.Head || state.Origin != expected.Origin:
			return ErrBranchChanged
		}
		return check(state)
	}, func(ctx context.Context, w worktree.Worktree, state State) error {
		stored, err := s.repository.GetByID(ctx, sessionID)
		if err != nil {
			return err
		}
		if state.PauseLost {
			return s.repository.UpdatePaused(ctx, sessionID, nil) // What was set aside stays in its ref.
		}
		if err := s.begin(ctx, w, kind, words, state.Head); err != nil {
			return err
		}
		return work(ctx, w, *stored.Paused)
	})
}

// errSettled means that somebody else was faster to settle.
var errSettled = errors.New("the rebase was settled already")

// settle is for a paused rebase that somebody has finished or aborted in a terminal. It
// does nothing when it does not know what became of it.
func (s *Service) settle(ctx context.Context, sessionID string) (State, error) {
	return s.change(ctx, sessionID, func(state State) error {
		if !state.isEnded {
			return errSettled // The problem that the other one has noted has to stay.
		}
		return nil
	}, func(ctx context.Context, w worktree.Worktree, state State) error {
		stored, err := s.repository.GetByID(ctx, sessionID)
		if err != nil || stored.Paused == nil {
			return err
		}
		s.setBusy(sessionID, "Putting your changes back")
		switch state.howEnded(*stored.Paused) {
		case endedBack:
			return s.abandon(ctx, w, *stored.Paused, false)
		case endedDone:
			return s.finish(ctx, w, *stored.Paused, state.RebasedTo)
		case endedElsewhere:
		}
		return nil
	})
}

// noteLooked remembers that the agent has had a turn at a conflict.
func (s *Service) noteLooked(ctx context.Context, sessionID string) error {
	stored, err := s.repository.GetByID(ctx, sessionID)
	if err != nil || stored.Paused == nil || stored.Paused.Looked {
		return err
	}
	return s.repository.UpdateLooked(ctx, sessionID, *stored.Paused)
}
