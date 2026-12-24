package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/api/v1/branches"
	"github.com/cgund98/minke/backend/api/v1/problems"
	"github.com/cgund98/minke/backend/api/v1/sessions"
)

// addSessionWithOrigin returns the folders of a session's worktree and of the bare origin.
func (s *server) addSessionWithOrigin(t *testing.T) (folder, origin string) {
	t.Helper()
	repository := newRepository(t)
	runGit(t, repository, "config", "user.name", "Test")
	runGit(t, repository, "config", "user.email", "test@example.com")
	runGit(t, repository, "config", "commit.gpgsign", "false")
	origin = filepath.Join(t.TempDir(), "origin.git")
	runGit(t, repository, "init", "-q", "--bare", "-b", "main", origin)
	runGit(t, repository, "remote", "add", "origin", origin)
	runGit(t, repository, "push", "-q", "origin", "main")
	folder = s.addSession(t, repository)
	require.Eventually(t, func() bool { return s.list(t)[0].Worktree.Condition == "ready" }, 10*time.Second, 20*time.Millisecond)
	return folder, origin
}

func (s *server) branch(t *testing.T) branches.BranchState {
	t.Helper()
	return decode[branches.BranchState](t, s.do(t, http.MethodGet, session+"/branch", nil, nil), http.StatusOK)
}

func expected(state branches.BranchState) branches.ExpectedBranch {
	return branches.ExpectedBranch{Head: state.Head, Origin: state.Origin}
}

func (s *server) step(t *testing.T, steps branches.BranchSteps) branches.BranchState {
	t.Helper()
	steps.Expected = expected(s.branch(t))
	return decode[branches.BranchState](t, s.do(t, http.MethodPost, session+"/branch/steps", steps, nil), http.StatusOK)
}

func subjects(commits []branches.BranchCommit) []string {
	list := []string{}
	for _, commit := range commits {
		list = append(list, commit.Subject)
	}
	return list
}

func TestBranchFromFirstCommitToForcePush(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	folder, origin := s.addSessionWithOrigin(t)
	writeFile(t, folder, "retry.ts", "1\n2\n")

	state := s.branch(t)
	assert.Equal(t, []branches.ChangedFile{{Path: "retry.ts", Added: 2}}, state.Files)
	assert.Equal(t, "Update retry.ts", state.CommitDraft.Subject)
	diff := decode[branches.BranchDiff](t, s.do(t, http.MethodGet, session+"/changes?scope=uncommitted", nil, nil), http.StatusOK)
	require.Len(t, diff.Files, 1)
	assert.Equal(t, []string{"+1", "+2"}, diff.Files[0].Hunks[0].Lines)
	requireProblem(t, s.do(t, http.MethodGet, session+"/changes?scope=push", nil, nil), http.StatusNotFound, problems.TypeCommitNotFound)

	state = s.step(t, branches.BranchSteps{Shape: "commit", Message: &state.CommitDraft, Push: "normal"})
	assert.Equal(t, state.Head, state.Origin)
	commitFile(t, folder, "in-a-terminal.txt", "x\n", "In a terminal")
	assert.Equal(t, []string{"In a terminal", "Update retry.ts"}, subjects(s.branch(t).Commits))
	require.Eventually(t, func() bool {
		s.branch(t)
		return assert.ObjectsAreEqual(&sessions.BranchSummary{ToPush: 1}, s.list(t)[0].Worktree.Summary)
	}, 5*time.Second, 20*time.Millisecond)

	stale := branches.BranchSteps{Push: "normal", Expected: expected(state)}
	requireProblem(t, s.do(t, http.MethodPost, session+"/branch/steps", stale, nil), http.StatusConflict, problems.TypeBranchChanged)
	message := branches.CommitMessage{Subject: "Retry", Body: "All of it"}
	refused := branches.BranchSteps{Shape: "squash", Message: &message, Push: "normal", Expected: expected(s.branch(t))}
	requireProblem(t, s.do(t, http.MethodPost, session+"/branch/steps", refused, nil), http.StatusConflict, problems.TypeBranchStepImpossible)
	assert.Len(t, s.branch(t).Commits, 2, "nothing is done, not even the squash")

	state = s.step(t, branches.BranchSteps{Shape: "squash", Message: &message})
	assert.Equal(t, []string{"Update retry.ts"}, subjects(state.Replaced))
	assert.Equal(t, &branches.UndoableChange{What: "squash", Commit: state.Head}, state.Undoable)
	state = decode[branches.BranchState](t, s.do(t, http.MethodPost, session+"/branch/undo", expected(state), nil), http.StatusOK)
	assert.Len(t, state.Commits, 2)
	state = s.step(t, branches.BranchSteps{Shape: "squash", Message: &message, Push: "force"})
	assert.Equal(t, state.Head, askGit(t, origin, "rev-parse", "one"))
	assert.Empty(t, state.Replaced)
	assert.Equal(t, message, state.Commits[0].CommitMessage)
}

func TestHookAndSomebodyElsesPush(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	folder, origin := s.addSessionWithOrigin(t)
	commitFile(t, folder, "a.txt", "1\n", "First")
	s.step(t, branches.BranchSteps{Push: "normal"})

	clone := filepath.Join(t.TempDir(), "clone")
	runGit(t, filepath.Dir(clone), "clone", "-q", "-b", "one", origin, clone)
	writeFile(t, clone, "their.txt", "x\n")
	runGit(t, clone, "add", "-A")
	runGit(t, clone, "commit", "-q", "-m", "Theirs", "--author=Priya <priya@example.com>")
	runGit(t, clone, "push", "-q")

	hook := filepath.Join(askGit(t, folder, "rev-parse", "--path-format=absolute", "--git-common-dir"), "hooks", "pre-commit")
	require.NoError(t, os.MkdirAll(filepath.Dir(hook), 0o700))
	require.NoError(t, os.WriteFile(hook, []byte("#!/bin/sh\necho no console.log; exit 1\n"), 0o700)) //nolint:gosec // A hook has to run.
	writeFile(t, folder, "b.txt", "2\n")
	steps := branches.BranchSteps{Shape: "commit", Message: &branches.CommitMessage{Subject: "Second"}, Push: "normal"}
	state := s.step(t, steps)
	require.NotNil(t, state.Problem)
	assert.Equal(t, branches.BranchProblem{Kind: "commit_hook", Message: "A hook stopped the commit.", Output: "no console.log", Files: []string{}}, *state.Problem)
	assert.True(t, s.list(t)[0].Worktree.Summary.Problem)

	steps.SkipHooks = true
	state = s.step(t, steps)
	assert.Nil(t, state.Problem)
	require.Equal(t, []string{"Theirs"}, subjects(state.Theirs))
	assert.Equal(t, "Priya", state.Theirs[0].Author)
	assert.False(t, state.Theirs[0].Ours)
	state = decode[branches.BranchState](t, s.do(t, http.MethodPost, session+"/branch/bring-in", expected(state), nil), http.StatusOK)
	assert.Equal(t, []string{"Second", "Theirs", "First"}, subjects(state.Commits))
	state = s.step(t, branches.BranchSteps{Push: "normal"})
	assert.Equal(t, state.Head, askGit(t, origin, "rev-parse", "one"))

	// While the agent works, Git waits.
	w := s.openWindow(t)
	s.sendMessage(t, "hang "+filepath.Join(t.TempDir(), "pids"))
	w.untilStatus("working")
	assert.True(t, s.branch(t).AgentWorks)
	res := s.do(t, http.MethodPost, session+"/branch/steps", branches.BranchSteps{Push: "force", Expected: expected(state)}, nil)
	requireProblem(t, res, http.StatusConflict, problems.TypeWorktreeInUse)
}

// Git would find the project around a worktree whose .git file is gone.
func TestStepNeverReachesTheProjectAroundTheWorktree(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	folder, _ := s.addSessionWithOrigin(t)
	repository := filepath.Dir(filepath.Dir(filepath.Dir(folder)))
	reading := filepath.Join(t.TempDir(), "reading")
	writeFile(t, repository, ".git/info/attributes", "slow.txt filter=slow\n")
	runGit(t, repository, "config", "filter.slow.clean", "touch '"+reading+"'; sleep 1; cat")
	writeFile(t, repository, "private.txt", "not committed\n")
	writeFile(t, folder, "slow.txt", "x\n")
	steps := branches.BranchSteps{Shape: "commit", Message: &branches.CommitMessage{Subject: "Session"}, Expected: expected(s.branch(t))}
	before := askGit(t, repository, "rev-parse", "main")
	require.NoError(t, os.Remove(reading))

	removed := make(chan error, 1)
	go func() {
		for range 1000 {
			if _, err := os.Stat(reading); err == nil {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		removed <- os.Remove(filepath.Join(folder, ".git"))
	}()
	s.do(t, http.MethodPost, session+"/branch/steps", steps, nil)
	require.NoError(t, <-removed)

	assert.Equal(t, before, askGit(t, repository, "rev-parse", "main"))
	assert.Equal(t, "?? private.txt", askGit(t, repository, "status", "--porcelain"))
}

func TestClaudeWritesAMessage(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	folder, _ := s.addSessionWithOrigin(t)
	ask := func(shape string) response {
		return s.do(t, http.MethodPost, session+"/branch/message", branches.MessageRequest{Shape: shape}, nil)
	}
	requireProblem(t, ask("commit"), http.StatusConflict, problems.TypeBranchStepImpossible)

	writeFile(t, folder, "retry.ts", "retries\n")
	before := s.branch(t)
	message := decode[branches.CommitMessage](t, ask("commit"), http.StatusOK)
	assert.Equal(t, branches.CommitMessage{Subject: "Add retries", Body: "Because it was missing."}, message)
	assert.Equal(t, before, s.branch(t), "only the message is written")

	s.step(t, branches.BranchSteps{Shape: "commit", Message: &message})
	writeFile(t, folder, "retry.ts", "signed out\n")
	assert.Equal(t, message, decode[branches.CommitMessage](t, ask("reword"), http.StatusOK), "of the commit, without the changes")
	requireProblem(t, ask("commit"), http.StatusBadGateway, problems.TypeAgentGaveNoAnswer)

	// The clean exit at the end of the test shows that Minke does not wait for this one.
	asked := filepath.Join(t.TempDir(), "asked")
	writeFile(t, folder, "retry.ts", "hang "+asked+"\n")
	go func() {
		request, err := http.NewRequest(http.MethodPost, "http://"+s.addr+session+"/branch/message", strings.NewReader(`{"shape":"commit"}`))
		if err != nil {
			return
		}
		request.Header.Set("Authorization", "Bearer "+token)
		request.Header.Set("Content-Type", "application/json")
		if answer, err := http.DefaultClient.Do(request); err == nil {
			_ = answer.Body.Close()
		}
	}()
	require.Eventually(t, func() bool {
		_, err := os.Stat(asked)
		return err == nil
	}, 10*time.Second, 20*time.Millisecond)
}
