// Package branch reads what is on a session's branch, and does what a person asks for:
// commit, fold, squash, reword, undo, push, and bring in what others have pushed. What
// Git says is never stored, so a commit made in a terminal is as good as one made here.
package branch

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

// FileChange is how much changed in one file.
type FileChange struct {
	Path           string
	Added, Removed int
	Binary         bool // Then nothing was counted.
}

// Message is a commit's.
type Message struct{ Subject, Body string }

// Text returns the message as Git stores it.
func (m Message) Text() string {
	subject, body := strings.TrimSpace(m.Subject), strings.TrimSpace(m.Body)
	if body == "" {
		return subject + "\n"
	}
	return subject + "\n\n" + body + "\n"
}

// Commit is one of the branch.
type Commit struct {
	SHA         string
	Parents     []string
	AuthorName  string
	AuthorEmail string
	AuthorDate  string // As Git writes it. Only to compare.
	Message
	Files []FileChange
}

// Snapshot is what Git says about a branch at one moment.
type Snapshot struct {
	Head       string
	CheckedOut string // The branch, or "" when none is.
	// Operation means that a merge, a rebase, or a cherry-pick is under way.
	Operation bool
	// BaseExists is false when the branch that the session started from was deleted.
	BaseExists bool
	// BaseOnOrigin says whether origin has that branch, as far as Git has heard.
	BaseOnOrigin bool
	HasOrigin    bool // Whether there is a remote called origin.
	UserEmail    string
	Files        []FileChange // Not committed. New files count.
	// Commits are those that the base does not have. The newest comes first, also below.
	Commits []Commit
	// Origin is the commit that origin's branch was at when Git last heard of it. Empty: it
	// was never pushed.
	Origin string
	// OnlyOnOrigin are commits that a push would remove.
	OnlyOnOrigin []Commit
	// NeverOurs are the hashes among OnlyOnOrigin that this branch has never held, by its
	// reflog. So "I squashed this away" and "somebody pushed this" look different, also
	// when the squash was made in a terminal.
	NeverOurs []string
	// AheadOfOrigin are the hashes among Commits that origin does not have.
	AheadOfOrigin []string

	// BaseTip is the newest commit of the source branch, here or on origin.
	BaseTip string
	// Behind are its commits that the branch does not have. BehindCount counts them all.
	Behind      []Commit
	BehindCount int
	CanEdit     bool // Whether this Git can change older commits.
	// PausedAt is set while a rebase of Minke's is under way. Head is where the branch is,
	// and not where the rebase is.
	PausedAt *PausedAt
	// These are for a paused rebase that somebody else has ended. HasOldHead means that the
	// branch still has all its old commits, and maybe new ones on top. RebasedTo is the commit
	// that the rebase ended with, or "" if it was not finished.
	HasOldHead bool
	RebasedTo  string
}

// Position is where a branch is on origin, and where it has been here.
type Position struct {
	Origin string // As in Snapshot.
	// Held are all the commits that the branch was ever at, by its reflog.
	Held []string
}

// Stored is what Minke itself remembers about a branch.
type Stored struct {
	// BroughtIn is somebody else's commit that a cherry-pick has copied. What it reaches
	// counts as ours.
	BroughtIn string
	Undo      Undo
	Step      UnfinishedStep
	Paused    *Paused
	Merged    bool // Its code review was.
}

// UnfinishedStep is stored while Git changes something. At a start, it is what a crash
// has cut off.
type UnfinishedStep struct {
	Kind  string
	Head  string // Before it.
	Began time.Time
	// Carry and Then are for a step that changes files: after a crash it is finished, and
	// then Then is stored.
	Carry Carry
	Then  Rewritten
}

// ProblemKind is why a step was stopped.
type ProblemKind string

// The kinds of problems.
const (
	ProblemCommitHook ProblemKind = "commit_hook"
	ProblemPushHook   ProblemKind = "push_hook"
	ProblemCommit     ProblemKind = "commit" // Git refused, such as without a name.
	ProblemPush       ProblemKind = "push"   // The server refused, or did not answer.
	ProblemConflict   ProblemKind = "conflict"
	ProblemFetch      ProblemKind = "fetch" // Origin did not answer.
	// ProblemCarry means that uncommitted or ignored files are in the way.
	ProblemCarry ProblemKind = "carry"
	// ProblemPutBack means that a rebase is done, and uncommitted changes now have
	// conflict markers in them.
	ProblemPutBack ProblemKind = "put_back"
)

// Problem is a step that was stopped. Nothing is lost by it.
type Problem struct {
	Kind    ProblemKind
	Message string
	Output  string // For people. Its end, if it is long.
	// Files have conflict markers now, among what is not committed.
	Files []string
}

// State is everything about a branch that people see.
type State struct {
	Snapshot
	Name, Base string
	// Blocked is why Minke does not touch the branch now, as a sentence.
	Blocked string
	// Replaced are our own commits on origin that the next push replaces.
	Replaced []Commit
	// OlderVersions are the hashes among Replaced of which the branch has a newer version.
	OlderVersions []string
	// Theirs are somebody else's commits on origin that we do not have.
	Theirs []Commit
	// CanRewrite means that commits can be folded into and squashed.
	CanRewrite bool
	CanReword  bool // The newest one.
	// Fixed is why commits cannot be changed, as a sentence.
	Fixed string
	// CanChange means that any commit can be changed and moved, and the branch rebased.
	CanChange bool
	// Undoable is nil if there is nothing to undo.
	Undoable *Undoable
	Paused   *PausedState
	// PauseLost means that a paused rebase was ended in a way that Minke does not know.
	PauseLost bool
	// CommitDraft and SquashDraft are suggestions for messages.
	CommitDraft, SquashDraft Message
	Problem                  *Problem
	Busy                     string // What Git does now, such as "Pushing".
	AgentWorks               bool

	rebased bool // And not pushed since.
	isEnded bool // A paused rebase was ended by somebody else, and Minke knows how.
}

// describe draws the conclusions from what Git says.
func describe(w worktree.Worktree, snapshot Snapshot, stored Stored) State {
	s := State{Snapshot: snapshot, Name: w.Branch, Base: w.BaseBranch}
	ended := stored.Paused != nil && snapshot.PausedAt == nil
	switch {
	case snapshot.PausedAt != nil:
	case ended && s.howEnded(*stored.Paused) == endedElsewhere:
		s.Blocked = "The rebase was ended in a way that Minke does not know."
	case ended:
		s.Blocked = "The rebase has ended. Your changes have to be put back."
	case snapshot.Operation:
		s.Blocked = "A merge, rebase, or cherry-pick is under way. Finish it in a terminal."
	case snapshot.CheckedOut == "":
		s.Blocked = "The worktree is on no branch, and not on " + w.Branch + "."
	case snapshot.CheckedOut != w.Branch:
		s.Blocked = "The worktree is on " + snapshot.CheckedOut + ", and not on " + w.Branch + "."
	}
	for _, commit := range snapshot.OnlyOnOrigin {
		if slices.Contains(snapshot.NeverOurs, commit.SHA) {
			s.Theirs = append(s.Theirs, commit)
		} else {
			s.Replaced = append(s.Replaced, commit)
			if slices.ContainsFunc(snapshot.Commits, commit.isVersionOf) {
				s.OlderVersions = append(s.OlderVersions, commit.SHA)
			}
		}
	}
	if snapshot.PausedAt != nil {
		s.Paused = describePause(*stored.Paused, *snapshot.PausedAt)
	}
	free := s.closed() == "" && len(s.Theirs) == 0 && !stored.Merged
	s.CanRewrite = free && len(snapshot.Commits) > 0
	for i, commit := range snapshot.Commits {
		ours := s.IsOurs(commit) && len(commit.Parents) == 1
		s.CanRewrite = s.CanRewrite && ours
		if i == 0 {
			s.CanReword = free && ours
		}
	}
	switch {
	case s.closed() != "":
		s.Fixed = s.closed()
	case len(s.Theirs) > 0:
		s.Fixed = "Somebody else has pushed to this branch. Bring that in first."
	case stored.Merged:
		s.Fixed = "The code review was merged already."
	case len(snapshot.Commits) > 0 && !s.CanRewrite:
		s.Fixed = "These commits cannot be changed: one is a merge, or somebody else made it."
	case !snapshot.CanEdit:
		s.Fixed = "Changing older commits and rebasing need Git 2.40 or later."
	}
	s.CanChange = s.Fixed == ""
	if undo := stored.Undo; free && undo.What != "" && undo.After == snapshot.Head && undo.Origin == snapshot.Origin {
		s.Undoable = &Undoable{What: undo.What}
		if undo.Place >= 0 && undo.Place < len(snapshot.Commits) {
			s.Undoable.Commit = snapshot.Commits[undo.Place].SHA
		}
	}
	s.rebased = s.Undoable != nil && stored.Undo.What == ActionRebase
	s.CommitDraft, s.SquashDraft = draftCommit(w.Branch, snapshot.Files), draftSquash(w.Branch, snapshot.Commits, snapshot.Files)
	return s
}

// closed is why nothing at all can be done with the branch now, or "".
func (s State) closed() string {
	if s.Blocked == "" && s.Paused != nil {
		return "A rebase is paused. Finish or cancel it first."
	}
	return s.Blocked
}

// isVersionOf says whether one commit was made from the other, by a rebase or an amend, here
// or in a terminal. Comparing content would fail after a conflict.
func (c Commit) isVersionOf(other Commit) bool {
	return c.AuthorName == other.AuthorName && c.AuthorEmail == other.AuthorEmail && c.AuthorDate == other.AuthorDate && c.Subject == other.Subject
}

// IsOurs compares the author with the person that Git knows here.
func (s Snapshot) IsOurs(commit Commit) bool {
	return s.UserEmail != "" && strings.EqualFold(commit.AuthorEmail, s.UserEmail)
}

// summarize returns what a list of sessions shows.
func (s State) summarize() worktree.Summary {
	summary := worktree.Summary{
		Files: len(s.Files), ToPush: len(s.AheadOfOrigin), Replaced: len(s.Replaced),
		Problem: s.Problem != nil || len(s.Theirs) > 0,
		Pushed:  s.Origin != "" && s.Origin == s.Head, Paused: s.Paused != nil, Rebased: s.rebased, Behind: s.BehindCount,
	}
	for _, file := range s.Files {
		summary.Added += file.Added
		summary.Removed += file.Removed
	}
	return summary
}

// Shape is how changes become commits.
type Shape string

// The shapes.
const (
	ShapeNone   Shape = ""
	ShapeCommit Shape = "commit" // One new commit.
	ShapeFold   Shape = "fold"   // Into the last commit, whose message stays.
	ShapeSquash Shape = "squash" // Everything as one commit.
	ShapeReword Shape = "reword" // A new message for the last commit. Changes stay out.
)

// ShapeCodeReview is no step. It asks for the text of a code review.
const ShapeCodeReview Shape = "code_review"

// PushKind says whether commits on origin may be replaced.
type PushKind string

// The pushes.
const (
	PushNone   PushKind = ""
	PushNormal PushKind = "normal"
	PushForce  PushKind = "force" // Only what was on the screen, and never what others pushed.
)

// Expected is what was on the person's screen.
type Expected struct{ Head, Origin string }

// Steps are done in order, up to the first problem.
type Steps struct {
	Shape     Shape
	Message   Message
	Push      PushKind
	SkipHooks bool
	Expected  Expected
}

// ImpossibleError is a step that does not fit the branch, in a sentence for people.
type ImpossibleError struct{ Message string }

func (e *ImpossibleError) Error() string { return e.Message }

func impossible(format string, args ...any) error {
	return &ImpossibleError{Message: fmt.Sprintf(format, args...)}
}

// check says whether the steps fit the state, before any of them is done.
func (s State) check(steps Steps) error {
	if closed := s.closed(); closed != "" {
		return impossible("%s", closed)
	}
	if s.Head != steps.Expected.Head || s.Origin != steps.Expected.Origin {
		return ErrBranchChanged
	}
	if steps.Shape != ShapeNone && steps.Shape != ShapeFold && strings.TrimSpace(steps.Message.Subject) == "" {
		return impossible("A commit needs a message.")
	}
	switch steps.Shape {
	case ShapeCodeReview:
		if len(s.Commits) == 0 {
			return impossible("The branch has no commits of its own.")
		}
	case ShapeNone:
		if steps.Push == PushNone {
			return impossible("There is nothing to do.")
		}
	case ShapeCommit:
		if len(s.Files) == 0 {
			return impossible("There are no changes to commit.")
		}
	case ShapeFold, ShapeSquash:
		if len(s.Commits) == 0 {
			return impossible("There is no commit to change.")
		}
		if !s.CanRewrite {
			return impossible("%s", s.Fixed)
		}
		if len(s.Files) == 0 && (steps.Shape == ShapeFold || len(s.Commits) == 1) {
			return impossible("There is nothing to put into the commit.")
		}
	case ShapeReword:
		if !s.CanReword {
			return impossible("The newest commit cannot be changed: it is a merge, or somebody else made it.")
		}
	}
	if steps.Push == PushNone {
		return nil
	}
	return s.checkPush(steps)
}

func (s State) checkPush(steps Steps) error {
	switch {
	case !s.HasOrigin:
		return impossible("The repository has no remote called origin.")
	case len(s.Theirs) > 0:
		return impossible("Somebody else has pushed to this branch. Bring that in first.")
	case steps.Shape == ShapeNone && len(s.Commits) == 0 && len(s.Replaced) > 0:
		// A host may close the code review of a branch that has nothing on it.
		return impossible("The branch has no commits of its own any more, so there is nothing to push.")
	case steps.Shape == ShapeNone && len(s.AheadOfOrigin) == 0 && len(s.Replaced) == 0:
		return impossible("Origin has everything already.")
	}
	// Whether something on origin goes, now or by what is done first.
	var touched []Commit
	switch steps.Shape {
	case ShapeSquash:
		touched = s.Commits
	case ShapeFold, ShapeReword:
		touched = s.Commits[:1]
	case ShapeNone, ShapeCommit:
	}
	replaces := len(s.Replaced) > 0
	for _, commit := range touched {
		replaces = replaces || !slices.Contains(s.AheadOfOrigin, commit.SHA)
	}
	if replaces && steps.Push != PushForce {
		return impossible("This would replace commits on origin, which only a force push does.")
	}
	return nil
}
