package branch

import (
	"context"
	"errors"

	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

// Errors of the Service.
var (
	// ErrBranchChanged means that something else than what was on the screen is there now.
	ErrBranchChanged = errors.New("the branch has changed since it was shown")
	ErrNoCommit      = errors.New("the branch has no such commit")
)

// Repository keeps what Git does not know about a branch.
type Repository interface {
	GetByID(ctx context.Context, sessionID string) (Stored, error)
	UpdateBroughtIn(ctx context.Context, sessionID, commit string) error
	UpdateUndo(ctx context.Context, sessionID string, undo Undo) error
	UpdateStep(ctx context.Context, sessionID string, step UnfinishedStep) error
	// ListUnfinished returns the sessions with a step.
	ListUnfinished(ctx context.Context) ([]string, error)
}

// Worktrees is the worktree.Service.
type Worktrees interface {
	Check(ctx context.Context, sessionID string) (worktree.Worktree, worktree.Status, error)
	SetSummary(sessionID string, summary worktree.Summary)
}

// SessionLister names the sessions whose branches are worth reading at a start.
type SessionLister interface {
	List(ctx context.Context) ([]worktree.Worktree, error)
}

// StoppedError is a command that a hook, Git, or a server has stopped.
type StoppedError struct {
	Problem Problem
	// OriginMoved means that somebody else has pushed.
	OriginMoved bool
}

func (e *StoppedError) Error() string { return e.Problem.Message }

// Scope is which changes to show: one of the scopes, or the hash of a commit.
type Scope string

// The scopes. Each goes up to the files as they are now.
const (
	ScopeAll         Scope = "all" // Since the base.
	ScopeUncommitted Scope = "uncommitted"
	ScopePush        Scope = "push" // Since the last push.
)

// FileDiff is a file with what changed in it.
type FileDiff struct {
	FileChange
	TooLarge bool // To show. Then there are no Hunks.
	Hunks    []Hunk
}

// Hunk is a run of lines. Each begins with a space, "+", or "-".
type Hunk struct {
	Before, After int // The numbers of its first line.
	Lines         []string
}

// Git does the work. What stops a command is a *StoppedError.
type Git interface {
	Read(ctx context.Context, w worktree.Worktree, stored Stored) (Snapshot, error)
	// Diff returns ErrNoCommit when the scope is a hash that Git does not know.
	Diff(ctx context.Context, w worktree.Worktree, scope Scope) ([]FileDiff, error)

	// EarlierSubjects are the first lines of the newest commits before the branch.
	EarlierSubjects(ctx context.Context, w worktree.Worktree) ([]string, error)

	// CommitAll commits every change.
	CommitAll(ctx context.Context, w worktree.Worktree, message Message, skipHooks bool) error
	// FoldAll puts every change into the last commit.
	FoldAll(ctx context.Context, w worktree.Worktree, skipHooks bool) error
	Reword(ctx context.Context, w worktree.Worktree, message Message, skipHooks bool) error
	// Squash makes one commit with the content of head on parent, and moves the branch
	// there in one step. Nothing happens if the branch is not at head any more.
	Squash(ctx context.Context, w worktree.Worktree, head, parent string, message Message) error
	// MessageOf returns a commit's message, with what hooks have added to it.
	MessageOf(ctx context.Context, w worktree.Worktree, commit string) (Message, error)
	// ResetTo moves the branch and leaves every file as it is.
	ResetTo(ctx context.Context, w worktree.Worktree, commit string) error
	// HeadOf returns the commit that the worktree is at.
	HeadOf(ctx context.Context, w worktree.Worktree) (string, error)

	// Push never replaces anything unless force is set, and then only when origin is still
	// at origin. An empty origin means that it must not have the branch.
	Push(ctx context.Context, w worktree.Worktree, origin string, force, skipHooks bool) error
	Fetch(ctx context.Context, w worktree.Worktree) error
	// RebaseOntoOrigin and CherryPick leave the branch as it was when there is a conflict.
	RebaseOntoOrigin(ctx context.Context, w worktree.Worktree) error
	CherryPick(ctx context.Context, w worktree.Worktree, commits []string) error

	// CleanUp ends what is left of a step that was cut off, and takes back what it left
	// half done. A rebase or a lock of the person stays.
	CleanUp(ctx context.Context, w worktree.Worktree, step UnfinishedStep) error
}
