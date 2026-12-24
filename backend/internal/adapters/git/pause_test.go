package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/branch"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

// conflicted returns a branch with three commits, the second of which conflicts with main,
// and with uncommitted changes.
func conflicted(t *testing.T) (w worktree.Worktree, commits []string, onto string) {
	t.Helper()
	w = newBranch(t)
	commits = []string{
		commitFile(t, w.Folder, "one.txt", "1\n", "One"),
		commitFile(t, w.Folder, "a.txt", "ours\n", "Two"),
		commitFile(t, w.Folder, "three.txt", "3\n", "Three"),
	}
	onto = commitFile(t, w.Repository, "a.txt", "main\n", "Main goes on")
	write(t, w.Folder, "one.txt", "edited\n")
	write(t, w.Folder, "new.txt", "untracked\n")
	return w, commits, onto
}

func picks(commits []string) (all []branch.Pick) {
	for _, commit := range commits {
		all = append(all, pick(commit))
	}
	return all
}

func paused(t *testing.T, w worktree.Worktree, onto string, plan []branch.Pick) (setAside string, at *branch.PausedAt) {
	t.Helper()
	head := ask(t, w.Folder, "rev-parse", "HEAD")
	setAside, err := b.SetAside(t.Context(), w)
	require.NoError(t, err)
	require.NoError(t, b.StartRebase(t.Context(), w, setAside, onto, plan))
	at, err = b.PausedAt(t.Context(), w, head, nil)
	require.NoError(t, err)
	require.NotNil(t, at)
	return setAside, at
}

// cancel is what a person asks for.
func cancel(t *testing.T, w worktree.Worktree, head, setAside string) error {
	t.Helper()
	left, err := b.CancelRebase(t.Context(), w, head, setAside, true)
	assert.Empty(t, left)
	return err
}

func TestPauseAndContinue(t *testing.T) {
	t.Parallel()
	w, commits, onto := conflicted(t)
	setAside, at := paused(t, w, onto, picks(commits))
	assert.Equal(t, commits[1], at.Commit)
	assert.Equal(t, []int{2, 3}, []int{at.Number, at.Total})
	assert.Equal(t, []string{"a.txt"}, at.Unmerged)
	require.Len(t, at.Files, 1)
	assert.True(t, at.Files[0].Marked)
	assert.NoFileExists(t, filepath.Join(w.Folder, "new.txt"))

	// The branch has not moved, and is still what people see.
	stored := branch.Stored{Paused: &branch.Paused{Head: commits[2], Onto: onto, Files: at.Files}}
	s := snapshot(t, w, stored)
	assert.Equal(t, commits[2], s.Head)
	assert.Equal(t, []string{"Three", "Two", "One"}, subjects(s.Commits))
	require.NotNil(t, s.PausedAt)
	diff, err := b.Diff(t.Context(), w, branch.ScopeConflict)
	require.NoError(t, err)
	require.Len(t, diff, 1)
	assert.Equal(t, "a.txt", diff[0].Path)

	git(t, w.Folder, "gc", "-q", "--prune=now")
	losses, err := g.CountLosses(t.Context(), w)
	require.NoError(t, err)
	assert.Equal(t, worktree.Losses{Files: 3}, losses, "the conflict, and two that are set aside")

	write(t, w.Folder, "a.txt", "both\n")
	at, err = b.PausedAt(t.Context(), w, commits[2], at.Files)
	require.NoError(t, err)
	assert.False(t, at.Files[0].Marked)
	require.NoError(t, b.ContinueRebase(t.Context(), w, setAside))
	at, err = b.PausedAt(t.Context(), w, commits[2], nil)
	require.NoError(t, err)
	assert.Nil(t, at)
	assert.Equal(t, ask(t, w.Folder, "rev-parse", "HEAD"), snapshot(t, w, stored).RebasedTo)

	back, err := b.PutBack(t.Context(), w, setAside)
	require.NoError(t, err)
	assert.Zero(t, back)
	want := map[string]string{"a.txt": "both\n", "b.txt": "b\n", "one.txt": "edited\n", "three.txt": "3\n", "new.txt": "untracked\n"}
	assert.Equal(t, want, contents(t, w.Folder))
	_, err = b.PutBack(t.Context(), w, setAside)
	require.NoError(t, err, "again, as after a crash")
	assert.Equal(t, want, contents(t, w.Folder))
	require.NoError(t, b.ForgetSetAside(t.Context(), w, setAside))
	assert.Empty(t, ask(t, w.Folder, "for-each-ref", "refs/minke"))
	s = snapshot(t, w, branch.Stored{})
	assert.Equal(t, []string{"Three", "Two", "One"}, subjects(s.Commits))
	assert.Equal(t, "one", s.CheckedOut)
	assert.Len(t, s.Files, 2)
}

func TestPutBackWithAConflict(t *testing.T) {
	t.Parallel()
	w, commits, onto := conflicted(t)
	write(t, w.Folder, "a.txt", "not committed\n")
	setAside, _ := paused(t, w, onto, picks(commits))
	write(t, w.Folder, "a.txt", "both\n")
	require.NoError(t, b.ContinueRebase(t.Context(), w, setAside))
	back, err := b.PutBack(t.Context(), w, setAside)
	require.NoError(t, err)
	assert.Equal(t, branch.PutBack{Conflicts: []string{"a.txt"}}, back)
	assert.Contains(t, read(t, w.Folder, "a.txt"), "<<<<<<<")
	assert.Contains(t, read(t, w.Folder, "a.txt"), "not committed\n")
	assert.Equal(t, "untracked\n", read(t, w.Folder, "new.txt"))
}

func TestCancelGivesEverythingBack(t *testing.T) {
	t.Parallel()
	w, commits, onto := conflicted(t)
	before := contents(t, w.Folder)
	setAside, _ := paused(t, w, onto, picks(commits))
	write(t, w.Folder, "a.txt", "half resolved\n")
	write(t, w.Folder, "new.txt", "from Claude\n")
	write(t, w.Folder, "notes.txt", "from Claude\n")
	require.NoError(t, cancel(t, w, commits[2], setAside))
	require.NoError(t, cancel(t, w, commits[2], setAside), "again, as after a crash")
	before["notes.txt"] = "from Claude\n"
	assert.Equal(t, before, contents(t, w.Folder))
	s := snapshot(t, w, branch.Stored{})
	assert.Equal(t, commits[2], s.Head)
	assert.Equal(t, "one", s.CheckedOut)
	assert.False(t, s.Operation)
}

// A crash can come while the changes are taken out, before Git has begun.
func TestCancelBeforeTheRebaseBegan(t *testing.T) {
	t.Parallel()
	w, commits, _ := conflicted(t)
	before := contents(t, w.Folder)
	setAside, err := b.SetAside(t.Context(), w)
	require.NoError(t, err)
	require.NoError(t, os.Remove(filepath.Join(w.Folder, "new.txt")))
	require.NoError(t, cancel(t, w, commits[2], setAside))
	assert.Equal(t, before, contents(t, w.Folder))
}

func TestPauseWhileJoiningCommits(t *testing.T) {
	t.Parallel()
	w := newBranch(t)
	one := commitFile(t, w.Folder, "a.txt", "1\n", "One")
	two := commitFile(t, w.Folder, "a.txt", "2\n", "Two")
	three := commitFile(t, w.Folder, "a.txt", "3\n", "Three")
	joined := branch.Pick{Commits: []string{one, three}, Identity: one, Message: branch.Message{Subject: "One", Body: "# why\n\n- Three"}}
	setAside, at := paused(t, w, w.BaseCommit, []branch.Pick{joined, pick(two)})
	assert.Equal(t, three, at.Commit)
	assert.Equal(t, 2, at.Total)
	git(t, w.Folder, "gc", "-q", "--prune=now")
	write(t, w.Folder, "a.txt", "3\n")
	require.NoError(t, b.ContinueRebase(t.Context(), w, setAside))
	at, err := b.PausedAt(t.Context(), w, three, nil)
	require.NoError(t, err)
	require.NotNil(t, at)
	assert.Equal(t, two, at.Commit, "the next one conflicts too")
	write(t, w.Folder, "a.txt", "2 and 3\n")
	require.NoError(t, b.ContinueRebase(t.Context(), w, setAside))
	s := snapshot(t, w, branch.Stored{})
	require.Equal(t, []string{"Two", "One"}, subjects(s.Commits))
	assert.Equal(t, "# why\n\n- Three", s.Commits[1].Body)
}

func TestConflictWithoutMarkers(t *testing.T) {
	t.Parallel()
	w := newBranch(t)
	head := commitFile(t, w.Folder, "a.txt", "ours\n", "Ours")
	git(t, w.Repository, "rm", "-q", "a.txt")
	git(t, w.Repository, "commit", "-q", "-m", "Delete it")
	setAside, at := paused(t, w, ask(t, w.Repository, "rev-parse", "main"), []branch.Pick{pick(head)})
	require.Len(t, at.Files, 1)
	assert.False(t, at.Files[0].Marked)
	assert.NotEmpty(t, at.Files[0].Hash)
	require.NoError(t, os.Remove(filepath.Join(w.Folder, "a.txt")))
	require.NoError(t, b.ContinueRebase(t.Context(), w, setAside), "nothing is left of the commit")
	s := snapshot(t, w, branch.Stored{})
	assert.False(t, s.Operation)
	assert.Empty(t, s.Commits)
}

func TestIgnoredFileKeepsARebaseFromStarting(t *testing.T) {
	t.Parallel()
	w, commits, _ := conflicted(t)
	onto := commitFile(t, w.Repository, "secret.txt", "from main\n", "Add a file")
	write(t, w.Folder, ".gitignore", "secret.txt\n")
	write(t, w.Folder, "secret.txt", "mine\n")
	before := contents(t, w.Folder)
	setAside, err := b.SetAside(t.Context(), w)
	require.NoError(t, err)
	_ = requireStopped(t, b.StartRebase(t.Context(), w, setAside, onto, picks(commits)), branch.ProblemCarry)
	require.NoError(t, cancel(t, w, commits[2], setAside))
	assert.Equal(t, before, contents(t, w.Folder))
}

// The person's rules can be in what was set aside, or in a commit that comes later.
func TestContinueLeavesOutWhatThePersonIgnores(t *testing.T) {
	t.Parallel()
	for name, committed := range map[string]bool{"not committed": false, "in a later commit": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newBranch(t)
			commits := []string{commitFile(t, w.Folder, "a.txt", "ours\n", "Ours")}
			const rules = ".env\n/build/\n"
			if committed {
				commits = append(commits, commitFile(t, w.Folder, ".gitignore", rules, "Ignore"))
			} else {
				write(t, w.Folder, ".gitignore", rules)
			}
			require.NoError(t, os.MkdirAll(filepath.Join(w.Folder, "sub"), 0o700))
			require.NoError(t, os.MkdirAll(filepath.Join(w.Folder, "build"), 0o700))
			write(t, w.Folder, "sub/.gitignore", "*.key\n!public.key\n")
			for _, path := range []string{".env", "build/out", "sub/my.key"} {
				write(t, w.Folder, path, "secret\n")
			}
			onto := commitFile(t, w.Repository, "a.txt", "main\n", "Main goes on")
			setAside, _ := paused(t, w, onto, picks(commits))
			write(t, w.Folder, "a.txt", "both\n")
			write(t, w.Folder, "resolved [1].txt", "a new file of the resolution\n")
			require.NoError(t, os.MkdirAll(filepath.Join(w.Folder, "sub"), 0o700))
			write(t, w.Folder, "sub/public.key", "public\n")
			require.NoError(t, b.ContinueRebase(t.Context(), w, setAside))
			tree := ask(t, w.Folder, "ls-tree", "-r", "--name-only", "HEAD")
			for _, path := range []string{".env", "build/out", "sub/my.key"} {
				assert.NotContains(t, tree, path)
				assert.Equal(t, "secret\n", read(t, w.Folder, path))
			}
			assert.Contains(t, tree, "resolved [1].txt")
			assert.Contains(t, tree, "sub/public.key")
		})
	}
}

func TestContinueKeepsAnUpdatedSubmodule(t *testing.T) {
	t.Parallel()
	repository, library := newRepository(t), newRepository(t)
	git(t, repository, "-c", "protocol.file.allow=always", "submodule", "add", "-q", library, "library")
	git(t, repository, "commit", "-qm", "Library")
	w := created(t, repository, "one")
	git(t, w.Folder, "-c", "protocol.file.allow=always", "submodule", "update", "--init", "-q")
	head := commitFile(t, w.Folder, "a.txt", "ours\n", "Ours")
	commitFile(t, library, "z.txt", "z\n", "Go on")
	git(t, filepath.Join(repository, "library"), "-c", "protocol.file.allow=always", "pull", "-q")
	onto := commitFile(t, repository, "a.txt", "main\n", "Main has the newer library")
	setAside, _ := paused(t, w, onto, picks([]string{head}))
	write(t, w.Folder, "a.txt", "both\n")
	require.NoError(t, b.ContinueRebase(t.Context(), w, setAside))
	assert.Equal(t, ask(t, repository, "rev-parse", "main:library"), ask(t, w.Folder, "rev-parse", "HEAD:library"))
}

func TestWhatIsWrittenMeanwhileStays(t *testing.T) {
	t.Parallel()
	w, commits, onto := conflicted(t)
	setAside, err := b.SetAside(t.Context(), w)
	require.NoError(t, err)
	write(t, w.Folder, "one.txt", "edited and more\n")
	require.Error(t, b.StartRebase(t.Context(), w, setAside, onto, picks(commits)))
	left, err := b.CancelRebase(t.Context(), w, commits[2], setAside, false)
	require.NoError(t, err)
	assert.Equal(t, []string{"one.txt"}, left)
	assert.Equal(t, "edited and more\n", read(t, w.Folder, "one.txt"))
	assert.Equal(t, "untracked\n", read(t, w.Folder, "new.txt"))
	assert.Equal(t, setAside, ask(t, w.Folder, "rev-parse", b.SetAsideRef(w, setAside)))

	second, err := b.SetAside(t.Context(), w)
	require.NoError(t, err)
	assert.NotEqual(t, setAside, second)
	require.NoError(t, b.ForgetSetAside(t.Context(), w, second))
	assert.Equal(t, setAside, ask(t, w.Folder, "rev-parse", b.SetAsideRef(w, setAside)), "the older one stays")
	losses, err := g.CountLosses(t.Context(), w)
	require.NoError(t, err)
	assert.Equal(t, 4, losses.Files, "two in the folder, and two that only the ref has")
	require.NoError(t, g.Remove(t.Context(), w, true))
	assert.Empty(t, ask(t, w.Repository, "for-each-ref", "refs/minke"))
}

func TestPutBackWhatCannotHaveMarkers(t *testing.T) {
	t.Parallel()
	w := newBranch(t)
	for _, path := range []string{"image.bin", "gone.txt", "kept.txt"} {
		commitFile(t, w.Folder, path, "\x00before\n", path)
	}
	head := commitFile(t, w.Folder, "a.txt", "1\n", "One")
	setAside := func() string {
		write(t, w.Folder, "image.bin", "\x00mine\n")
		require.NoError(t, os.Remove(filepath.Join(w.Folder, "gone.txt")))
		write(t, w.Folder, "kept.txt", "\x00mine\n")
		commit, err := b.SetAside(t.Context(), w)
		require.NoError(t, err)
		git(t, w.Folder, "reset", "-q", "--hard", head)
		return commit
	}()
	write(t, w.Folder, "image.bin", "\x00theirs\n")
	write(t, w.Folder, "gone.txt", "\x00theirs\n")
	git(t, w.Folder, "rm", "-q", "kept.txt")
	git(t, w.Folder, "commit", "-qam", "As after a rebase")
	back, err := b.PutBack(t.Context(), w, setAside)
	require.NoError(t, err)
	assert.Empty(t, back.Conflicts)
	assert.Empty(t, back.Left)
	assert.ElementsMatch(t, []string{"image.bin", "gone.txt", "kept.txt"}, back.Mine)
	assert.Equal(t, "\x00mine\n", read(t, w.Folder, "image.bin"))
	assert.Equal(t, "\x00mine\n", read(t, w.Folder, "kept.txt"))
	assert.NoFileExists(t, filepath.Join(w.Folder, "gone.txt"))
}

// Only the order changes here, so the branch is on the same commit before and after.
func TestHowARebaseEndedInATerminal(t *testing.T) {
	t.Parallel()
	begin := func(t *testing.T) (worktree.Worktree, branch.Stored) {
		t.Helper()
		w := newBranch(t)
		one := commitFile(t, w.Folder, "a.txt", "1\n", "One")
		two := commitFile(t, w.Folder, "a.txt", "2\n", "Two")
		paused(t, w, w.BaseCommit, picks([]string{two, one}))
		return w, branch.Stored{Paused: &branch.Paused{Head: two, Onto: w.BaseCommit}}
	}
	t.Run("aborted, with a new commit", func(t *testing.T) {
		t.Parallel()
		w, stored := begin(t)
		git(t, w.Folder, "rebase", "--abort")
		commitFile(t, w.Folder, "b.txt", "mine\n", "Mine")
		s := snapshot(t, w, stored)
		assert.True(t, s.HasOldHead)
		assert.Empty(t, s.RebasedTo)
	})
	t.Run("aborted, with the last commit amended", func(t *testing.T) {
		t.Parallel()
		w, stored := begin(t)
		git(t, w.Folder, "rebase", "--abort")
		git(t, w.Folder, "commit", "-q", "--amend", "-m", "Deux")
		s := snapshot(t, w, stored)
		assert.False(t, s.HasOldHead)
		assert.Empty(t, s.RebasedTo, "nobody knows")
	})
	t.Run("finished, with a new commit", func(t *testing.T) {
		t.Parallel()
		w, stored := begin(t)
		for operationIn(w) {
			write(t, w.Folder, "a.txt", ask(t, w.Folder, "rev-parse", "HEAD")+"\n")
			git(t, w.Folder, "add", "a.txt")
			// It exits with 1 at the next conflict.
			_ = exec.Command("git", "-C", w.Folder, "-c", "core.editor=true", "rebase", "--continue").Run() //nolint:gosec // Of this test.
		}
		end := ask(t, w.Folder, "rev-parse", "HEAD")
		commitFile(t, w.Folder, "b.txt", "mine\n", "Mine")
		s := snapshot(t, w, stored)
		assert.False(t, s.HasOldHead)
		assert.Equal(t, end, s.RebasedTo)
	})
}

func TestConflictInASubmodule(t *testing.T) {
	t.Parallel()
	repository, library := newRepository(t), newRepository(t)
	git(t, repository, "-c", "protocol.file.allow=always", "submodule", "add", "-q", library, "library")
	git(t, repository, "commit", "-qm", "Library")
	w := created(t, repository, "one")
	git(t, w.Folder, "-c", "protocol.file.allow=always", "submodule", "update", "--init", "-q")
	for i, folder := range []string{w.Folder, repository} {
		inside := filepath.Join(folder, "library")
		git(t, inside, "checkout", "-q", "--detach")
		git(t, inside, "-c", "user.name=T", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", []string{"Ours", "Theirs"}[i])
		git(t, folder, "add", "library")
		git(t, folder, "commit", "-qm", "Another library")
	}
	head, onto := ask(t, w.Folder, "rev-parse", "HEAD"), ask(t, repository, "rev-parse", "HEAD")
	setAside, at := paused(t, w, onto, picks([]string{head}))
	assert.Equal(t, []string{"library"}, at.Unmerged)
	want := ask(t, filepath.Join(w.Folder, "library"), "rev-parse", "HEAD")
	require.NoError(t, b.ContinueRebase(t.Context(), w, setAside))
	assert.False(t, operationIn(w))
	assert.Equal(t, want, ask(t, w.Folder, "rev-parse", "HEAD:library"))
}
