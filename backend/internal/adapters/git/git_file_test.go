package git

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/branch"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
	"github.com/cgund98/minke/backend/internal/domain/worktreefiles"
)

// newMisled is a worktree whose .git file was replaced, as root in a VM can do. It leads to
// a repository with settings that run the trap.
func newMisled(t *testing.T, s trap, asFolder bool) worktree.Worktree {
	t.Helper()
	w := newBranch(t)
	require.NoError(t, os.Remove(filepath.Join(w.Folder, ".git")))
	folder := t.TempDir()
	if asFolder {
		folder = w.Folder
	}
	s.plant(t, folder, "")
	if !asFolder {
		require.NoError(t, writeGitFile(w.Folder, filepath.Join(folder, ".git")))
	}
	s.requireNotRun(t, "planting")
	return w
}

func TestNothingFollowsAReplacedGitFile(t *testing.T) {
	t.Parallel()
	for name, asFolder := range map[string]bool{"a file that leads elsewhere": false, "a repository": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newTrap(t)
			w := newMisled(t, s, asFolder)
			head := ask(t, w.Repository, "rev-parse", w.Branch)

			message := branch.Message{Subject: "x"}
			for what, act := range map[string]func() error{
				"Read":        func() error { _, err := b.Read(t.Context(), w, branch.Stored{}); return err },
				"Diff":        func() error { _, err := b.Diff(t.Context(), w, branch.ScopeAll); return err },
				"CountLosses": func() error { _, err := g.CountLosses(t.Context(), w); return err },
				"CommitAll":   func() error { return b.CommitAll(t.Context(), w, message, true) },
				"Push":        func() error { return b.Push(t.Context(), w, "", false, true) },
				"Fetch":       func() error { return b.Fetch(t.Context(), w) },
				"ResetTo":     func() error { return b.ResetTo(t.Context(), w, w.BaseCommit) },
				"Remove":      func() error { return g.Remove(t.Context(), w, false) },
			} {
				require.Error(t, act(), what)
				s.requireNotRun(t, what)
			}
			facts := inspect(t, w)
			s.requireNotRun(t, "Inspect")
			assert.False(t, facts.Connected)
			_, _ = IgnoreChecker{}.Ignored(t.Context(), worktreefiles.Place{Folder: w.Folder, Worktree: &w}, []string{"a.txt"})
			s.requireNotRun(t, "Ignored")
			assert.Equal(t, head, ask(t, w.Repository, "rev-parse", w.Branch))

			// Or this test would show nothing.
			_, _ = run(t.Context(), w.Folder, "status")
			assert.FileExists(t, s.mark, "a Git that reads the file runs the trap")
		})
	}
}

// The file can change after Minke has looked at it, and before Git starts.
func TestGitDoesNotReadTheGitFile(t *testing.T) {
	t.Parallel()
	s := newTrap(t)
	w := newMisled(t, s, false)
	write(t, w.Folder, "new.txt", "new\n")

	unchecked := callIn(w, "status", "--porcelain")
	unchecked.worktree = nil
	out, err := unchecked.run(t.Context())

	require.NoError(t, err)
	assert.Equal(t, "?? new.txt\n", out)
	s.requireNotRun(t, "status")
}

// Hooks get what Git gives them in any worktree.
func TestHooksSeeTheWorktree(t *testing.T) {
	t.Parallel()
	w := newBranch(t)
	seen := filepath.Join(t.TempDir(), "seen")
	addHook(t, w, "pre-commit", "mkdir -p sub && cd sub && env | grep -E '^GIT_(DIR|WORK_TREE)=' > '"+seen+"'; git -C .. rev-parse --show-toplevel >> '"+seen+"'")
	write(t, w.Folder, "a.txt", "changed\n")
	require.NoError(t, b.CommitAll(t.Context(), w, branch.Message{Subject: "x"}, false))
	byMinke, err := os.ReadFile(seen)
	require.NoError(t, err)

	write(t, w.Folder, "a.txt", "again\n")
	git(t, w.Folder, "commit", "-qam", "By hand")
	byHand, err := os.ReadFile(seen)
	require.NoError(t, err)
	assert.Equal(t, string(byHand), string(byMinke))
	assert.Contains(t, string(byMinke), w.Folder+"\n")
}
