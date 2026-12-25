package api

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/api/v1/branches"
	"github.com/cgund98/minke/backend/api/v1/problems"
)

func (s *server) edit(t *testing.T, edit branches.CommitEdit) branches.BranchState {
	t.Helper()
	edit.Expected = expected(s.branch(t))
	return decode[branches.BranchState](t, s.do(t, http.MethodPost, session+"/branch/edit", edit, nil), http.StatusOK)
}

func (s *server) rebase(t *testing.T, base string) branches.BranchState {
	t.Helper()
	return decode[branches.BranchState](t, s.do(t, http.MethodPost, session+"/branch/rebase",
		branches.RebaseRequest{Base: base, Expected: expected(s.branch(t))}, nil), http.StatusOK)
}

// expecting posts to a route that takes only what is on the screen.
func (s *server) expecting(t *testing.T, path string) branches.BranchState {
	t.Helper()
	return decode[branches.BranchState](t, s.do(t, http.MethodPost, session+path, expected(s.branch(t)), nil), http.StatusOK)
}

func readFile(t *testing.T, folder, name string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(folder, name)) //nolint:gosec // The test's own.
	require.NoError(t, err)
	return string(content)
}

func TestEveryEditAndItsUndo(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	folder, _ := s.addSessionWithOrigin(t)
	commitFile(t, folder, "one.txt", "1\n", "One")
	commitFile(t, folder, "two.txt", "2\n", "Two")
	commitFile(t, folder, "three.txt", "3\n", "Three")
	s.step(t, branches.BranchSteps{Push: "normal"})
	writeFile(t, folder, "one.txt", "edited\n")
	writeFile(t, folder, "new.txt", "new\n")
	before := s.branch(t)
	three, two, one := before.Commits[0].SHA, before.Commits[1].SHA, before.Commits[2].SHA
	assert.True(t, before.CanChange)

	for name, test := range map[string]struct {
		edit   branches.CommitEdit
		want   []string
		what   string
		commit int // Which one has the button.
		files  int // Not committed after it.
	}{
		"reword":  {branches.CommitEdit{Action: "reword", Commit: two, Message: &branches.CommitMessage{Subject: "Deux"}}, []string{"Three", "Deux", "One"}, "new message", 1, 2},
		"squash":  {branches.CommitEdit{Action: "squash_into", Commit: three, Target: one}, []string{"Two", "One"}, "squash", 1, 2},
		"fold":    {branches.CommitEdit{Action: "fold_into", Commit: one}, []string{"Three", "Two", "One"}, "fold", 2, 0},
		"move":    {branches.CommitEdit{Action: "move", Commit: one, Position: 0}, []string{"One", "Three", "Two"}, "move", 0, 2},
		"take it": {branches.CommitEdit{Action: "uncommit", Commit: three}, []string{"Two", "One"}, "uncommit", 0, 3},
		"drop":    {branches.CommitEdit{Action: "drop", Commit: two}, []string{"Three", "One"}, "drop", 1, 2},
	} {
		state := s.edit(t, test.edit)
		assert.Nil(t, state.Problem, name)
		assert.Equal(t, test.want, subjects(state.Commits), name)
		assert.Len(t, state.Files, test.files, name)
		assert.Equal(t, &branches.UndoableChange{What: test.what, Commit: state.Commits[test.commit].SHA}, state.Undoable, name)
		assert.Equal(t, "edited\n", readFile(t, folder, "one.txt"), name)
		assert.Equal(t, "new\n", readFile(t, folder, "new.txt"), name)
		if name == "drop" {
			assert.NoFileExists(t, filepath.Join(folder, "two.txt"))
		}
		state = s.expecting(t, "/branch/undo")
		assert.Equal(t, before.Head, state.Head, name)
		assert.Equal(t, before.Files, state.Files, name)
		assert.Nil(t, state.Undoable, name)
		assert.Equal(t, "2\n", readFile(t, folder, "two.txt"), name)
	}

	stale := branches.CommitEdit{Action: "drop", Commit: two, Expected: branches.ExpectedBranch{Head: two, Origin: before.Origin}}
	requireProblem(t, s.do(t, http.MethodPost, session+"/branch/edit", stale, nil), http.StatusConflict, problems.TypeBranchChanged)
	state := s.edit(t, branches.CommitEdit{Action: "move", Commit: one, Position: 0})
	assert.Len(t, state.Replaced, 3)
	for _, commit := range state.Replaced {
		assert.True(t, commit.OlderVersion)
	}
}

func TestRebaseOnWhatOriginHas(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	folder, origin := s.addSessionWithOrigin(t)
	commitFile(t, folder, "one.txt", "1\n", "One")
	s.step(t, branches.BranchSteps{Push: "normal"})
	writeFile(t, folder, "new.txt", "new\n")
	clone := filepath.Join(t.TempDir(), "clone")
	runGit(t, filepath.Dir(clone), "clone", "-q", origin, clone)
	commitFile(t, clone, "theirs.txt", "x\n", "Main goes on")
	runGit(t, clone, "push", "-q")

	// Looking at the branch is enough to hear of it.
	s.do(t, http.MethodGet, session+"/branch?opened=true", nil, nil)
	require.Eventually(t, func() bool { return s.branch(t).BehindCount == 1 }, 10*time.Second, 50*time.Millisecond)
	assert.Equal(t, []string{"Main goes on"}, subjects(s.branch(t).Behind))

	state := s.rebase(t, "")
	assert.Nil(t, state.Problem)
	assert.Zero(t, state.BehindCount)
	assert.Equal(t, []string{"One"}, subjects(state.Commits), "without those of main")
	assert.Equal(t, []string{"One"}, subjects(state.Replaced))
	assert.True(t, state.Replaced[0].OlderVersion)
	assert.Equal(t, &branches.UndoableChange{What: "rebase"}, state.Undoable)
	assert.Equal(t, "x\n", readFile(t, folder, "theirs.txt"))
	assert.Equal(t, "new\n", readFile(t, folder, "new.txt"))
	assert.True(t, s.list(t)[0].Worktree.Summary.Rebased)

	state = s.expecting(t, "/branch/undo")
	assert.Equal(t, 1, state.BehindCount)
	assert.NoFileExists(t, filepath.Join(folder, "theirs.txt"))
	s.rebase(t, "")
	state = s.step(t, branches.BranchSteps{Push: "force"})
	assert.Equal(t, state.Head, askGit(t, origin, "rev-parse", "one"))
	assert.Nil(t, state.Undoable)
}

// conflict returns a session that waits at a conflict in a.txt.
func startPaused(t *testing.T, s *server) (folder string, before, paused branches.BranchState) {
	t.Helper()
	folder, _ = s.addSessionWithOrigin(t)
	commitFile(t, folder, "a.txt", "ours\n", "Ours")
	writeFile(t, folder, "new.txt", "new\n")
	main := filepath.Dir(filepath.Dir(filepath.Dir(folder)))
	commitFile(t, main, "a.txt", "main\n", "Main goes on")
	before = s.branch(t)
	return folder, before, s.rebase(t, "")
}

func TestConflictPausesARebase(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	folder, before, state := startPaused(t, s)
	require.NotNil(t, state.Paused)
	assert.Equal(t, branches.PausedRebase{What: "rebase", Base: "main", Commit: before.Head, Files: []string{"a.txt"}, Number: 1, Total: 1}, *state.Paused)
	assert.Equal(t, before.Head, state.Head)
	assert.Empty(t, state.Blocked)
	diff := decode[branches.BranchDiff](t, s.do(t, http.MethodGet, session+"/changes?scope=conflict", nil, nil), http.StatusOK)
	require.Len(t, diff.Files, 1)
	assert.True(t, s.list(t)[0].Worktree.Summary.Paused)
	requireProblem(t, s.do(t, http.MethodPost, session+"/branch/rebase/continue", expected(state), nil), http.StatusConflict, problems.TypeBranchStepImpossible)
	requireProblem(t, s.do(t, http.MethodPost, session+"/branch/steps", branches.BranchSteps{Push: "normal", Expected: expected(state)}, nil),
		http.StatusConflict, problems.TypeBranchStepImpossible)
	res := s.do(t, http.MethodDelete, session, nil, nil)
	assert.Equal(t, http.StatusConflict, res.status, "it would lose what is set aside: %s", res.body)

	state = s.expecting(t, "/branch/rebase/cancel")
	assert.Nil(t, state.Paused)
	assert.Equal(t, before.Head, state.Head)
	assert.Equal(t, before.Files, state.Files)
	assert.Equal(t, "ours\n", readFile(t, folder, "a.txt"))

	s.rebase(t, "")
	writeFile(t, folder, "a.txt", "both\n")
	assert.Empty(t, s.branch(t).Paused.Files)
	state = s.expecting(t, "/branch/rebase/continue")
	assert.Nil(t, state.Paused)
	assert.Nil(t, state.Problem)
	assert.Equal(t, []string{"Ours"}, subjects(state.Commits))
	assert.Equal(t, []branches.ChangedFile{{Path: "new.txt", Added: 1}}, state.Files)
	assert.Equal(t, "both\n", readFile(t, folder, "a.txt"))
	state = s.expecting(t, "/branch/undo")
	assert.Equal(t, before.Head, state.Head)
	assert.Equal(t, "ours\n", readFile(t, folder, "a.txt"))
	assert.Equal(t, "new\n", readFile(t, folder, "new.txt"))
}

func TestPausedRebaseOutlivesACrashAndATerminal(t *testing.T) {
	t.Parallel()
	appPath := t.TempDir()
	s := startServerIn(t, appPath)
	folder, before, _ := startPaused(t, s)
	s.kill(t)
	s = startServerIn(t, appPath)
	state := s.branch(t)
	require.NotNil(t, state.Paused)
	assert.Equal(t, []string{"a.txt"}, state.Paused.Files)

	runGit(t, folder, "rebase", "--abort")
	state = s.branch(t)
	assert.Nil(t, state.Paused)
	assert.Empty(t, state.Blocked)
	assert.Equal(t, before.Files, state.Files, "what was set aside is back")

	s.rebase(t, "")
	writeFile(t, folder, "a.txt", "both\n")
	runGit(t, folder, "add", "a.txt")
	runGit(t, folder, "-c", "core.editor=true", "rebase", "--continue")
	state = s.branch(t)
	assert.Nil(t, state.Paused)
	assert.Zero(t, state.BehindCount)
	assert.Equal(t, before.Files, state.Files)
	assert.Equal(t, "rebase", state.Undoable.What)
}

func TestCodeReviewFollowsTheSourceBranch(t *testing.T) {
	t.Parallel()
	h := startHosted(t)
	h.create(t)
	main := filepath.Dir(filepath.Dir(filepath.Dir(h.folder)))
	runGit(t, main, "checkout", "-q", "-b", "dev")
	commitFile(t, main, "dev.txt", "1\n", "Dev goes on")
	runGit(t, main, "push", "-q", "origin", "dev")
	state := h.rebase(t, "dev")
	assert.Equal(t, "dev", state.Base)
	assert.Equal(t, "dev", h.review(t).Retargets)
	state = h.step(t, branches.BranchSteps{Push: "force"})
	h.change(func(hub *fakeGitHub) { hub.Review["headRefOid"] = state.Head })
	require.Eventually(t, func() bool { return h.review(t).CodeReview.Base == "dev" }, 30*time.Second, 100*time.Millisecond)
	assert.Empty(t, h.review(t).Retargets)

	// The same commit under another name leaves nothing to push, so it follows at once.
	runGit(t, h.folder, "branch", "next", "dev")
	state = h.rebase(t, "next")
	assert.Equal(t, state.Origin, state.Head)
	require.Eventually(t, func() bool { return h.review(t).CodeReview.Base == "next" }, 30*time.Second, 100*time.Millisecond)
}

// settled waits until Minke has put back what it had set aside, which it does by itself.
func (s *server) settled(t *testing.T) (state branches.BranchState) {
	t.Helper()
	require.Eventually(t, func() bool {
		state = s.branch(t)
		return state.Blocked == "" && state.Busy == ""
	}, 10*time.Second, 50*time.Millisecond)
	return state
}

func TestWorkAfterAnAbortInATerminalStays(t *testing.T) {
	t.Parallel()
	appPath := t.TempDir()
	s := startServerIn(t, appPath)
	folder, before, _ := startPaused(t, s)
	s.kill(t)
	runGit(t, folder, "rebase", "--abort")
	writeFile(t, folder, "new.txt", "a day of work\n")
	s = startServerIn(t, appPath)
	state := s.settled(t)
	assert.Nil(t, state.Paused)
	assert.Equal(t, before.Head, state.Head)
	assert.Equal(t, "a day of work\n", readFile(t, folder, "new.txt"))
	refs := askGit(t, folder, "for-each-ref", "--format=%(refname)", "refs/minke/set-aside")
	require.NotNil(t, state.Problem)
	assert.Equal(t, "put_back", state.Problem.Kind)
	assert.Contains(t, state.Problem.Message, refs)
	assert.Equal(t, "new", askGit(t, folder, "show", refs+":new.txt"))
	runGit(t, folder, "add", "--all")
	runGit(t, folder, "commit", "-qm", "All")
	s.step(t, branches.BranchSteps{Push: "normal"})
	res := s.do(t, http.MethodDelete, session, nil, nil)
	assert.Equal(t, http.StatusConflict, res.status, "only the ref has it: %s", res.body)
}

func TestCommitAfterAnAbortInATerminalStays(t *testing.T) {
	t.Parallel()
	appPath := t.TempDir()
	s := startServerIn(t, appPath)
	folder, _ := s.addSessionWithOrigin(t)
	commitFile(t, folder, "a.txt", "1\n", "One")
	commitFile(t, folder, "a.txt", "2\n", "Two")
	two := askGit(t, folder, "rev-parse", "HEAD")
	require.NotNil(t, s.edit(t, branches.CommitEdit{Action: "move", Commit: two, Position: 1}).Paused)
	s.kill(t)
	runGit(t, folder, "rebase", "--abort")
	commitFile(t, folder, "b.txt", "mine\n", "Mine")
	s = startServerIn(t, appPath)
	state := s.settled(t)
	assert.Nil(t, state.Paused)
	assert.Nil(t, state.Undoable, "nothing was moved")
	assert.Equal(t, []string{"Mine", "Two", "One"}, subjects(state.Commits))
}

func TestIgnoredFileOutlivesAConflictAndItsUndo(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	folder, _ := s.addSessionWithOrigin(t)
	commitFile(t, folder, "a.txt", "ours\n", "Ours")
	writeFile(t, folder, ".gitignore", ".env\n")
	writeFile(t, folder, ".env", "SECRET=1\n")
	commitFile(t, filepath.Dir(filepath.Dir(filepath.Dir(folder))), "a.txt", "main\n", "Main goes on")
	require.NotNil(t, s.rebase(t, "").Paused)
	writeFile(t, folder, "a.txt", "both\n")
	state := s.expecting(t, "/branch/rebase/continue")
	assert.Nil(t, state.Problem)
	assert.Equal(t, []string{"Ours"}, subjects(state.Commits))
	assert.NotContains(t, askGit(t, folder, "ls-tree", "-r", "--name-only", "HEAD"), ".env")
	s.expecting(t, "/branch/undo")
	assert.Equal(t, "SECRET=1\n", readFile(t, folder, ".env"))
}
