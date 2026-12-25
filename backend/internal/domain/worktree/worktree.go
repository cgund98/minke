// Package worktree keeps a Git worktree for each session: it creates it, notices when
// it is gone, brings it back, and removes it. It decides nothing about what is
// committed in it, which is package branch.
package worktree

import (
	"errors"
	"path/filepath"
	"strings"
)

// State is what Minke has done so far. It is stored.
type State string

// The states.
const (
	StateCreating  State = "creating"  // Or its creation has failed: then Failure is set.
	StateCreated   State = "created"   //
	StateRestoring State = "restoring" // It is being added again from its branch.
)

// Worktree is what Minke knows about a session's worktree.
type Worktree struct {
	SessionID  string
	Repository string // The project's folder.
	Folder     string // Where the worktree is, or is to be. Absolute.
	// Registration is the folder in which Git keeps what belongs to this worktree
	// alone, such as its index. Empty until it was created.
	Registration string
	State        State
	// Failure is why creating or restoring did not work. Its first line is the reason,
	// and all of it is Git's output.
	Failure    string
	Branch     string // As it was created. The person may check out another one.
	BaseBranch string
	BaseCommit string
	// Deleting means that its session is being deleted.
	Deleting bool
	// Restored is set until the agent was told that the worktree is not what it was.
	Restored bool
}

// ProjectFolder is where a session without a worktree works: its project's own folder. It
// belongs to the user. Minke deletes and restores nothing there.
type ProjectFolder struct {
	SessionID string
	Folder    string
}

// foldersPath is where a project's worktrees are, inside the project.
var foldersPath = filepath.Join(".minke", "worktrees")

// FolderOf returns the place of a session's worktree. It never changes later: the
// agent's CLI finds its conversations by folder.
func FolderOf(repository, name string) string {
	return filepath.Join(repository, foldersPath, name)
}

// AsideFolder is where the folder goes to be deleted. No branch and so no session can have
// this name, and whatever is there is Minke's.
func (w Worktree) AsideFolder() string {
	return filepath.Join(filepath.Dir(w.Folder), "..deleting-"+w.SessionID)
}

// Errors of the Service.
var (
	ErrNotFound = errors.New("no such worktree")
	// ErrNoWorktree means that the session works in the project's folder. The branch there is
	// the user's, so Minke neither shows nor changes it.
	ErrNoWorktree   = errors.New("this session works in the project folder. Git and code review actions need a session with a worktree")
	ErrBranchName   = errors.New("git can't use that name for a branch")
	ErrBranchExists = errors.New("a branch with this name exists")
	ErrNoBaseBranch = errors.New("the source branch does not exist, or has no commit")
	ErrClosing      = errors.New("minke is stopping")
	ErrDeleting     = errors.New("the session is being deleted")
	// ErrInUse means that the agent or a Git step works in the worktree.
	ErrInUse = errors.New("the agent or Git is still working in the worktree")
)

// RefusedError is a command that Git, a hook, or a server refused.
type RefusedError struct {
	Reason string // One line.
	Output string // All that was said, for people. It holds no password.
}

func (e *RefusedError) Error() string { return e.Reason }

// Text returns the reason, and then the whole output if that says more.
func (e *RefusedError) Text() string {
	if output := strings.TrimSpace(e.Output); output != "" && output != e.Reason {
		return e.Reason + "\n" + output
	}
	return e.Reason
}

// ConditionError is a worktree that cannot be used now.
type ConditionError struct{ Status Status }

func (e *ConditionError) Error() string {
	switch e.Status.Condition {
	case ConditionMissing:
		return "The worktree was deleted."
	case ConditionDisconnected:
		return "The worktree lost its connection to Git."
	case ConditionUnrecognized:
		return "Another folder is in the worktree's place."
	case ConditionProjectMissing:
		return "The repository is not at its place."
	case ConditionCreating:
		return "The worktree is being created."
	case ConditionCreateFailed, ConditionReady:
	}
	reason, _, _ := strings.Cut(e.Status.Failure, "\n")
	return strings.TrimSuffix("The worktree could not be created: "+reason, ": ")
}

// LossesError says what deleting a worktree would lose.
type LossesError struct{ Losses Losses }

func (e *LossesError) Error() string {
	return "the worktree has changes that would be lost"
}

// LeftoverError says that a worktree is gone, except for some of its files.
type LeftoverError struct {
	Folder string // Where they are.
	Err    error
}

func (e *LeftoverError) Error() string { return "some files could not be deleted: " + e.Err.Error() }

func (e *LeftoverError) Unwrap() error { return e.Err }

// Losses are what only the worktree holds.
type Losses struct {
	Files   int // Uncommitted or untracked. Ignored files do not count.
	Commits int // That no branch holds.
}

// Any says whether anything would be lost.
func (l Losses) Any() bool { return l.Files > 0 || l.Commits > 0 }

// Removal says what to do with the worktree of a session that is deleted.
type Removal string

// The removals. The branch and its commits stay each time.
const (
	RemovalNone    Removal = ""
	RemovalRemove  Removal = "remove"  // Unless something would be lost.
	RemovalDiscard Removal = "discard" // With all changes.
	RemovalKeep    Removal = "keep"
)
