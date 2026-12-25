package worktree

import "context"

// Repository keeps what Minke knows about the worktrees.
type Repository interface {
	// GetByID returns ErrNotFound when there is no such session, and ErrNoWorktree when it works
	// in the project's folder.
	GetByID(ctx context.Context, sessionID string) (Worktree, error)
	// List returns those of sessions that are neither archived nor being deleted, and
	// have one.
	List(ctx context.Context) ([]Worktree, error)
	// ListProjectFolders returns the sessions without a worktree that are neither archived nor
	// being deleted.
	ListProjectFolders(ctx context.Context) ([]ProjectFolder, error)
	// UpdateState also stores the registration and the failure. A worktree that was
	// restored stays marked so until ClearRestored.
	UpdateState(ctx context.Context, w Worktree) error
	ClearRestored(ctx context.Context, sessionID string) error
}

// Git is what the Service needs from Git and the disk. A refusal is a *RefusedError.
type Git interface {
	// CheckBranchName returns ErrBranchName when Git cannot have such a branch.
	CheckBranchName(ctx context.Context, name string) error
	// FindBranchInTheWay returns a branch that keeps name from being one: the same,
	// whatever its case, or one below it. Empty if there is none.
	FindBranchInTheWay(ctx context.Context, repository, name string) (string, error)
	// ResolveBranch returns the commit of a local branch, or ErrNoBaseBranch.
	ResolveBranch(ctx context.Context, repository, branch string) (commit string, err error)
	// Branches returns the local branches, the one with the newest commit first, and
	// which one new work starts from by default.
	Branches(ctx context.Context, repository string) (names []string, byDefault string, err error)

	// PrepareFolders makes the folder for a project's worktrees, and lets Git ignore it.
	// It returns a project.UnusableFolderError when something is in the way.
	PrepareFolders(ctx context.Context, repository string) error
	// KeepIgnored writes the default ignore rules if there are none. It never changes
	// rules that exist.
	KeepIgnored(repository string) error
	// Occupied says whether something is at a path.
	Occupied(path string) bool

	// Create makes the branch and the worktree, or finishes what was cut off, and
	// returns the registration. It never deletes what Git does not list as this
	// worktree, and never moves a branch.
	Create(ctx context.Context, w Worktree) (registration string, err error)
	// AddFromBranch does the same with a branch that has commits.
	AddFromBranch(ctx context.Context, w Worktree) (registration string, err error)
	// RestoreFromIndex writes the files of the index into a new folder, which appears
	// complete or not at all.
	RestoreFromIndex(ctx context.Context, w Worktree) error
	WriteGitFile(w Worktree) error

	Glance(w Worktree) Glance
	Inspect(ctx context.Context, w Worktree) (Facts, error)
	CountLosses(ctx context.Context, w Worktree) (Losses, error)
	// CountSetAside counts what CountLosses finds outside of the worktree, which may be gone.
	CountSetAside(ctx context.Context, w Worktree) (Losses, error)
	// Remove deletes the worktree and its registration, or goes on with that. Without force,
	// it returns a *LossesError when it holds changes.
	Remove(ctx context.Context, w Worktree, force bool) error
	// LeaveAside does the same once Remove was cut off, but leaves the files that are still
	// there. It does nothing to a worktree in its place.
	LeaveAside(ctx context.Context, w Worktree) error
}
