package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/branch"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

// trap is a program that says that it ran, for the settings of a planted repository.
type trap struct{ script, mark string }

func newTrap(t *testing.T) trap {
	t.Helper()
	folder := t.TempDir()
	set := trap{script: filepath.Join(folder, "run"), mark: filepath.Join(folder, "ran")}
	require.NoError(t, os.WriteFile(set.script, []byte("#!/bin/sh\necho \"$0 $*\" >> '"+set.mark+"'\ncat\n"), 0o700)) //nolint:gosec // It has to run.
	return set
}

// plant makes a folder a repository whose settings run the trap, as an agent in a
// container could. It does not touch it with Git afterwards, which would run it.
func (s trap) plant(t *testing.T, folder, head string) {
	t.Helper()
	require.NoError(t, os.RemoveAll(filepath.Join(folder, ".git")))
	git(t, folder, "init", "-q")
	if head == "" {
		write(t, folder, "inside.txt", "a\n")
		git(t, folder, "add", "-A")
		git(t, folder, "-c", "user.name=T", "-c", "user.email=t@example.com", "commit", "-qm", "Inside")
	} else {
		write(t, folder, ".git/HEAD", head+"\n")
	}
	write(t, folder, ".gitattributes", "* filter=trap diff=trap\n")
	write(t, folder, "inside.txt", "b\n")
	for _, name := range []string{
		"core.fsmonitor", "core.sshCommand", "core.pager", "filter.trap.clean", "filter.trap.smudge", "filter.trap.process",
		"diff.trap.command", "diff.trap.textconv", "diff.external",
	} {
		git(t, folder, "config", name, s.script)
	}
	for _, hook := range []string{"post-checkout", "post-index-change", "pre-commit", "reference-transaction"} {
		require.NoError(t, os.MkdirAll(filepath.Join(folder, ".git/hooks"), 0o700))
		require.NoError(t, os.Symlink(s.script, filepath.Join(folder, ".git/hooks", hook)))
	}
}

func (s trap) requireNotRun(t *testing.T, during string) {
	t.Helper()
	ran, err := os.ReadFile(s.mark)
	if err == nil {
		require.NoError(t, os.Remove(s.mark))
	}
	require.Empty(t, string(ran), "%s ran a program of the planted repository", during)
}

// withSubmodule is a worktree of a project with a submodule at library, which is checked
// out when filled.
func withSubmodule(t *testing.T, filled bool) worktree.Worktree {
	t.Helper()
	w := newBranch(t)
	library := newRepository(t)
	git(t, w.Folder, "-c", "protocol.file.allow=always", "submodule", "--quiet", "add", library, "library")
	git(t, w.Folder, "commit", "-qm", "Library")
	if !filled {
		git(t, w.Folder, "submodule", "--quiet", "deinit", "--force", "library")
	}
	return w
}

// plumbed makes a commit with one more file, without a look at the worktree.
func plumbed(t *testing.T, w worktree.Worktree, parent, name string) string {
	t.Helper()
	index := indexCopy{folder: t.TempDir()}
	do := func(input string, args ...string) string {
		c := index.call(w, args...)
		c.input = input
		out, err := c.run(t.Context())
		require.NoError(t, err)
		return strings.TrimSpace(out)
	}
	do("", "read-tree", parent)
	do("", "update-index", "--add", "--cacheinfo", "100644,"+do("theirs\n", "hash-object", "-w", "--stdin")+","+name)
	return do("", "commit-tree", do("", "write-tree"), "-p", parent, "-m", name)
}

// The person's Git must never start inside a repository that an agent has made: its
// settings name programs, which would run outside of the sandbox.
func TestNothingOfAPlantedRepositoryRuns(t *testing.T) {
	t.Parallel()
	for name, prepare := range map[string]func(t *testing.T, s trap) worktree.Worktree{
		"in place of a submodule": func(t *testing.T, s trap) worktree.Worktree {
			t.Helper()
			w := withSubmodule(t, false)
			s.plant(t, filepath.Join(w.Folder, "library"), ask(t, w.Folder, "rev-parse", "HEAD:library"))
			return w
		},
		"committed before": func(t *testing.T, s trap) worktree.Worktree {
			t.Helper()
			w := newBranch(t)
			require.NoError(t, os.Mkdir(filepath.Join(w.Folder, "library"), 0o700))
			s.plant(t, filepath.Join(w.Folder, "library"), "")
			s.requireNotRun(t, "planting")
			require.NoError(t, b.CommitAll(t.Context(), w, branch.Message{Subject: "Nested"}, false))
			return w
		},
		"with .gitmodules that ask for a look": func(t *testing.T, s trap) worktree.Worktree {
			t.Helper()
			w := withSubmodule(t, false)
			write(t, w.Folder, ".gitmodules", "[submodule \"library\"]\n\tpath = library\n\turl = ../x\n\tignore = none\n\tfetchRecurseSubmodules = true\n")
			s.plant(t, filepath.Join(w.Folder, "library"), ask(t, w.Folder, "rev-parse", "HEAD:library"))
			return w
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newTrap(t)
			w := prepare(t, s)
			// Settings of the person that make Git look into submodules.
			for _, setting := range [][2]string{
				{"submodule.recurse", "true"}, {"diff.submodule", "diff"}, {"status.submoduleSummary", "true"},
				{"fetch.recurseSubmodules", "true"}, {"push.recurseSubmodules", "check"}, {"diff.ignoreSubmodules", "none"},
			} {
				git(t, w.Repository, "config", setting[0], setting[1])
			}
			s.requireNotRun(t, "preparing")
			head := ask(t, w.Folder, "rev-parse", "HEAD")
			do := func(what string, act func() error) {
				t.Helper()
				_ = act() // Some are refused. What counts is what ran.
				s.requireNotRun(t, what)
			}
			message := branch.Message{Subject: "x"}
			do("Read", func() error { _, err := b.Read(t.Context(), w, branch.Stored{}); return err })
			for _, scope := range []branch.Scope{branch.ScopeUncommitted, branch.ScopeAll, branch.Scope(head)} {
				do("Diff", func() error { _, err := b.Diff(t.Context(), w, scope); return err })
			}
			do("CountLosses", func() error { _, err := g.CountLosses(t.Context(), w); return err })
			do("CommitAll of nothing", func() error {
				_ = b.CommitAll(t.Context(), w, message, false) // Of what preparing has left.
				err := b.CommitAll(t.Context(), w, message, false)
				_ = requireStopped(t, err, branch.ProblemCommit)
				return err
			})
			write(t, w.Folder, "a.txt", "changed\n")
			do("CommitAll", func() error { return b.CommitAll(t.Context(), w, message, false) })
			assert.Equal(t, "changed", ask(t, w.Folder, "show", "HEAD:a.txt"))
			write(t, w.Folder, "a.txt", "a\n")
			do("FoldAll into nothing", func() error { return b.FoldAll(t.Context(), w, false) })
			write(t, w.Folder, "a.txt", "more\n")
			do("FoldAll", func() error { return b.FoldAll(t.Context(), w, false) })
			do("Reword", func() error { return b.Reword(t.Context(), w, message, false) })
			do("Push", func() error { return b.Push(t.Context(), w, "", false, false) })
			colleague(t, w, "theirs.txt", "theirs\n")
			do("Fetch", func() error { return b.Fetch(t.Context(), w) })
			do("RebaseOntoOrigin", func() error { return b.RebaseOntoOrigin(t.Context(), w) })
			picked := ask(t, w.Folder, "rev-parse", "HEAD")
			do("CherryPick of nothing", func() error { return b.CherryPick(t.Context(), w, []string{picked}) })
			do("ResetTo", func() error { return b.ResetTo(t.Context(), w, head) })
			do("CherryPick", func() error { return b.CherryPick(t.Context(), w, []string{picked}) })
			commitOne := func(name string) string {
				write(t, w.Folder, name, "ours\n")
				do("CommitAll of "+name, func() error { return b.CommitAll(t.Context(), w, message, false) })
				return ask(t, w.Folder, "rev-parse", "HEAD")
			}
			ours, second := commitOne("both.txt"), commitOne("second.txt")
			last := plumbed(t, w, second, "last.txt")
			onto := plumbed(t, w, head, "both.txt")
			write(t, w.Folder, "uncommitted.txt", "mine\n")
			do("Carry", func() error {
				c, err := b.PrepareCarry(t.Context(), w, second, last)
				require.NoError(t, err)
				require.NoError(t, b.Carry(t.Context(), w, c))
				_, _, err = b.FinishCarry(t.Context(), w, c)
				require.NoError(t, err)
				return err
			})
			do("Rewrite", func() error { _, err := b.Rewrite(t.Context(), w, onto, picks([]string{ours})); return err })
			var setAside string
			for _, done := range []bool{false, true} {
				do("SetAside", func() (err error) {
					setAside, err = b.SetAside(t.Context(), w)
					require.NoError(t, err)
					return err
				})
				do("StartRebase", func() error {
					err := b.StartRebase(t.Context(), w, setAside, onto, picks([]string{ours, second, last}))
					require.NoError(t, err)
					return err
				})
				do("PausedAt", func() error {
					at, err := b.PausedAt(t.Context(), w, last, nil)
					require.NoError(t, err)
					require.NotNil(t, at)
					return err
				})
				do("Read while paused", func() error {
					_, err := b.Read(t.Context(), w, branch.Stored{Paused: &branch.Paused{Head: last, Onto: onto}})
					return err
				})
				do("Diff of a conflict", func() error { _, err := b.Diff(t.Context(), w, branch.ScopeConflict); return err })
				do("CountLosses while paused", func() error { _, err := g.CountLosses(t.Context(), w); return err })
				if !done {
					do("CancelRebase", func() error {
						_, err := b.CancelRebase(t.Context(), w, last, setAside, true)
						require.NoError(t, err)
						return err
					})
					require.NoError(t, b.ForgetSetAside(t.Context(), w, setAside))
				}
			}
			write(t, w.Folder, "both.txt", "both\n")
			do("ContinueRebase", func() error {
				err := b.ContinueRebase(t.Context(), w, setAside)
				require.NoError(t, err)
				return err
			})
			assert.False(t, operationIn(w))
			do("PutBack", func() error { _, err := b.PutBack(t.Context(), w, setAside); require.NoError(t, err); return err })
			assert.Equal(t, "mine\n", read(t, w.Folder, "uncommitted.txt"))
			require.NoError(t, b.ForgetSetAside(t.Context(), w, setAside))
			do("CleanUp", func() error {
				return b.CleanUp(t.Context(), w, branch.UnfinishedStep{Kind: branch.StepBringIn, Head: head, Began: time.Now()})
			})
			do("Remove", func() error { return g.Remove(t.Context(), w, false) })
			if _, err := os.Stat(w.Folder); err == nil {
				do("Remove by force", func() error { return g.Remove(t.Context(), w, true) })
			}
			assert.NoDirExists(t, w.Folder)
		})
	}
}

func TestSubmodulesAreCommittedAsBefore(t *testing.T) {
	t.Parallel()
	for name, filled := range map[string]bool{"filled": true, "empty": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := withSubmodule(t, filled)
			before := ask(t, w.Folder, "rev-parse", "HEAD:library")
			assert.Empty(t, snapshot(t, w, branch.Stored{}).Files)
			want := before
			if filled {
				inside := filepath.Join(w.Folder, "library")
				write(t, inside, "a.txt", "edited\n")
				assert.Empty(t, snapshot(t, w, branch.Stored{}).Files, "only a commit inside counts")
				git(t, inside, "-c", "user.name=T", "-c", "user.email=t@example.com", "commit", "-qam", "Inside")
				want = ask(t, inside, "rev-parse", "HEAD")
			}
			write(t, w.Folder, "new.txt", "new\n")
			staged := ask(t, w.Folder, "diff", "--cached", "--name-only")
			files := snapshot(t, w, branch.Stored{}).Files
			assert.Equal(t, staged, ask(t, w.Folder, "diff", "--cached", "--name-only"), "a look changes nothing")
			require.NoError(t, b.CommitAll(t.Context(), w, branch.Message{Subject: "x"}, false))
			assert.Equal(t, want, ask(t, w.Folder, "rev-parse", "HEAD:library"))
			assert.Equal(t, want != before, len(files) == 2, files)
			assert.Empty(t, ask(t, w.Folder, "status", "--porcelain"))
			assert.NoFileExists(t, filepath.Join(w.Registration, "index.lock"))
		})
	}
	t.Run("deleted", func(t *testing.T) {
		t.Parallel()
		w := withSubmodule(t, false)
		require.NoError(t, os.RemoveAll(filepath.Join(w.Folder, "library")))
		require.NoError(t, b.CommitAll(t.Context(), w, branch.Message{Subject: "x"}, false))
		assert.NotContains(t, ask(t, w.Folder, "ls-tree", "--name-only", "HEAD"), "library")
	})
}

func TestChangesInASubmoduleWouldBeLost(t *testing.T) {
	t.Parallel()
	w := withSubmodule(t, true)
	losses, err := g.CountLosses(t.Context(), w)
	require.NoError(t, err)
	assert.Zero(t, losses.Files)
	write(t, w.Folder, "library/a.txt", "edited\n")
	losses, err = g.CountLosses(t.Context(), w)
	require.NoError(t, err)
	assert.Equal(t, 1, losses.Files)

	// What cannot be looked at safely counts as a loss.
	planted := withSubmodule(t, false)
	newTrap(t).plant(t, filepath.Join(planted.Folder, "library"), ask(t, planted.Folder, "rev-parse", "HEAD:library"))
	losses, err = g.CountLosses(t.Context(), planted)
	require.NoError(t, err)
	assert.Equal(t, worktree.Losses{Files: 1}, losses)
}

func TestACommitThatAHookEmptiesIsTakenBack(t *testing.T) {
	t.Parallel()
	w := newBranch(t)
	head := ask(t, w.Folder, "rev-parse", "HEAD")
	addHook(t, w, "pre-commit", "git reset -q")
	write(t, w.Folder, "a.txt", "new\n")
	_ = requireStopped(t, b.CommitAll(t.Context(), w, branch.Message{Subject: "x"}, false), branch.ProblemCommit)
	assert.Equal(t, head, ask(t, w.Folder, "rev-parse", "HEAD"))
	assert.Equal(t, "new\n", read(t, w.Folder, "a.txt"))
}

func TestACommitWaitsForNobodyElsesLock(t *testing.T) {
	t.Parallel()
	w := newBranch(t)
	write(t, w.Folder, "a.txt", "new\n")
	write(t, w.Registration, "index.lock", "")
	stopped := requireStopped(t, b.CommitAll(t.Context(), w, branch.Message{Subject: "x"}, false), branch.ProblemCommit)
	assert.Contains(t, stopped.Problem.Output, "index.lock")
	assert.FileExists(t, filepath.Join(w.Registration, "index.lock"), "it is not ours")
}

// Git takes a file for unchanged when its size and time are what the index says, unless
// the index itself is not newer. So a copy must not look newer than it is.
func TestAnEditRightAfterACommitIsSeen(t *testing.T) {
	t.Parallel()
	w := newBranch(t)
	at := time.Now().Truncate(time.Second).Add(-10 * time.Second)
	file, index := filepath.Join(w.Folder, "a.txt"), filepath.Join(w.Registration, "index")
	write(t, w.Folder, "a.txt", "1\n")
	require.NoError(t, os.Chtimes(file, at, at))
	require.NoError(t, b.CommitAll(t.Context(), w, branch.Message{Subject: "x"}, false))
	require.NoError(t, os.Chtimes(index, at, at))
	write(t, w.Folder, "a.txt", "2\n")
	require.NoError(t, os.Chtimes(file, at, at))
	files := snapshot(t, w, branch.Stored{}).Files
	require.Len(t, files, 1, "the edit is missing")
}
