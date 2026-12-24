package branch

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

// Pick is one commit to make, from one or more old ones.
type Pick struct {
	Commits []string // In the order in which their changes are applied.
	// Identity is the one whose author and date the new commit gets, and its message if
	// Message is empty.
	Identity string
	Message  Message
}

// ConflictError means that a commit of a plan changes the same lines as what is below it
// now. Nothing has changed.
type ConflictError struct {
	Commit string
	Files  []string
}

func (e *ConflictError) Error() string { return "conflicts in " + strings.Join(e.Files, ", ") }

// Carry is a move of the branch for which files change. Snapshot is a commit with all files
// as they were, and Result one with all files as they are to be.
type Carry struct{ From, To, Snapshot, Result string }

// Undo is what can be taken back.
type Undo struct {
	What          string // An Action, or one of the shapes in words.
	Before, After string // Of HEAD.
	// Place is where the changed commit is among the branch's, or -1 for the source branch.
	Place  int
	Origin string // Where it was. A push ends the chance to undo.
	// BaseBranch and BaseCommit are the earlier source, if that was changed.
	BaseBranch, BaseCommit string
	// Carry means that files changed, and have to change back.
	Carry bool
}

// Undoable says what undo takes back.
type Undoable struct {
	What   string
	Commit string // The one that was changed, or "" for the source branch.
}

// Rewritten is what to remember once commits were rewritten.
type Rewritten struct {
	Undo                   Undo
	BaseBranch, BaseCommit string // "" for no change.
	// Retarget means that the code review has to follow to another source branch.
	Retarget bool
}

// Action is a change to commits that are there already.
type Action string

// The actions. ActionRebase is not for Edit.
const (
	ActionReword     Action = "reword"
	ActionSquashInto Action = "squash_into" // Commit into Target, which keeps its place.
	ActionFoldInto   Action = "fold_into"   // Uncommitted changes into Commit.
	ActionMove       Action = "move"
	ActionUncommit   Action = "uncommit" // The newest. Its changes stay in the files.
	ActionDrop       Action = "drop"
	ActionRebase            = "rebase"
)

// The words for what undo takes back.
const (
	undoFold    = "fold"
	undoSquash  = "squash"
	undoMessage = "new message"
)

// Edit is one Action.
type Edit struct {
	Action    Action
	Commit    string
	Target    string
	Position  int // Among the branch's commits. 0 is the newest.
	Message   Message
	SkipHooks bool
	Expected  Expected
}

func (s State) placeOf(commit string) int {
	return slices.IndexFunc(s.Commits, func(c Commit) bool { return c.SHA == commit })
}

func (s State) checkExpected(expected Expected) error {
	if closed := s.closed(); closed != "" {
		return impossible("%s", closed)
	}
	if s.Head != expected.Head || s.Origin != expected.Origin {
		return ErrBranchChanged
	}
	return nil
}

func (s State) checkEdit(e Edit) error {
	if err := s.checkExpected(e.Expected); err != nil {
		return err
	}
	if !s.CanChange {
		return impossible("%s", s.Fixed)
	}
	place := s.placeOf(e.Commit)
	if place < 0 {
		return ErrBranchChanged
	}
	switch e.Action {
	case ActionReword:
		if strings.TrimSpace(e.Message.Subject) == "" {
			return impossible("A commit needs a message.")
		}
	case ActionSquashInto:
		if s.placeOf(e.Target) < 0 {
			return ErrBranchChanged
		}
		if e.Target == e.Commit {
			return impossible("A commit cannot be squashed into itself.")
		}
	case ActionFoldInto:
		if len(s.Files) == 0 {
			return impossible("There is nothing to put into the commit.")
		}
	case ActionMove:
		if e.Position < 0 || e.Position >= len(s.Commits) || e.Position == place {
			return impossible("The commit cannot move there.")
		}
	case ActionUncommit:
		if place != 0 {
			return impossible("Only the newest commit can be taken apart.")
		}
	case ActionDrop:
		if len(s.Commits) == 1 {
			return impossible("It is the only commit of the branch.")
		}
	default:
		return impossible("Minke does not know this action.")
	}
	return nil
}

// rewrite is a plan with what it is for.
type rewrite struct {
	What  string
	Place int // As in Undo.
	Onto  string
	Picks []Pick // The oldest first.
	// Before is what undo goes back to. It is not where the branch is when changes were
	// committed first.
	From, Before string
	Keep         bool // Files stay as they are, whatever the commits hold.
	// BaseBranch is the new source branch. Then Onto is its commit.
	BaseBranch string
}

// planEdit is for everything but the changes that only concern the newest commit. commits
// has the newest first, as everywhere.
func planEdit(commits []Commit, e Edit) (picks []Pick, place int) {
	order := slices.Clone(commits)
	at := slices.IndexFunc(order, func(c Commit) bool { return c.SHA == e.Commit })
	joined := map[string]Pick{}
	place = at
	switch e.Action {
	case ActionReword:
		joined[e.Commit] = Pick{Commits: []string{e.Commit}, Identity: e.Commit, Message: e.Message}
	case ActionSquashInto:
		target := slices.IndexFunc(order, func(c Commit) bool { return c.SHA == e.Target })
		pick := Pick{Commits: []string{e.Target, e.Commit}, Identity: e.Target, Message: joinMessages(order[target].Message, order[at].Subject)}
		if at > target { // The older one goes first, or it would conflict for nothing.
			slices.Reverse(pick.Commits)
		} else {
			target--
		}
		joined[e.Target] = pick
		order, place = slices.Delete(order, at, at+1), target
	case ActionMove:
		moved := order[at]
		order = slices.Insert(slices.Delete(order, at, at+1), e.Position, moved)
		place = e.Position
	case ActionDrop:
		order = slices.Delete(order, at, at+1)
		place = min(at, len(order)-1)
	case ActionFoldInto, ActionUncommit:
	}
	for _, commit := range slices.Backward(order) {
		pick, ok := joined[commit.SHA]
		if !ok {
			pick = Pick{Commits: []string{commit.SHA}, Identity: commit.SHA}
		}
		picks = append(picks, pick)
	}
	return picks, place
}

// joinMessages keeps a message, and adds the other commit as a line of a list.
func joinMessages(message Message, subject string) Message {
	body := strings.TrimSpace(message.Body)
	lines := strings.Split(body, "\n")
	switch {
	case body == "":
		body = "- " + subject
	case strings.HasPrefix(lines[len(lines)-1], "- "):
		body += "\n- " + subject
	default:
		body += "\n\n- " + subject
	}
	return Message{Subject: message.Subject, Body: body}
}

// Edit changes one commit that is there already. When it conflicts with the others, it
// pauses as a rebase does.
func (s *Service) Edit(ctx context.Context, sessionID string, e Edit) (State, error) {
	return s.change(ctx, sessionID, func(state State) error { return state.checkEdit(e) },
		func(ctx context.Context, w worktree.Worktree, state State) error { return s.edit(ctx, w, state, e) })
}

func (s *Service) edit(ctx context.Context, w worktree.Worktree, state State, e Edit) error {
	isNewest := state.Commits[0].SHA == e.Commit
	switch {
	case e.Action == ActionReword && isNewest:
		return s.reshape(ctx, w, state, Steps{Shape: ShapeReword, Message: e.Message, SkipHooks: e.SkipHooks})
	case e.Action == ActionFoldInto && isNewest:
		return s.reshape(ctx, w, state, Steps{Shape: ShapeFold, SkipHooks: e.SkipHooks})
	case e.Action == ActionFoldInto:
		return s.foldInto(ctx, w, state, e)
	case e.Action == ActionUncommit:
		parent := state.Commits[0].Parents[0]
		if err := s.begin(ctx, w, stepRewrite, "Uncommitting", state.Head); err != nil {
			return err
		}
		if err := s.git.MoveBranch(ctx, w, state.Head, parent); err != nil {
			return err
		}
		return s.repository.UpdateRewritten(ctx, w.SessionID, Rewritten{
			Undo: Undo{What: string(e.Action), Before: state.Head, After: parent, Origin: state.Origin},
		})
	}
	what, words := string(e.Action), "Moving the commit"
	switch e.Action {
	case ActionReword:
		what, words = undoMessage, "Saving the message"
	case ActionSquashInto:
		what, words = undoSquash, "Squashing"
	case ActionDrop:
		words = "Dropping the commit"
	case ActionFoldInto, ActionMove, ActionUncommit:
	}
	if err := s.begin(ctx, w, stepRewrite, words, state.Head); err != nil {
		return err
	}
	picks, place := planEdit(state.Commits, e)
	return s.apply(ctx, w, state, rewrite{
		What: what, Place: place, Onto: state.Commits[len(state.Commits)-1].Parents[0], Picks: picks,
		From: state.Head, Before: state.Head, Keep: e.Action == ActionReword,
	})
}

// foldInto commits the changes first, so that hooks see them. A crash after that leaves one
// commit too many, and loses nothing.
func (s *Service) foldInto(ctx context.Context, w worktree.Worktree, state State, e Edit) error {
	if err := s.begin(ctx, w, stepRewrite, "Committing", state.Head); err != nil {
		return err
	}
	place := state.placeOf(e.Commit)
	if err := s.git.CommitAll(ctx, w, state.Commits[place].Message, e.SkipHooks); err != nil {
		return err
	}
	head, err := s.git.HeadOf(ctx, w)
	if err != nil {
		return err
	}
	commits := append([]Commit{{SHA: head}}, state.Commits...)
	picks, _ := planEdit(commits, Edit{Action: ActionSquashInto, Commit: head, Target: e.Commit})
	for i, pick := range picks {
		if pick.Identity == e.Commit {
			picks[i].Message = Message{} // It keeps its own.
		}
	}
	err = s.apply(ctx, w, state, rewrite{
		What: undoFold, Place: place, Onto: state.Commits[len(state.Commits)-1].Parents[0], Picks: picks,
		From: head, Before: state.Head, Keep: true,
	})
	var stopped *StoppedError
	if errors.As(err, &stopped) {
		// Nothing came of it, so the changes are uncommitted again.
		return errors.Join(err, s.git.ResetTo(ctx, w, state.Head))
	}
	return err
}

// apply does a plan, or pauses in the middle of it.
func (s *Service) apply(ctx context.Context, w worktree.Worktree, state State, r rewrite) error {
	made, err := s.git.Rewrite(ctx, w, r.Onto, r.Picks)
	var conflict *ConflictError
	if errors.As(err, &conflict) {
		return s.pause(ctx, w, state, r)
	}
	if err != nil {
		return err
	}
	tip := r.Onto
	for _, commit := range made {
		tip = cmp.Or(commit, tip)
	}
	if tip == r.From && r.BaseBranch == "" {
		return nil
	}
	return s.land(ctx, w, r.From, tip, r.Keep, r.remember(w, state.Origin, tip))
}

func (r rewrite) remember(w worktree.Worktree, origin, tip string) Rewritten {
	result := Rewritten{Undo: Undo{What: r.What, Before: r.Before, After: tip, Place: r.Place, Origin: origin, Carry: !r.Keep}}
	if r.BaseBranch != "" {
		result.BaseBranch, result.BaseCommit, result.Retarget = r.BaseBranch, r.Onto, r.BaseBranch != w.BaseBranch
		result.Undo.BaseBranch, result.Undo.BaseCommit = w.BaseBranch, w.BaseCommit
	}
	return result
}

// land moves the branch to commits that are made already. Unless keep is set, the files go
// with it, and uncommitted changes stay on top.
func (s *Service) land(ctx context.Context, w worktree.Worktree, from, to string, keep bool, then Rewritten) error {
	if !keep {
		same, err := s.git.SameContent(ctx, w, from, to)
		if err != nil {
			return err
		}
		keep = same
	}
	if keep {
		if from != to {
			if err := s.git.MoveBranch(ctx, w, from, to); err != nil {
				return err
			}
		}
		return s.repository.UpdateRewritten(ctx, w.SessionID, then)
	}
	carry, err := s.git.PrepareCarry(ctx, w, from, to)
	if err != nil {
		return err
	}
	if err := s.note(ctx, w, UnfinishedStep{Kind: stepCarry, Head: from, Carry: carry, Then: then}); err != nil {
		return err
	}
	if err := s.git.Carry(ctx, w, carry); err != nil {
		return err
	}
	return s.repository.UpdateRewritten(ctx, w.SessionID, then)
}
