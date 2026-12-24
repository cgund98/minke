package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/branch"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

var b Branches

// newBranch returns a worktree on the branch one, in a project with a bare origin.
func newBranch(t *testing.T) worktree.Worktree {
	t.Helper()
	repository := newRepository(t)
	origin := filepath.Join(filepath.Dir(repository), "origin.git")
	git(t, repository, "init", "-q", "--bare", "-b", "main", origin)
	git(t, repository, "remote", "add", "origin", origin)
	git(t, repository, "push", "-q", "origin", "main")
	return created(t, repository, "one")
}

func commitFile(t *testing.T, folder, name, content, subject string) string {
	t.Helper()
	write(t, folder, name, content)
	git(t, folder, "add", "-A")
	git(t, folder, "commit", "-q", "-m", subject)
	return ask(t, folder, "rev-parse", "HEAD")
}

func snapshot(t *testing.T, w worktree.Worktree, stored branch.Stored) branch.Snapshot {
	t.Helper()
	s, err := b.Read(t.Context(), w, stored)
	require.NoError(t, err)
	return s
}

func subjects(commits []branch.Commit) (all []string) {
	for _, commit := range commits {
		all = append(all, commit.Subject)
	}
	return all
}

func requireStopped(t *testing.T, err error, kind branch.ProblemKind) *branch.StoppedError {
	t.Helper()
	var stopped *branch.StoppedError
	require.ErrorAs(t, err, &stopped)
	require.Equal(t, kind, stopped.Problem.Kind, stopped.Problem)
	return stopped
}

func addHook(t *testing.T, w worktree.Worktree, name, script string) {
	t.Helper()
	path := filepath.Join(w.Repository, ".git", "hooks", name)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o700)) //nolint:gosec // A hook has to run.
}

// colleague pushes a commit to the branch, from a clone.
func colleague(t *testing.T, w worktree.Worktree, name, content string) string {
	t.Helper()
	clone := filepath.Join(t.TempDir(), "clone")
	git(t, w.Repository, "clone", "-q", "-b", w.Branch, filepath.Join(filepath.Dir(w.Repository), "origin.git"), clone)
	write(t, clone, name, content)
	git(t, clone, "add", "-A")
	git(t, clone, "commit", "-q", "-m", "Theirs", "--author=Priya <priya@example.com>")
	git(t, clone, "push", "-q", "origin", w.Branch)
	return ask(t, clone, "rev-parse", "HEAD")
}

func TestReadBranch(t *testing.T) {
	t.Parallel()
	w := newBranch(t)
	s := snapshot(t, w, branch.Stored{})
	assert.Equal(t, branch.Snapshot{Head: w.BaseCommit, CheckedOut: "one", BaseExists: true, HasOrigin: true, UserEmail: "test@example.com",
		BaseOnOrigin: true, BaseTip: w.BaseCommit, CanEdit: true}, s)

	first := commitFile(t, w.Folder, "a.txt", "a\nmore\n", "Add more")
	write(t, w.Folder, "c.bin", "\x00\x01")
	git(t, w.Folder, "add", "-A")
	git(t, w.Folder, "commit", "-q", "-m", "Second", "-m", "Why\n\n# not a comment")
	write(t, w.Folder, "b.txt", "")
	write(t, w.Folder, "new/ü \"x\".txt", "1\n2\n")
	before := ask(t, w.Folder, "status", "--porcelain")
	git(t, w.Repository, "commit", "-q", "--allow-empty", "-m", "main goes on")

	s = snapshot(t, w, branch.Stored{})
	assert.Equal(t, []branch.FileChange{{Path: "b.txt", Removed: 1}, {Path: "new/ü \"x\".txt", Added: 2}}, s.Files)
	assert.Equal(t, before, ask(t, w.Folder, "status", "--porcelain"), "the index is the person's")
	require.Equal(t, []string{"Second", "Add more"}, subjects(s.Commits))
	assert.Equal(t, "Why\n\n# not a comment", s.Commits[0].Body)
	assert.Equal(t, []branch.FileChange{{Path: "c.bin", Binary: true}}, s.Commits[0].Files)
	assert.Equal(t, branch.Commit{
		SHA: first, Parents: []string{w.BaseCommit}, AuthorName: "Test", AuthorEmail: "test@example.com", AuthorDate: ask(t, w.Folder, "log", "-1", "--format=%at", first),
		Message: branch.Message{Subject: "Add more"}, Files: []branch.FileChange{{Path: "a.txt", Added: 1}},
	}, s.Commits[1])
	assert.Len(t, s.AheadOfOrigin, 2)

	git(t, w.Folder, "switch", "-q", "--detach")
	git(t, w.Repository, "switch", "-q", "--detach")
	git(t, w.Repository, "branch", "-q", "-D", "main")
	s = snapshot(t, w, branch.Stored{})
	assert.Empty(t, s.CheckedOut)
	assert.False(t, s.BaseExists)
	assert.Len(t, s.Commits, 2, "the stored commit takes the place of the base")
}

func TestEarlierSubjects(t *testing.T) {
	t.Parallel()
	w := newBranch(t)
	commitFile(t, w.Folder, "a.txt", "changed\n", "Of the branch itself")
	earlier, err := b.EarlierSubjects(t.Context(), w)
	require.NoError(t, err)
	assert.NotEmpty(t, earlier)
	assert.NotContains(t, earlier, "Of the branch itself")
}

func TestDiff(t *testing.T) {
	t.Parallel()
	w := newBranch(t)
	commit := commitFile(t, w.Folder, "a.txt", "changed\n", "Change")
	write(t, w.Folder, "b.txt", "b\ndiff --git a/x b/x")
	write(t, w.Folder, "c.bin", "\x00")
	write(t, w.Folder, "large.txt", strings.Repeat("0123456789\n", maxFileDiff/10))

	diffs, err := b.Diff(t.Context(), w, branch.ScopeUncommitted)
	require.NoError(t, err)
	require.Len(t, diffs, 3)
	assert.Equal(t, branch.FileDiff{
		FileChange: branch.FileChange{Path: "b.txt", Added: 1},
		Hunks:      []branch.Hunk{{Before: 1, After: 1, Lines: []string{" b", "+diff --git a/x b/x"}}},
	}, diffs[0])
	assert.Equal(t, branch.FileDiff{FileChange: branch.FileChange{Path: "c.bin", Binary: true}}, diffs[1])
	assert.True(t, diffs[2].TooLarge)
	assert.Empty(t, diffs[2].Hunks)

	diffs, err = b.Diff(t.Context(), w, branch.ScopeAll)
	require.NoError(t, err)
	assert.Len(t, diffs, 4)
	diffs, err = b.Diff(t.Context(), w, branch.Scope(commit))
	require.NoError(t, err)
	require.Len(t, diffs, 1)
	assert.Equal(t, []string{"-a", "+changed"}, diffs[0].Hunks[0].Lines)
	for _, scope := range []branch.Scope{branch.ScopePush, "0123456789", "HEAD", "--output=x"} {
		_, err = b.Diff(t.Context(), w, scope)
		require.ErrorIs(t, err, branch.ErrNoCommit, scope)
	}
	git(t, w.Folder, "push", "-q", "origin", "one")
	diffs, err = b.Diff(t.Context(), w, branch.ScopePush)
	require.NoError(t, err)
	assert.Len(t, diffs, 3)
}

func TestCommitFoldRewordSquashAndUndo(t *testing.T) {
	t.Parallel()
	w := newBranch(t)
	message := branch.Message{Subject: "First", Body: "#1 is why"}
	write(t, w.Folder, "new.txt", "1\n")
	require.NoError(t, b.CommitAll(t.Context(), w, message, false))
	s := snapshot(t, w, branch.Stored{})
	assert.Equal(t, message, s.Commits[0].Message)
	assert.Empty(t, s.Files)

	write(t, w.Folder, "new.txt", "2\n")
	require.NoError(t, b.FoldAll(t.Context(), w, false))
	s = snapshot(t, w, branch.Stored{})
	require.Len(t, s.Commits, 1)
	assert.Equal(t, message, s.Commits[0].Message)
	require.NoError(t, os.Remove(filepath.Join(w.Folder, "new.txt")))
	_ = requireStopped(t, b.FoldAll(t.Context(), w, false), branch.ProblemCommit)
	write(t, w.Folder, "new.txt", "2\n")

	write(t, w.Folder, "staged.txt", "x\n")
	git(t, w.Folder, "add", "-A")
	require.NoError(t, b.Reword(t.Context(), w, branch.Message{Subject: "Better"}, false))
	s = snapshot(t, w, branch.Stored{})
	assert.Equal(t, "Better", s.Commits[0].Subject)
	assert.Equal(t, []branch.FileChange{{Path: "new.txt", Added: 1}}, s.Commits[0].Files)
	assert.Equal(t, []branch.FileChange{{Path: "staged.txt", Added: 1}}, s.Files, "they stay out")

	require.NoError(t, b.CommitAll(t.Context(), w, branch.Message{Subject: "Second"}, false))
	head, err := b.HeadOf(t.Context(), w)
	require.NoError(t, err)
	require.NoError(t, b.Squash(t.Context(), w, head, w.BaseCommit, branch.Message{Subject: "Both", Body: "of them"}))
	s = snapshot(t, w, branch.Stored{})
	require.Equal(t, []string{"Both"}, subjects(s.Commits))
	assert.Len(t, s.Commits[0].Files, 2)
	assert.Empty(t, s.Files)
	_ = requireStopped(t, b.Squash(t.Context(), w, head, w.BaseCommit, message), branch.ProblemCommit)
	assert.Equal(t, s.Head, snapshot(t, w, branch.Stored{}).Head, "the branch had moved")

	write(t, w.Folder, "later.txt", "x\n")
	require.NoError(t, b.ResetTo(t.Context(), w, head))
	s = snapshot(t, w, branch.Stored{})
	assert.Equal(t, []string{"Second", "Better"}, subjects(s.Commits))
	assert.Equal(t, []branch.FileChange{{Path: "later.txt", Added: 1}}, s.Files)
}

func TestHooksStopACommit(t *testing.T) {
	w := newBranch(t)
	addHook(t, w, "pre-commit", "echo 'no console.log'; echo 'at https://me:secret@example.com' >&2; exit 3")
	write(t, w.Folder, "a.txt", "x\n")
	stopped := requireStopped(t, b.CommitAll(t.Context(), w, branch.Message{Subject: "x"}, false), branch.ProblemCommitHook)
	assert.Contains(t, stopped.Problem.Output, "no console.log")
	assert.Contains(t, stopped.Problem.Output, "https://example.com")
	assert.NotContains(t, stopped.Problem.Output, "secret")
	assert.Equal(t, w.BaseCommit, snapshot(t, w, branch.Stored{}).Head)
	require.NoError(t, b.CommitAll(t.Context(), w, branch.Message{Subject: "x"}, true))

	git(t, w.Repository, "config", "user.useConfigOnly", "true")
	git(t, w.Repository, "config", "--unset", "user.email")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	write(t, w.Folder, "a.txt", "y\n")
	_ = requireStopped(t, b.CommitAll(t.Context(), w, branch.Message{Subject: "x"}, true), branch.ProblemCommit)
}

func TestPush(t *testing.T) {
	t.Parallel()
	w := newBranch(t)
	first := commitFile(t, w.Folder, "one.txt", "1\n", "One")
	addHook(t, w, "pre-push", "echo tests failed; exit 1")
	stopped := requireStopped(t, b.Push(t.Context(), w, "", false, false), branch.ProblemPushHook)
	assert.Contains(t, stopped.Problem.Output, "tests failed")
	require.NoError(t, b.Push(t.Context(), w, "", false, true))
	require.NoError(t, os.Remove(filepath.Join(w.Repository, ".git", "hooks", "pre-push")))
	s := snapshot(t, w, branch.Stored{})
	assert.Equal(t, first, s.Origin)
	assert.Empty(t, s.AheadOfOrigin)

	commitFile(t, w.Folder, "two.txt", "2\n", "Two")
	assert.Len(t, snapshot(t, w, branch.Stored{}).AheadOfOrigin, 1)
	require.NoError(t, b.Push(t.Context(), w, first, false, false))
	pushed := snapshot(t, w, branch.Stored{}).Origin

	// What we have replaced ourselves, also in a terminal, is not somebody else's.
	git(t, w.Folder, "reset", "-q", "--soft", w.BaseCommit)
	git(t, w.Folder, "commit", "-q", "-m", "Squashed")
	s = snapshot(t, w, branch.Stored{})
	assert.Equal(t, []string{"Two", "One"}, subjects(s.OnlyOnOrigin))
	assert.Empty(t, s.NeverOurs)
	require.NoError(t, b.Push(t.Context(), w, pushed, true, false))
	assert.Empty(t, snapshot(t, w, branch.Stored{}).OnlyOnOrigin)

	origin := filepath.Join(filepath.Dir(w.Repository), "origin.git")
	hook := filepath.Join(origin, "hooks", "pre-receive")
	require.NoError(t, os.MkdirAll(filepath.Dir(hook), 0o700))
	require.NoError(t, os.WriteFile(hook, []byte("#!/bin/sh\necho the branch is protected; exit 1\n"), 0o700)) //nolint:gosec // A hook has to run.
	commitFile(t, w.Folder, "two.txt", "3\n", "Three")
	stopped = requireStopped(t, b.Push(t.Context(), w, s.Head, false, false), branch.ProblemPush)
	assert.False(t, stopped.OriginMoved)
	assert.Contains(t, stopped.Problem.Output, "the branch is protected")
	git(t, w.Repository, "remote", "set-url", "origin", "/nowhere.git")
	stopped = requireStopped(t, b.Push(t.Context(), w, s.Head, false, false), branch.ProblemPush)
	assert.False(t, stopped.OriginMoved)
}

func TestPushNeverReplacesWhatSomebodyElsePushed(t *testing.T) {
	t.Parallel()
	w := newBranch(t)
	ours := commitFile(t, w.Folder, "one.txt", "1\n", "One")
	require.NoError(t, b.Push(t.Context(), w, "", false, false))
	theirs := colleague(t, w, "their.txt", "x\n")
	git(t, w.Folder, "commit", "-q", "--amend", "-m", "One again")

	for _, force := range []bool{false, true} {
		stopped := requireStopped(t, b.Push(t.Context(), w, ours, force, false), branch.ProblemPush)
		assert.True(t, stopped.OriginMoved)
	}
	require.NoError(t, b.Fetch(t.Context(), w))
	// A lease without a commit would now replace theirs.
	assert.True(t, requireStopped(t, b.Push(t.Context(), w, ours, true, false), branch.ProblemPush).OriginMoved)
	s := snapshot(t, w, branch.Stored{})
	assert.Equal(t, theirs, s.Origin)
	assert.Equal(t, []string{theirs}, s.NeverOurs)
	assert.Equal(t, []string{"Theirs", "One"}, subjects(s.OnlyOnOrigin))

	// It goes on top of ours, and keeps its author.
	require.NoError(t, b.CherryPick(t.Context(), w, []string{theirs}))
	s = snapshot(t, w, branch.Stored{BroughtIn: theirs})
	assert.Equal(t, []string{"Theirs", "One again"}, subjects(s.Commits))
	assert.Equal(t, "Priya", s.Commits[0].AuthorName)
	assert.Empty(t, s.NeverOurs)
	assert.Equal(t, []string{theirs}, snapshot(t, w, branch.Stored{}).NeverOurs)
	require.NoError(t, b.CherryPick(t.Context(), w, []string{theirs}), "what is here already is left out")
	assert.Equal(t, s.Head, snapshot(t, w, branch.Stored{}).Head)
	require.NoError(t, b.Push(t.Context(), w, theirs, true, false))

	git(t, w.Repository, "push", "-q", "origin", "--delete", "one")
	git(t, w.Repository, "update-ref", "refs/remotes/origin/one", s.Head)
	require.NoError(t, b.Fetch(t.Context(), w))
	assert.Empty(t, snapshot(t, w, branch.Stored{}).Origin, "deleted on origin")
}

func TestRebaseAndConflicts(t *testing.T) {
	t.Parallel()
	w := newBranch(t)
	commitFile(t, w.Folder, "one.txt", "1\n", "One")
	require.NoError(t, b.Push(t.Context(), w, "", false, false))
	theirs := colleague(t, w, "a.txt", "theirs\n")
	commitFile(t, w.Folder, "two.txt", "2\n", "Two")
	require.NoError(t, b.Fetch(t.Context(), w))
	require.NoError(t, b.RebaseOntoOrigin(t.Context(), w))
	s := snapshot(t, w, branch.Stored{})
	assert.Equal(t, []string{"Two", "Theirs", "One"}, subjects(s.Commits))
	assert.Empty(t, s.OnlyOnOrigin)

	git(t, w.Folder, "reset", "-q", "--hard", "HEAD~2")
	head := commitFile(t, w.Folder, "a.txt", "ours\n", "Ours")
	for name, bringIn := range map[string]func() error{
		"rebase":      func() error { return b.RebaseOntoOrigin(t.Context(), w) },
		"cherry-pick": func() error { return b.CherryPick(t.Context(), w, []string{theirs}) },
	} {
		stopped := requireStopped(t, bringIn(), branch.ProblemConflict)
		assert.Equal(t, "`a.txt`", stopped.Problem.Message, name)
		s = snapshot(t, w, branch.Stored{})
		assert.Equal(t, head, s.Head)
		assert.Equal(t, "one", s.CheckedOut)
		assert.False(t, s.Operation)
		assert.Empty(t, s.Files)
	}
}

func TestCleanUpAfterACrash(t *testing.T) {
	t.Parallel()
	w := newBranch(t)
	commitFile(t, w.Folder, "one.txt", "1\n", "One")
	require.NoError(t, b.Push(t.Context(), w, "", false, false))
	theirs := colleague(t, w, "a.txt", "theirs\n")
	head := commitFile(t, w.Folder, "a.txt", "ours\n", "Ours")
	require.NoError(t, b.Fetch(t.Context(), w))

	step := func(kind, head string) branch.UnfinishedStep {
		return branch.UnfinishedStep{Kind: kind, Head: head, Began: time.Now().Add(-time.Second)}
	}
	for _, args := range [][]string{{"rebase", "origin/one"}, {"cherry-pick", theirs}} {
		_, err := run(t.Context(), w.Folder, args...)
		require.Error(t, err)
		assert.True(t, snapshot(t, w, branch.Stored{}).Operation)
		write(t, w.Registration, "index.lock", "")
		require.NoError(t, b.CleanUp(t.Context(), w, step(branch.StepBringIn, head)))
		s := snapshot(t, w, branch.Stored{})
		assert.False(t, s.Operation)
		assert.Equal(t, head, s.Head)
	}

	// Git goes on when only Minke was killed, and so do its hooks.
	started := filepath.Join(t.TempDir(), "started")
	addHook(t, w, "pre-commit", "sleep 60 & echo $! > '"+started+"'; wait")
	write(t, w.Folder, "a.txt", "more\n")
	command := exec.CommandContext(t.Context(), "git", "-C", w.Folder, "-c", stepMark(w), "commit", "-qam", "x")
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	require.NoError(t, command.Start())
	go func() { _ = command.Wait() }()                                                                                                      // As init does for a process without a parent.
	require.Eventually(t, func() bool { content, _ := os.ReadFile(started); return len(content) > 1 }, 10*time.Second, 10*time.Millisecond) //nolint:gosec // The test's own.

	require.NoError(t, b.CleanUp(t.Context(), w, step("commit", head)))

	pid := strings.TrimSpace(read(t, filepath.Dir(started), "started"))
	assert.Eventually(t, func() bool { return exec.CommandContext(t.Context(), "kill", "-0", pid).Run() != nil }, 5*time.Second, 10*time.Millisecond)
	s := snapshot(t, w, branch.Stored{})
	assert.Equal(t, head, s.Head)
	require.NoError(t, b.CommitAll(t.Context(), w, branch.Message{Subject: "Again"}, true))
}

// The note of a step can be old: the person may have gone on in a terminal since.
func TestCleanUpKeepsWhatThePersonBegan(t *testing.T) {
	t.Parallel()
	w := newBranch(t)
	first := ask(t, w.Folder, "rev-parse", "HEAD")
	head := commitFile(t, w.Folder, "a.txt", "ours\n", "Ours")
	commitFile(t, w.Repository, "a.txt", "main\n", "Main")
	_, err := run(t.Context(), w.Folder, "rebase", "main")
	require.Error(t, err)
	write(t, w.Folder, "a.txt", "both\n")
	git(t, w.Folder, "add", "a.txt")
	write(t, w.Registration, "index.lock", "")

	for _, step := range []branch.UnfinishedStep{{Kind: "push", Head: head}, {Kind: branch.StepBringIn, Head: first}, {Kind: branch.StepBringIn}} {
		step.Began = time.Now().Add(-time.Hour)
		require.NoError(t, b.CleanUp(t.Context(), w, step))
		assert.Equal(t, "both\n", read(t, w.Folder, "a.txt"))
		assert.DirExists(t, filepath.Join(w.Registration, "rebase-merge"))
		assert.FileExists(t, filepath.Join(w.Registration, "index.lock"))
	}
}

// Without the file, Git would find the project around the worktree.
func TestNothingReachesTheProjectWithoutTheGitFile(t *testing.T) {
	t.Parallel()
	w := newBranch(t)
	main := commitFile(t, w.Repository, "main.txt", "main\n", "Main")
	write(t, w.Repository, "private.txt", "not committed\n")
	require.NoError(t, os.Remove(filepath.Join(w.Folder, ".git")))

	message := branch.Message{Subject: "x"}
	assert.Error(t, b.CommitAll(t.Context(), w, message, true))
	assert.Error(t, b.FoldAll(t.Context(), w, true))
	assert.Error(t, b.Reword(t.Context(), w, message, true))
	assert.Error(t, b.ResetTo(t.Context(), w, w.BaseCommit))
	assert.Error(t, b.RebaseOntoOrigin(t.Context(), w))
	assert.Error(t, b.CherryPick(t.Context(), w, []string{main}))

	assert.Equal(t, main, ask(t, w.Repository, "rev-parse", "main"))
	assert.Equal(t, "?? private.txt", ask(t, w.Repository, "status", "--porcelain"))
}

func TestFileThatBecomesALink(t *testing.T) {
	t.Parallel()
	w := newBranch(t)
	commitFile(t, w.Folder, "link.txt", "text\n", "A file")
	require.NoError(t, os.Remove(filepath.Join(w.Folder, "link.txt")))
	require.NoError(t, os.Symlink("a.txt", filepath.Join(w.Folder, "link.txt")))
	write(t, w.Folder, "other.txt", "other\n")

	files, err := b.Diff(t.Context(), w, branch.ScopeUncommitted)
	require.NoError(t, err)
	require.Len(t, files, 2)
	require.Len(t, files[0].Hunks, 2)
	assert.Equal(t, []string{"-text"}, files[0].Hunks[0].Lines)
	assert.Equal(t, []string{"+a.txt"}, files[0].Hunks[1].Lines)
	assert.Equal(t, []string{"+other"}, files[1].Hunks[0].Lines)
}

func TestRepositoryWithoutACommitInTheWorktree(t *testing.T) {
	t.Parallel()
	w := newBranch(t)
	git(t, w.Folder, "init", "-q", "nested")
	write(t, w.Folder, "new.txt", "new\n")

	s := snapshot(t, w, branch.Stored{})
	require.Len(t, s.Files, 1)
	assert.Equal(t, "new.txt", s.Files[0].Path)
	stopped := requireStopped(t, b.CommitAll(t.Context(), w, branch.Message{Subject: "x"}, true), branch.ProblemCommit)
	assert.Contains(t, stopped.Problem.Output, "nested")
}

func TestMessageOfHoldsWhatHooksAdded(t *testing.T) {
	t.Parallel()
	w := newBranch(t)
	addHook(t, w, "commit-msg", `echo "Change-Id: I1" >> "$1"`)
	write(t, w.Folder, "a.txt", "new\n")
	require.NoError(t, b.CommitAll(t.Context(), w, branch.Message{Subject: "Subject", Body: "Body"}, false))
	message, err := b.MessageOf(t.Context(), w, "HEAD")
	require.NoError(t, err)
	assert.Equal(t, branch.Message{Subject: "Subject", Body: "Body\nChange-Id: I1"}, message)
}
