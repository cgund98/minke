package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/project"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

var g Worktrees

// newRepository has one commit with a.txt and b.txt on main.
func newRepository(t *testing.T) string {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	folder := filepath.Join(base, "app")
	require.NoError(t, os.Mkdir(folder, 0o700))
	git(t, folder, "init", "-q", "-b", "main")
	git(t, folder, "config", "user.name", "Test")
	git(t, folder, "config", "user.email", "test@example.com")
	git(t, folder, "config", "commit.gpgsign", "false")
	write(t, folder, "a.txt", "a\n")
	write(t, folder, "b.txt", "b\n")
	git(t, folder, "add", "-A")
	git(t, folder, "commit", "-q", "-m", "first")
	return folder
}

func write(t *testing.T, folder, name, content string) {
	t.Helper()
	path := filepath.Join(folder, name)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

func read(t *testing.T, folder, name string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(folder, name))
	require.NoError(t, err)
	return string(content)
}

// ask returns what Git prints.
func ask(t *testing.T, folder string, args ...string) string {
	t.Helper()
	out, err := run(t.Context(), folder, args...)
	require.NoError(t, err)
	return strings.TrimSpace(out)
}

// planned is a worktree as the domain stores it before the job.
func planned(t *testing.T, repository, name string) worktree.Worktree {
	t.Helper()
	return worktree.Worktree{
		SessionID: name, Repository: repository, Folder: worktree.FolderOf(repository, name),
		State: worktree.StateCreating, Branch: name, BaseBranch: "main", BaseCommit: ask(t, repository, "rev-parse", "main"),
	}
}

func created(t *testing.T, repository, name string) worktree.Worktree {
	t.Helper()
	w := planned(t, repository, name)
	registration, err := g.Create(t.Context(), w)
	require.NoError(t, err)
	w.Registration, w.State = registration, worktree.StateCreated
	return w
}

func inspect(t *testing.T, w worktree.Worktree) worktree.Facts {
	t.Helper()
	facts, err := g.Inspect(t.Context(), w)
	require.NoError(t, err)
	return facts
}

func TestCreatedWorktreeIsOnItsBranchAndHiddenFromTheProject(t *testing.T) {
	t.Parallel()
	repository := newRepository(t)
	write(t, repository, "../hooks/post-checkout", "#!/bin/sh\nexit 1\n")
	hooks := filepath.Join(filepath.Dir(repository), "hooks")
	require.NoError(t, os.Chmod(filepath.Join(hooks, "post-checkout"), 0o700)) //nolint:gosec // A hook has to be executable.
	git(t, repository, "config", "core.hooksPath", hooks)

	w := created(t, repository, "HAR-1")

	assert.Equal(t, "a\n", read(t, w.Folder, "a.txt"))
	assert.Equal(t, "HAR-1", ask(t, w.Folder, "symbolic-ref", "--short", "HEAD"))
	assert.True(t, inspect(t, w).Connected)
	assert.Empty(t, ask(t, repository, "status", "--porcelain"))
	assert.NoFileExists(t, filepath.Join(repository, ".gitignore"))

	// Cleaning deletes the rule, and the next look brings it back.
	git(t, repository, "clean", "-fdxq")
	assert.DirExists(t, w.Folder)
	assert.NotEmpty(t, ask(t, repository, "status", "--porcelain"))
	require.NoError(t, g.KeepIgnored(repository))
	assert.Empty(t, ask(t, repository, "status", "--porcelain"))
	// The lock keeps the registration when the folder is away.
	require.NoError(t, os.Rename(w.Folder, w.Folder+"-away"))
	git(t, repository, "worktree", "prune", "--expire", "now")
	assert.DirExists(t, w.Registration)
}

func TestTheSandboxSettingsBelongToTheRepository(t *testing.T) {
	t.Parallel()
	repository := newRepository(t)
	write(t, repository, ".minke/sandbox.toml", "image = \"a\"\n")
	created(t, repository, "before")
	assert.Equal(t, "?? .minke/", ask(t, repository, "status", "--porcelain"))
	git(t, repository, "add", ".minke")
	assert.Equal(t, "A  .minke/sandbox.toml", ask(t, repository, "status", "--porcelain"), "and nothing else")
	git(t, repository, "commit", "-qm", "settings")
	w := created(t, repository, "after")
	assert.FileExists(t, filepath.Join(w.Folder, ".minke/sandbox.toml"))
}

func TestIgnoreRulesOfTheUserStay(t *testing.T) {
	t.Parallel()
	for name, rules := range map[string]string{
		"everything ignored": "*\n",
		"itself visible":     "worktrees/\nsandbox.toml\n",
		"empty":              "",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repository := newRepository(t)
			write(t, repository, ".minke/sandbox.toml", "image = \"a\"\n")
			created(t, repository, "before")
			write(t, repository, ".minke/.gitignore", rules)

			require.NoError(t, g.KeepIgnored(repository))
			created(t, repository, "after")

			assert.Equal(t, rules, read(t, repository, ".minke/.gitignore"))
			if rules != "" {
				assert.NotContains(t, ask(t, repository, "status", "--porcelain", "-uall"), "sandbox.toml")
			}
		})
	}
}

func TestIgnoreRulesCanBeCommitted(t *testing.T) {
	t.Parallel()
	repository := newRepository(t)
	write(t, repository, ".minke/.gitignore", "worktrees/\n")
	write(t, repository, ".minke/sandbox.toml", "image = \"a\"\n")
	git(t, repository, "add", ".minke")
	git(t, repository, "commit", "-qm", "settings")
	created(t, repository, "one")
	assert.Empty(t, ask(t, repository, "status", "--porcelain"))
}

func TestCheckNoSecrets(t *testing.T) {
	t.Parallel()
	for _, setting := range [][2]string{
		{"remote.up.url", "https://user:hunter2@example.com/r.git"},
		{"remote.up.pushurl", "https://ghp_hunter2hunter2@github.com/r.git"},
		{"http.https://example.com/.extraheader", "Authorization: Bearer hunter2"},
		{"url.https://user:hunter2@example.com/.insteadof", "https://example.com/"},
		{"submodule.lib.url", "https://oauth2:hunter2@example.com/r.git"},
		{"branch.main.pushremote", "https://user:hunter2@example.com/r.git"},
		{"http.proxy", "http://user:hunter2@proxy:80"},
		{"lfs.url", "https://user:hunter2@example.com/lfs"},
		{"github.token", "hunter2"},
		{"credential.https://user:hunter2@example.com.helper", "store"},
		{"credential.helper", "!f() { echo username=me; echo password=hunter2; }; f"},
	} {
		repository := newRepository(t)
		for _, harmless := range []string{"https://alice@bitbucket.org/r.git", "git@github.com:a/r.git", "ssh://git@example.com:22/r.git", "../r"} {
			git(t, repository, "config", "remote.fine.url", harmless)
			require.NoError(t, g.CheckNoSecrets(t.Context(), repository), harmless)
		}
		for _, helper := range []string{"osxkeychain", "!/opt/homebrew/bin/gh auth git-credential", `!f() { echo "password=$TOKEN"; }; f`} {
			git(t, repository, "config", "credential.helper", helper)
			require.NoError(t, g.CheckNoSecrets(t.Context(), repository), helper)
		}
		// Everywhere that a sandbox sees.
		for _, file := range []string{"config", "worktrees/one/config.worktree", "modules/a/modules/b/config", "more/included"} {
			path := filepath.Join(repository, ".git", file)
			require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
			git(t, repository, "config", "include.path", "more/included")
			git(t, repository, "config", "--file", path, setting[0], setting[1])
			err := g.CheckNoSecrets(t.Context(), repository)
			require.Error(t, err, "%s in %s", setting[0], file)
			assert.NotContains(t, err.Error(), "hunter2")
			assert.Contains(t, err.Error(), file)
			git(t, repository, "config", "--file", path, "--unset-all", setting[0])
			require.NoError(t, g.CheckNoSecrets(t.Context(), repository), "%s is gone from %s", setting[0], file)
		}
	}
}

func TestCreateFinishesWhatWasCutOff(t *testing.T) {
	t.Parallel()
	repository := newRepository(t)
	for name, leave := range map[string]func(w worktree.Worktree){
		"nothing":    func(worktree.Worktree) {},
		"branch":     func(w worktree.Worktree) { git(t, repository, "branch", w.Branch, "main") },
		"everything": func(w worktree.Worktree) { created(t, repository, w.Branch) },
		"half-the-files": func(w worktree.Worktree) {
			require.NoError(t, os.Remove(filepath.Join(created(t, repository, w.Branch).Folder, "a.txt")))
		},
		"locked-index": func(w worktree.Worktree) { write(t, created(t, repository, w.Branch).Registration, "index.lock", "") },
		"empty-folder": func(w worktree.Worktree) { require.NoError(t, os.MkdirAll(w.Folder, 0o700)) },
		"no-git-file": func(w worktree.Worktree) {
			created(t, repository, w.Branch)
			require.NoError(t, os.RemoveAll(w.Folder))
			require.NoError(t, os.Mkdir(w.Folder, 0o700))
		},
		"no-folder": func(w worktree.Worktree) {
			created(t, repository, w.Branch)
			require.NoError(t, os.RemoveAll(w.Folder))
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := planned(t, repository, name)
			leave(w)
			w = created(t, repository, name)
			assert.True(t, inspect(t, w).Connected)
			assert.Empty(t, ask(t, w.Folder, "status", "--porcelain"))
		})
	}
}

// A kill -9 leaves a registration, a locked index, and some of the files.
func TestCreateAfterGitWasKilled(t *testing.T) {
	t.Parallel()
	repository := newRepository(t)
	started := filepath.Join(filepath.Dir(repository), "started")
	git(t, repository, "config", "filter.slow.smudge", "touch '"+started+"'; sleep 60")
	write(t, repository, ".git/info/attributes", "b.txt filter=slow\n")
	w := planned(t, repository, "HAR-1")
	require.NoError(t, g.PrepareFolders(t.Context(), repository))
	command := exec.CommandContext(t.Context(), "git", "-C", repository, "worktree", "add", "-q", "--lock", "-b", w.Branch, w.Folder, w.BaseCommit)
	require.NoError(t, command.Start())
	require.Eventually(t, func() bool { _, err := os.Stat(started); return err == nil }, waitFor, tick)
	require.NoError(t, command.Process.Kill())
	_ = command.Wait()
	git(t, repository, "config", "--unset", "filter.slow.smudge")

	w = created(t, repository, "HAR-1")

	assert.Equal(t, "b\n", read(t, w.Folder, "b.txt"))
	assert.Empty(t, ask(t, w.Folder, "status", "--porcelain"))
}

func TestCreateThatIsGivenUpLeavesNoWorktree(t *testing.T) {
	t.Parallel()
	repository := newRepository(t)
	started := filepath.Join(filepath.Dir(repository), "started")
	git(t, repository, "config", "filter.slow.smudge", "touch '"+started+"'; sleep 60")
	write(t, repository, ".git/info/attributes", "b.txt filter=slow\n")
	w := planned(t, repository, "HAR-1")
	ctx, cancel := context.WithCancel(t.Context())
	go func() {
		for ctx.Err() == nil {
			if _, err := os.Stat(started); err == nil {
				cancel()
			}
		}
	}()

	_, err := g.Create(ctx, w)

	require.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, w.BaseCommit, ask(t, repository, "rev-parse", "HAR-1"))
}

func TestCreateKeepsWhatIsNotMinkes(t *testing.T) {
	t.Parallel()
	repository := newRepository(t)
	taken := planned(t, repository, "taken")
	write(t, taken.Folder, "mine.txt", "mine")
	_, err := g.Create(t.Context(), taken)
	require.ErrorAs(t, err, new(*worktree.RefusedError))
	assert.Equal(t, "mine", read(t, taken.Folder, "mine.txt"))

	other := planned(t, repository, "other")
	git(t, repository, "switch", "-q", "-c", "other")
	git(t, repository, "commit", "-q", "--allow-empty", "-m", "theirs")
	theirs := ask(t, repository, "rev-parse", "other")
	git(t, repository, "switch", "-q", "main")
	_, err = g.Create(t.Context(), other)
	require.ErrorAs(t, err, new(*worktree.RefusedError))
	assert.Equal(t, theirs, ask(t, repository, "rev-parse", "other"))
}

func TestPrepareFoldersRefusesWhatIsNotAFolder(t *testing.T) {
	t.Parallel()
	for name, prepare := range map[string]func(repository string){
		"link": func(repository string) {
			require.NoError(t, os.Symlink(t.TempDir(), filepath.Join(repository, ".minke")))
		},
		"file": func(repository string) { write(t, repository, ".minke", "") },
		"tracked": func(repository string) {
			write(t, repository, ".minke/settings", "")
			git(t, repository, "add", "-A")
		},
	} {
		t.Run(name, func(t *testing.T) {
			repository := newRepository(t)
			prepare(repository)
			require.ErrorIs(t, g.PrepareFolders(t.Context(), repository), project.ErrFolder)
		})
	}
}

func TestBranches(t *testing.T) {
	t.Parallel()
	repository := newRepository(t)
	git(t, repository, "branch", "feat/x")
	git(t, repository, "branch", "Other")
	for name, want := range map[string]string{"feat": "feat/x", "FEAT": "feat/x", "other": "Other", "new": "", "fea": ""} {
		got, err := g.FindBranchInTheWay(t.Context(), repository, name)
		require.NoError(t, err)
		assert.Equal(t, want, got, name)
	}
	_, err := g.ResolveBranch(t.Context(), repository, "feat/x")
	require.NoError(t, err)
	for _, name := range []string{"gone", "HEAD", "main~0", ""} {
		_, err = g.ResolveBranch(t.Context(), repository, name)
		require.ErrorIs(t, err, worktree.ErrNoBaseBranch, name)
	}
	require.ErrorIs(t, g.CheckBranchName(t.Context(), "HEAD"), worktree.ErrBranchName)
	require.NoError(t, g.CheckBranchName(t.Context(), "HAR-1"))

	names, byDefault, err := g.Branches(t.Context(), repository)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"main", "feat/x", "Other"}, names)
	assert.Equal(t, "main", byDefault)
	git(t, repository, "update-ref", "refs/remotes/origin/Other", "main")
	git(t, repository, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/Other")
	_, byDefault, err = g.Branches(t.Context(), repository)
	require.NoError(t, err)
	assert.Equal(t, "Other", byDefault)
}

func TestInspectTellsWhatIsThere(t *testing.T) {
	t.Parallel()
	type facts = worktree.Facts
	here := worktree.Glance{RepositoryPresent: true, Content: worktree.ContentFiles, HasGitFile: true}
	files, nothing := here, worktree.Glance{RepositoryPresent: true, Content: worktree.ContentNothing}
	files.HasGitFile = false
	for name, test := range map[string]struct {
		change func(w worktree.Worktree)
		want   func(w worktree.Worktree) facts
	}{
		"ready": {func(worktree.Worktree) {}, func(worktree.Worktree) facts {
			return facts{Glance: here, Connected: true, Registered: true}
		}},
		"deleted": {func(w worktree.Worktree) { require.NoError(t, os.RemoveAll(w.Folder)) }, func(worktree.Worktree) facts {
			return facts{Glance: nothing, Registered: true, BranchExists: true}
		}},
		// Git finds the project around it, and answers without an error.
		"without its .git file": {func(w worktree.Worktree) { require.NoError(t, os.Remove(filepath.Join(w.Folder, ".git"))) }, func(worktree.Worktree) facts {
			return facts{Glance: files, Registered: true, BranchExists: true}
		}},
		"deleted and pruned": {func(w worktree.Worktree) { git(t, w.Repository, "worktree", "remove", "-f", "-f", w.Folder) }, func(worktree.Worktree) facts {
			return facts{Glance: nothing, BranchExists: true}
		}},
		"deleted with its branch": {func(w worktree.Worktree) {
			git(t, w.Repository, "worktree", "remove", "-f", "-f", w.Folder)
			git(t, w.Repository, "branch", "-D", w.Branch)
		}, func(worktree.Worktree) facts { return facts{Glance: nothing} }},
		"another repository": {func(w worktree.Worktree) {
			require.NoError(t, os.RemoveAll(w.Folder))
			git(t, w.Repository, "init", "-q", w.Folder)
		}, func(worktree.Worktree) facts { return facts{Glance: here, Registered: true, BranchExists: true} }},
		"moved with Git": {func(w worktree.Worktree) {
			git(t, w.Repository, "worktree", "move", "-f", "-f", w.Folder, w.Repository+"-moved")
		}, func(w worktree.Worktree) facts {
			return facts{Glance: nothing, MovedTo: w.Repository + "-moved", BranchExists: true, BranchUsedAt: w.Repository + "-moved"}
		}},
		"project away": {func(w worktree.Worktree) { require.NoError(t, os.Rename(w.Repository, w.Repository+"-away")) }, func(worktree.Worktree) facts {
			return facts{Glance: worktree.Glance{Content: worktree.ContentNothing}}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			w := created(t, newRepository(t), "HAR-1")
			test.change(w)
			assert.Equal(t, test.want(w), inspect(t, w))
		})
	}
}

func TestRestoreFromIndexBringsBackWhatWasStaged(t *testing.T) {
	t.Parallel()
	w := created(t, newRepository(t), "HAR-1")
	write(t, w.Folder, "a.txt", "committed\n")
	git(t, w.Folder, "commit", "-qam", "second")
	write(t, w.Folder, "a.txt", "staged\n")
	git(t, w.Folder, "add", "-A")
	write(t, w.Folder, "b.txt", "lost\n")
	require.NoError(t, os.RemoveAll(w.Folder))
	// From tries that were cut off.
	write(t, w.Registration, "index.lock", "")
	write(t, filepath.Dir(w.Folder), "..restoring-HAR-1/a.txt", "half")

	require.NoError(t, g.RestoreFromIndex(t.Context(), w))

	assert.True(t, inspect(t, w).Connected)
	assert.Equal(t, "staged\n", read(t, w.Folder, "a.txt"))
	assert.Equal(t, "M  a.txt", ask(t, w.Folder, "status", "--porcelain"))
	assert.Equal(t, "second", ask(t, w.Folder, "log", "-1", "--format=%s"))
	left, err := os.ReadDir(filepath.Dir(w.Folder))
	require.NoError(t, err)
	assert.Len(t, left, 1)
}

func TestRestoreOverwritesNothing(t *testing.T) {
	t.Parallel()
	w := created(t, newRepository(t), "HAR-1")
	require.NoError(t, os.RemoveAll(w.Folder))
	write(t, w.Folder, "mine.txt", "mine")

	require.ErrorAs(t, g.RestoreFromIndex(t.Context(), w), new(*worktree.RefusedError))

	assert.Equal(t, "mine", read(t, w.Folder, "mine.txt"))
}

func TestAddFromBranchAndWriteGitFile(t *testing.T) {
	t.Parallel()
	w := created(t, newRepository(t), "HAR-1")
	write(t, w.Folder, "a.txt", "second\n")
	git(t, w.Folder, "commit", "-qam", "second")
	git(t, w.Repository, "worktree", "remove", "-f", "-f", w.Folder)

	registration, err := g.AddFromBranch(t.Context(), w)
	require.NoError(t, err)
	w.Registration = registration
	assert.Equal(t, "second\n", read(t, w.Folder, "a.txt"))

	write(t, w.Folder, "a.txt", "not committed\n")
	require.NoError(t, os.Remove(filepath.Join(w.Folder, ".git")))
	require.NoError(t, g.WriteGitFile(w))
	assert.True(t, inspect(t, w).Connected)
	assert.Equal(t, "M a.txt", ask(t, w.Folder, "status", "--porcelain"))
}

func TestRemove(t *testing.T) {
	t.Parallel()
	w := created(t, newRepository(t), "HAR-1")
	losses, err := g.CountLosses(t.Context(), w)
	require.NoError(t, err)
	assert.Equal(t, worktree.Losses{}, losses)

	require.NoError(t, os.Remove(filepath.Join(w.Folder, "a.txt")))
	losses, err = g.CountLosses(t.Context(), w)
	require.NoError(t, err)
	assert.Equal(t, worktree.Losses{Files: 1}, losses)

	write(t, w.Folder, "new/one.txt", "")
	write(t, w.Folder, "new/two.txt", "")
	git(t, w.Folder, "switch", "-q", "--detach")
	git(t, w.Folder, "commit", "-q", "--allow-empty", "-m", "on no branch")
	losses, err = g.CountLosses(t.Context(), w)
	require.NoError(t, err)
	assert.Equal(t, worktree.Losses{Files: 3, Commits: 1}, losses)

	require.ErrorAs(t, g.Remove(t.Context(), w, false), new(*worktree.LossesError))
	assert.FileExists(t, filepath.Join(w.Folder, "new/one.txt"))
	assert.FileExists(t, filepath.Join(w.Registration, "locked"))

	require.NoError(t, g.Remove(t.Context(), w, true))
	assert.NoDirExists(t, w.Folder)
	assert.NoDirExists(t, w.Registration)
	assert.Equal(t, w.BaseCommit, ask(t, w.Repository, "rev-parse", "HAR-1"))
}

func TestPasswordsAreMasked(t *testing.T) {
	t.Parallel()
	_, err := run(t.Context(), newRepository(t), "ls-remote", "file://me:secret@/nowhere")
	require.Error(t, err)
	var command *commandError
	require.ErrorAs(t, err, &command)
	assert.NotContains(t, command.output+command.message, "secret")
	assert.Equal(t, "to https://example.com/x", maskPasswords("to https://me:secret@example.com/x"))
}

func TestRemoveWithASubmodule(t *testing.T) {
	t.Parallel()
	repository, library := newRepository(t), newRepository(t)
	git(t, repository, "-c", "protocol.file.allow=always", "submodule", "add", "-q", library, "library")
	git(t, repository, "commit", "-qm", "Library")
	w := created(t, repository, "one")
	git(t, w.Folder, "-c", "protocol.file.allow=always", "submodule", "update", "--init", "-q")
	inside := filepath.Join(w.Folder, "library")

	git(t, inside, "switch", "-qc", "work")
	git(t, inside, "-c", "user.name=T", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "Only here")
	git(t, inside, "switch", "-q", "--detach", "HEAD~")
	losses, err := g.CountLosses(t.Context(), w)
	require.NoError(t, err)
	assert.Equal(t, 1, losses.Commits)
	require.Error(t, g.Remove(t.Context(), w, false))
	assert.DirExists(t, inside)

	git(t, inside, "branch", "-qD", "work")
	require.NoError(t, g.Remove(t.Context(), w, false))
	assert.NoDirExists(t, w.Folder)
}

func TestRemoveNeverTakesTheProjectItself(t *testing.T) {
	t.Parallel()
	project := newRepository(t)
	linked := filepath.Join(t.TempDir(), "linked") // Git would remove this one.
	git(t, project, "worktree", "add", "-q", linked)
	for _, folder := range []string{project, linked} {
		for _, force := range []bool{false, true} {
			err := g.Remove(t.Context(), worktree.Worktree{SessionID: "s1", Repository: folder, Folder: folder + "/."}, force)
			require.ErrorAs(t, err, new(*worktree.RefusedError))
		}
		assert.FileExists(t, filepath.Join(folder, "a.txt"))
	}
}
