package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/branch"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

func pick(commits ...string) branch.Pick {
	return branch.Pick{Commits: commits, Identity: commits[0]}
}

// contents returns every file of a worktree but Git's own.
func contents(t *testing.T, folder string) map[string]string {
	t.Helper()
	found := map[string]string{}
	require.NoError(t, filepath.WalkDir(folder, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() || entry.Name() == ".git" {
			return err
		}
		name, err := filepath.Rel(folder, path)
		found[name] = read(t, folder, name)
		return err
	}))
	return found
}

func rewritten(t *testing.T, w worktree.Worktree, onto string, picks ...branch.Pick) string {
	t.Helper()
	made, err := b.Rewrite(t.Context(), w, onto, picks)
	require.NoError(t, err)
	tip := onto
	for _, commit := range made {
		if commit != "" {
			tip = commit
		}
	}
	return tip
}

func log(t *testing.T, w worktree.Worktree, tip string) []string {
	t.Helper()
	return strings.Split(ask(t, w.Folder, "log", "--format=%s", w.BaseCommit+".."+tip), "\n")
}

func TestRewriteInMemory(t *testing.T) {
	t.Parallel()
	w := newBranch(t)
	commitFile(t, w.Folder, "one.txt", "1\n", "One")
	git(t, w.Folder, "commit", "-q", "--amend", "--no-edit", "--author=Old <old@example.com>", "--date=2001-02-03T04:05:06+0700")
	one := ask(t, w.Folder, "rev-parse", "HEAD")
	two := commitFile(t, w.Folder, "two.txt", "2\n", "Two")
	three := commitFile(t, w.Folder, "one.txt", "3\n", "Three")
	write(t, w.Folder, "two.txt", "not committed\n")
	before := contents(t, w.Folder)

	moved := rewritten(t, w, w.BaseCommit, pick(one), pick(three), pick(two))
	assert.Equal(t, []string{"Two", "Three", "One"}, log(t, w, moved))
	assert.Equal(t, one, ask(t, w.Folder, "rev-parse", moved+"~2"), "what is below the first difference stays")
	same, err := b.SameContent(t.Context(), w, moved, three)
	require.NoError(t, err)
	assert.True(t, same)

	joined := rewritten(t, w, w.BaseCommit, branch.Pick{Commits: []string{one, three}, Identity: one, Message: branch.Message{Subject: "Both", Body: "- Three"}}, pick(two))
	assert.Equal(t, []string{"Two", "Both"}, log(t, w, joined))
	assert.Equal(t, "Old old@example.com 2001-02-03T04:05:06+07:00", ask(t, w.Folder, "log", "-1", "--format=%an %ae %aI", joined+"~1"))
	assert.Equal(t, "Both\n\n- Three", ask(t, w.Folder, "log", "-1", "--format=%B", joined+"~1"))
	assert.Equal(t, "3", ask(t, w.Folder, "show", joined+"~1:one.txt"))

	_, err = b.Rewrite(t.Context(), w, w.BaseCommit, []branch.Pick{pick(three), pick(one)})
	var conflict *branch.ConflictError
	require.ErrorAs(t, err, &conflict)
	assert.Equal(t, branch.ConflictError{Commit: three, Files: []string{"one.txt"}}, *conflict)

	made, err := b.Rewrite(t.Context(), w, three, []branch.Pick{pick(two)})
	require.NoError(t, err)
	assert.Equal(t, []string{""}, made, "its changes are there already")

	assert.Equal(t, before, contents(t, w.Folder))
	assert.Equal(t, three, ask(t, w.Folder, "rev-parse", "one"))

	write(t, w.Folder, "two.txt", "2\n")
	back := commitFile(t, w.Folder, "one.txt", "1\n", "Back")
	_, err = b.Rewrite(t.Context(), w, one, []branch.Pick{pick(two), pick(three, back)})
	_ = requireStopped(t, err, branch.ProblemCommit)
}

func TestRewrittenCommitsAreSigned(t *testing.T) {
	t.Parallel()
	w := newBranch(t)
	one := commitFile(t, w.Folder, "one.txt", "1\n", "One")
	key := filepath.Join(t.TempDir(), "key")
	out, err := exec.CommandContext(t.Context(), "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key).CombinedOutput() //nolint:gosec // The test's own.
	require.NoError(t, err, string(out))
	git(t, w.Repository, "config", "gpg.format", "ssh")
	git(t, w.Repository, "config", "user.signingKey", key)
	git(t, w.Repository, "config", "commit.gpgSign", "true")
	made := rewritten(t, w, w.BaseCommit, branch.Pick{Commits: []string{one}, Identity: one, Message: branch.Message{Subject: "Signed"}})
	assert.Contains(t, ask(t, w.Folder, "cat-file", "commit", made), "gpgsig")
}

// behind returns a branch with a commit, and a source that has gone on.
func behind(t *testing.T) (w worktree.Worktree, head, onto string) {
	t.Helper()
	w = newBranch(t)
	write(t, w.Folder, ".gitignore", "*.log\n")
	head = commitFile(t, w.Folder, "one.txt", "1\n", "One")
	write(t, w.Repository, "dir/new.txt", "new\n")
	require.NoError(t, os.Remove(filepath.Join(w.Repository, "b.txt")))
	onto = commitFile(t, w.Repository, "a.txt", "from main\n", "Main goes on")
	return w, head, onto
}

func TestCarryKeepsEveryUncommittedFile(t *testing.T) {
	t.Parallel()
	w, head, onto := behind(t)
	write(t, w.Folder, "one.txt", "edited\n")
	write(t, w.Folder, "staged.txt", "staged\n")
	git(t, w.Folder, "add", "staged.txt")
	write(t, w.Folder, "ü \"x\".txt", "untracked\n")
	write(t, w.Folder, "debug.log", "ignored\n")
	require.NoError(t, os.Chmod(filepath.Join(w.Folder, "one.txt"), 0o700)) //nolint:gosec // An executable file.
	tip := rewritten(t, w, onto, pick(head))

	carry, err := b.PrepareCarry(t.Context(), w, head, tip)
	require.NoError(t, err)
	require.NoError(t, b.Carry(t.Context(), w, carry))

	assert.Equal(t, map[string]string{
		".gitignore": "*.log\n", "a.txt": "from main\n", "dir/new.txt": "new\n", "one.txt": "edited\n", "staged.txt": "staged\n",
		"ü \"x\".txt": "untracked\n", "debug.log": "ignored\n",
	}, contents(t, w.Folder))
	info, err := os.Stat(filepath.Join(w.Folder, "one.txt"))
	require.NoError(t, err)
	assert.NotZero(t, info.Mode()&0o100)
	assert.Equal(t, tip, ask(t, w.Folder, "rev-parse", "one"))
	assert.Empty(t, ask(t, w.Folder, "diff", "--cached", "--name-only"), "nothing is staged any more")
	assert.Empty(t, ask(t, w.Folder, "for-each-ref", "refs/minke"))
	s := snapshot(t, w, branch.Stored{})
	assert.Equal(t, 0, s.BehindCount)
	assert.Equal(t, []string{"One"}, subjects(s.Commits))

	// And back again, with an edit since.
	write(t, w.Folder, "staged.txt", "later\n")
	carry, err = b.PrepareCarry(t.Context(), w, tip, head)
	require.NoError(t, err)
	require.NoError(t, b.Carry(t.Context(), w, carry))
	assert.Equal(t, map[string]string{
		".gitignore": "*.log\n", "a.txt": "a\n", "b.txt": "b\n", "one.txt": "edited\n", "staged.txt": "later\n",
		"ü \"x\".txt": "untracked\n", "debug.log": "ignored\n",
	}, contents(t, w.Folder))
}

func TestCarryRefusesRatherThanLose(t *testing.T) {
	t.Parallel()
	for name, prepare := range map[string]func(t *testing.T, w worktree.Worktree){
		"the same lines": func(t *testing.T, w worktree.Worktree) { t.Helper(); write(t, w.Folder, "a.txt", "mine\n") },
		"an ignored file": func(t *testing.T, w worktree.Worktree) {
			t.Helper()
			write(t, w.Folder, ".gitignore", "*.log\ndir\n")
			write(t, w.Folder, "dir/new.txt", "secret\n")
		},
		"an ignored file for a folder": func(t *testing.T, w worktree.Worktree) {
			t.Helper()
			write(t, w.Folder, ".gitignore", "*.log\ndir\n")
			write(t, w.Folder, "dir", "secret\n")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, head, onto := behind(t)
			prepare(t, w)
			before := contents(t, w.Folder)
			_, err := b.PrepareCarry(t.Context(), w, head, rewritten(t, w, onto, pick(head)))
			_ = requireStopped(t, err, branch.ProblemCarry)
			assert.Equal(t, before, contents(t, w.Folder))
			assert.Equal(t, head, ask(t, w.Folder, "rev-parse", "one"))
		})
	}
	w, head, onto := behind(t)
	carry, err := b.PrepareCarry(t.Context(), w, head, rewritten(t, w, onto, pick(head)))
	require.NoError(t, err)
	write(t, w.Folder, "a.txt", "just now\n")
	before := contents(t, w.Folder)
	_ = requireStopped(t, b.Carry(t.Context(), w, carry), branch.ProblemCarry)
	assert.Equal(t, before, contents(t, w.Folder))
}

// Each case is what a crash can leave after the step was noted.
func TestFinishCarryAfterACrash(t *testing.T) {
	t.Parallel()
	for name, crash := range map[string]func(t *testing.T, w worktree.Worktree, c branch.Carry) (left []string, a string){
		"before any file": func(*testing.T, worktree.Worktree, branch.Carry) ([]string, string) { return nil, "from main\n" },
		"between two files": func(t *testing.T, w worktree.Worktree, _ branch.Carry) ([]string, string) {
			t.Helper()
			write(t, w.Folder, "a.txt", "from main\n")
			return nil, "from main\n"
		},
		"in the middle of a file": func(t *testing.T, w worktree.Worktree, _ branch.Carry) ([]string, string) {
			t.Helper()
			write(t, w.Folder, "a.txt", "from")
			return nil, "from main\n"
		},
		"after a file was taken away": func(t *testing.T, w worktree.Worktree, _ branch.Carry) ([]string, string) {
			t.Helper()
			require.NoError(t, os.Remove(filepath.Join(w.Folder, "a.txt")))
			return nil, "from main\n"
		},
		"and an edit since": func(t *testing.T, w worktree.Worktree, _ branch.Carry) ([]string, string) {
			t.Helper()
			write(t, w.Folder, "a.txt", "mine\n")
			return []string{"a.txt"}, "mine\n"
		},
		"after the branch moved": func(t *testing.T, w worktree.Worktree, c branch.Carry) ([]string, string) {
			t.Helper()
			_, err := settle(t.Context(), w, c.Snapshot, c.Result, false)
			require.NoError(t, err)
			git(t, w.Folder, "update-ref", "refs/heads/one", c.To)
			return nil, "from main\n"
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, head, onto := behind(t)
			write(t, w.Folder, "one.txt", "edited\n")
			write(t, w.Folder, "mine.txt", "untracked\n")
			c, err := b.PrepareCarry(t.Context(), w, head, rewritten(t, w, onto, pick(head)))
			require.NoError(t, err)
			wantLeft, a := crash(t, w, c)
			git(t, w.Folder, "gc", "-q", "--prune=now")

			landed, left, err := b.FinishCarry(t.Context(), w, c)
			require.NoError(t, err)
			assert.True(t, landed)
			assert.Equal(t, wantLeft, left)
			assert.Equal(t, map[string]string{
				".gitignore": "*.log\n", "a.txt": a, "dir/new.txt": "new\n", "one.txt": "edited\n", "mine.txt": "untracked\n",
			}, contents(t, w.Folder))
			assert.Equal(t, c.To, snapshot(t, w, branch.Stored{}).Head)
		})
	}

	w, head, onto := behind(t)
	c, err := b.PrepareCarry(t.Context(), w, head, rewritten(t, w, onto, pick(head)))
	require.NoError(t, err)
	commitFile(t, w.Folder, "later.txt", "x\n", "In a terminal")
	before := contents(t, w.Folder)
	landed, _, err := b.FinishCarry(t.Context(), w, c)
	require.NoError(t, err)
	assert.False(t, landed)
	assert.Equal(t, before, contents(t, w.Folder))
}

func TestBaseTipAndFetchBase(t *testing.T) {
	t.Parallel()
	w := newBranch(t)
	tip := func() string {
		commit, err := b.BaseTip(t.Context(), w, "main")
		require.NoError(t, err)
		return commit
	}
	assert.Equal(t, w.BaseCommit, tip())
	clone := filepath.Join(t.TempDir(), "clone")
	git(t, w.Repository, "clone", "-q", filepath.Join(filepath.Dir(w.Repository), "origin.git"), clone)
	git(t, clone, "-c", "user.name=P", "-c", "user.email=p@example.com", "commit", "-q", "--allow-empty", "-m", "Theirs")
	git(t, clone, "push", "-q", "origin", "main")
	theirs := ask(t, clone, "rev-parse", "HEAD")
	require.NoError(t, b.FetchBase(t.Context(), w, "main"))
	assert.Equal(t, theirs, tip(), "origin's is newer")
	s := snapshot(t, w, branch.Stored{})
	assert.Equal(t, []string{"Theirs"}, subjects(s.Behind))
	assert.Equal(t, 1, s.BehindCount)

	// On top of origin's main, its commits are not ours.
	git(t, w.Folder, "reset", "-q", "--hard", theirs)
	commitFile(t, w.Folder, "one.txt", "1\n", "One")
	assert.Equal(t, []string{"One"}, subjects(snapshot(t, w, branch.Stored{}).Commits))

	local := commitFile(t, w.Repository, "a.txt", "local\n", "Local")
	assert.Equal(t, local, tip(), "they have diverged")
	require.NoError(t, b.FetchBase(t.Context(), w, "nowhere"))
	missing, err := b.BaseTip(t.Context(), w, "nowhere")
	require.NoError(t, err)
	assert.Empty(t, missing)
}

func TestParseVersion(t *testing.T) {
	t.Parallel()
	for out, want := range map[string][2]int{"git version 2.54.0 (Apple Git-157)\n": {2, 54}, "git version 2.39.5": {2, 39}, "git version 3.0-rc1": {3, 0}, "?": {0, 0}} {
		major, minor := parseVersion(out)
		assert.Equal(t, want[0], major, out)
		if want[1] != 0 {
			assert.Equal(t, want[1], minor, out)
		}
	}
}
