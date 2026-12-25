package worktree

// Condition is whether a session's worktree can be used.
type Condition string

// The conditions.
const (
	ConditionCreating       Condition = "creating"
	ConditionCreateFailed   Condition = "create_failed"
	ConditionProjectMissing Condition = "project_missing"
	ConditionMissing        Condition = "missing"
	ConditionDisconnected   Condition = "disconnected" // Its files are there, but not its .git file.
	ConditionUnrecognized   Condition = "unrecognized" // Something else is in its place.
	ConditionReady          Condition = "ready"
)

// Status is what people see of a worktree.
type Status struct {
	Condition Condition
	// Failure is why it was not created, or not restored: a line, and maybe output.
	Failure string
	// NothingLeft means that neither the worktree nor its branch exists any more.
	NothingLeft bool
}

// Content is what is at the place of a worktree.
type Content string

// The contents.
const (
	ContentNothing    Content = "nothing" // Or an empty folder.
	ContentFiles      Content = "files"
	ContentNotAFolder Content = "not_a_folder" // Such as a link.
)

// Glance is what can be seen without asking Git. Two are compared with ==.
type Glance struct {
	RepositoryPresent bool
	Content           Content
	HasGitFile        bool
}

// looksReady means that nothing seems wrong.
func (g Glance) looksReady() bool {
	return g.RepositoryPresent && g.Content == ContentFiles && g.HasGitFile
}

// projectFolderStatus is for a session that works in the project's own folder.
func (g Glance) projectFolderStatus() Status {
	if !g.RepositoryPresent {
		return Status{Condition: ConditionProjectMissing}
	}
	return Status{Condition: ConditionReady}
}

// Facts are what Git and the disk say about a worktree.
type Facts struct {
	Glance
	// Connected means that Git names this folder as its top, and the stored registration
	// as its own. That Git answers is not enough: without a .git file, it finds the
	// project around the worktree.
	Connected bool
	// Registered means that the registration exists and names this folder.
	Registered bool
	// MovedTo is where the registration says that the worktree is, if not here.
	MovedTo      string
	BranchExists bool
	// BranchUsedAt is another folder in which the branch is checked out.
	BranchUsedAt string
}

// conditionOf names the condition of a worktree that was created. The first match
// wins. A missing project comes first, or an unplugged disk would look like a set of
// deleted worktrees.
func conditionOf(f Facts) Condition {
	switch {
	case !f.RepositoryPresent:
		return ConditionProjectMissing
	case f.Content == ContentNothing:
		return ConditionMissing
	case f.Content == ContentFiles && f.Connected:
		return ConditionReady
	case f.Content == ContentFiles && !f.HasGitFile && f.Registered:
		return ConditionDisconnected
	}
	return ConditionUnrecognized
}

func statusOf(f Facts) Status {
	condition := conditionOf(f)
	return Status{
		Condition:   condition,
		NothingLeft: condition == ConditionMissing && !f.Registered && !f.BranchExists && f.MovedTo == "",
	}
}

// restoreAction is how a worktree comes back. None of them overwrites a file.
type restoreAction string

const (
	restoreNothing      restoreAction = "nothing"       // It is ready, or cannot be restored.
	restoreGitFile      restoreAction = "git_file"      // Only its .git file is missing.
	restoreFromIndex    restoreAction = "from_index"    // With what was staged.
	restoreFromBranch   restoreAction = "from_branch"   // Its registration is gone too.
	restoreRefusedMoved restoreAction = "refused_moved" // Git knows where it is.
	restoreRefusedUsed  restoreAction = "refused_used"  // Its branch is checked out elsewhere.
)

func restoreActionOf(f Facts) restoreAction {
	switch conditionOf(f) {
	case ConditionDisconnected:
		return restoreGitFile
	case ConditionMissing:
		switch {
		case f.Registered:
			return restoreFromIndex
		case f.MovedTo != "":
			return restoreRefusedMoved
		case f.BranchUsedAt != "":
			return restoreRefusedUsed
		case f.BranchExists:
			return restoreFromBranch
		}
	case ConditionCreating, ConditionCreateFailed, ConditionProjectMissing, ConditionUnrecognized, ConditionReady:
	}
	return restoreNothing
}
