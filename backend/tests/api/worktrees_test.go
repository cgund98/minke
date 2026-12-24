package api

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/api/v1/chat"
	"github.com/cgund98/minke/backend/api/v1/events"
	"github.com/cgund98/minke/backend/api/v1/problems"
	"github.com/cgund98/minke/backend/api/v1/projects"
	"github.com/cgund98/minke/backend/api/v1/sessions"
)

func askGit(t *testing.T, folder string, args ...string) string {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "git", append([]string{"-C", folder}, args...)...).Output()
	require.NoError(t, err, args)
	return strings.TrimSpace(string(out))
}

func writeFile(t *testing.T, folder, name, content string) {
	t.Helper()
	path := filepath.Join(folder, name)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

func commitFile(t *testing.T, folder, name, content, subject string) {
	t.Helper()
	writeFile(t, folder, name, content)
	runGit(t, folder, "add", "-A")
	runGit(t, folder, "commit", "-q", "-m", subject)
}

func (s *server) list(t *testing.T) []sessions.Session {
	t.Helper()
	return decode[sessions.SessionList](t, s.do(t, http.MethodGet, "/api/v1/sessions", nil, nil), http.StatusOK).Sessions
}

// untilCondition reads the stream until the worktree of s1 is as named.
func (w *window) untilCondition(condition string) {
	w.t.Helper()
	for w.condition != condition {
		if now := w.server.list(w.t); len(now) > 0 && now[0].Worktree.Condition == condition {
			w.condition = condition
			return
		}
		w.read()
	}
}

func TestEverySessionHasAWorktreeOfItsOwn(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	repository := newRepository(t)
	commitFile(t, repository, "a.txt", "main\n", "second")
	runGit(t, repository, "branch", "old", "HEAD~1")
	project := s.openProject(t, repository)

	branches := decode[projects.BranchList](t, s.do(t, http.MethodGet, "/api/v1/projects/"+project.ID+"/branches", nil, nil), http.StatusOK)
	assert.ElementsMatch(t, []string{"main", "old"}, branches.Branches)
	assert.Equal(t, "main", branches.Default)

	first := s.addSession(t, repository)
	other := sessions.NewSession{ProjectID: project.ID, Name: "two", BaseBranch: "old"}
	second := decode[sessions.Session](t, s.do(t, http.MethodPut, "/api/v1/sessions/s2", other, nil), http.StatusOK)
	w := s.openWindow(t)
	w.untilCondition("ready")
	require.Eventually(t, func() bool { return s.list(t)[1].Worktree.Condition == "ready" }, 10*time.Second, 20*time.Millisecond)

	writeFile(t, first, "a.txt", "first\n")
	assert.NoFileExists(t, filepath.Join(second.Folder, "a.txt"), "it started from another branch")
	content, err := os.ReadFile(filepath.Join(repository, "a.txt")) //nolint:gosec // The test's own.
	require.NoError(t, err)
	assert.Equal(t, "main\n", string(content))
	assert.Empty(t, askGit(t, repository, "status", "--porcelain"))
	assert.Equal(t, "main", askGit(t, repository, "branch", "--show-current"))
	assert.Equal(t, "one", askGit(t, first, "branch", "--show-current"))

	for name, test := range map[string]struct {
		session sessions.NewSession
		status  int
		problem string
	}{
		"a branch":            {sessions.NewSession{Name: "OLD", BaseBranch: "main"}, http.StatusConflict, problems.TypeBranchExists},
		"no source branch":    {sessions.NewSession{Name: "x", BaseBranch: "gone"}, http.StatusUnprocessableEntity, problems.TypeBaseBranchMissing},
		"a name of Git's own": {sessions.NewSession{Name: "HEAD", BaseBranch: "main"}, http.StatusUnprocessableEntity, problems.TypeSessionNameUnusable},
	} {
		test.session.ProjectID = project.ID
		requireProblem(t, s.do(t, http.MethodPut, "/api/v1/sessions/s3", test.session, nil), test.status, test.problem)
		assert.Len(t, s.list(t), 2, name)
	}
}

// The agent stops, nothing is lost that was committed, and the conversation goes on.
func TestDeletedWorktreeIsRestored(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	folder := s.addSession(t, newRepository(t))
	w := s.openWindow(t)
	s.sendMessage(t, "say first")
	w.untilStatus("idle")
	commitFile(t, folder, "a.txt", "committed\n", "second")
	writeFile(t, folder, "a.txt", "staged\n")
	runGit(t, folder, "add", "-A")

	require.NoError(t, os.RemoveAll(folder))
	// As a window does that gets the focus. It must not keep the agent running.
	requireProblem(t, s.do(t, http.MethodGet, session+"/branch", nil, nil), http.StatusConflict, problems.TypeWorktreeNotReady)
	w.untilCondition("missing")
	require.Eventually(t, func() bool {
		return decode[sessions.SandboxState](t, s.do(t, http.MethodGet, session+"/sandbox", nil, nil), http.StatusOK).Phase == "stopped"
	}, 10*time.Second, 20*time.Millisecond)
	s.do(t, http.MethodPost, session+"/messages/release", nil, nil)
	s.sendMessage(t, "say second")
	w.until(func(head chat.ChatHead) bool { return head.Hold == "setup_failed" })
	assert.NoDirExists(t, folder, "only a person brings it back")

	restored := decode[sessions.Session](t, s.do(t, http.MethodPost, session+"/worktree/restore", nil, nil), http.StatusOK)
	assert.Equal(t, "ready", restored.Worktree.Condition)
	res := s.do(t, http.MethodPost, session+"/messages/release", nil, nil)
	require.Equal(t, http.StatusAccepted, res.status, string(res.body))
	w.untilStatus("idle")

	assert.Equal(t, "M  a.txt", askGit(t, folder, "status", "--porcelain"))
	// The same conversation. Claude was told, and here it repeats what it was told. The
	// person's own message does not show it.
	texts := w.texts()
	require.Len(t, texts, 4)
	assert.Equal(t, []string{"> say first", "first", "> say second"}, texts[:3])
	assert.Contains(t, texts[3], "The worktree was restored from the branch.")
	s.sendMessage(t, "say third")
	w.until(func(chat.ChatHead) bool { return len(w.texts()) == 6 })
	assert.Equal(t, "third", w.texts()[5], "it is told once")
}

func TestDeletingASessionRemovesOnlyItsWorktree(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	repository := newRepository(t)
	folder := s.addSession(t, repository)
	w := s.openWindow(t)
	w.untilCondition("ready")
	commitFile(t, folder, "a.txt", "mine\n", "second")
	commit := askGit(t, folder, "rev-parse", "HEAD")
	writeFile(t, folder, "b.txt", "not committed")

	problem := requireProblem(t, s.do(t, http.MethodDelete, session, nil, nil), http.StatusConflict, problems.TypeWorktreeHasChanges)
	assert.InDelta(t, 1, problem.Errors[0].Value, 0)
	assert.FileExists(t, filepath.Join(folder, "b.txt"))

	res := s.do(t, http.MethodDelete, session+"?worktree=discard", nil, nil)
	require.Equal(t, http.StatusNoContent, res.status, string(res.body))
	assert.Empty(t, s.list(t))
	require.Eventually(t, func() bool { _, err := os.Stat(folder); return os.IsNotExist(err) }, 10*time.Second, 20*time.Millisecond)
	assert.Equal(t, commit, askGit(t, repository, "rev-parse", "one"))

	// Its branch is left over, so its name cannot be used.
	add := func(name string) response {
		return s.do(t, http.MethodPut, "/api/v1/sessions/s2", sessions.NewSession{ProjectID: s.openProject(t, repository).ID, Name: name, BaseBranch: "main"}, nil)
	}
	require.Eventually(t, func() bool { return strings.Contains(string(add("one").body), "branch-exists") }, 10*time.Second, 20*time.Millisecond)

	// Whatever is in the place of a worktree stays.
	second := decode[sessions.Session](t, add("two"), http.StatusOK)
	require.Eventually(t, func() bool { return s.list(t)[0].Worktree.Condition == "ready" }, 10*time.Second, 20*time.Millisecond)
	require.NoError(t, os.RemoveAll(second.Folder))
	writeFile(t, second.Folder, "mine/notes.txt", "keep")
	runGit(t, second.Folder, "init", "-q")
	require.Equal(t, http.StatusNoContent, s.do(t, http.MethodDelete, "/api/v1/sessions/s2?worktree=discard", nil, nil).status)
	require.Eventually(t, func() bool { return strings.Contains(string(add("two").body), "branch-exists") }, 10*time.Second, 20*time.Millisecond)
	assert.FileExists(t, filepath.Join(second.Folder, "mine/notes.txt"))
}

func TestWorktreeThatWasCutOffIsCreatedAtTheNextStart(t *testing.T) {
	t.Parallel()
	dir, repository := t.TempDir(), newRepository(t)
	commitFile(t, repository, "slow.txt", "x\n", "second")
	started := filepath.Join(filepath.Dir(repository), "started")
	runGit(t, repository, "config", "filter.slow.smudge", "touch '"+started+"'; sleep 60")
	writeFile(t, repository, ".git/info/attributes", "slow.txt filter=slow\n")
	s := startServerIn(t, dir)
	folder := s.addSession(t, repository)
	require.Eventually(t, func() bool { _, err := os.Stat(started); return err == nil }, 10*time.Second, 20*time.Millisecond)
	assert.Equal(t, "creating", s.list(t)[0].Worktree.Condition)
	s.kill(t)
	runGit(t, repository, "config", "--unset", "filter.slow.smudge")

	s = startServerIn(t, dir)

	require.Eventually(t, func() bool { return s.list(t)[0].Worktree.Condition == "ready" }, 20*time.Second, 20*time.Millisecond)
	assert.Empty(t, askGit(t, folder, "status", "--porcelain"))
}

func decodeWorktree(t *testing.T, data string) events.WorktreeChangedPayload {
	t.Helper()
	return decodeEvent[events.WorktreeChangedPayload](t, data)
}
