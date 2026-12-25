package api

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/api/v1/chat"
	"github.com/cgund98/minke/backend/api/v1/files"
	"github.com/cgund98/minke/backend/api/v1/problems"
	"github.com/cgund98/minke/backend/api/v1/sessions"
)

// usedRepository is a repository that somebody works in: with changes that are staged, not
// staged, and new, and an origin that looks like GitHub.
func usedRepository(t *testing.T) string {
	t.Helper()
	folder := newRepository(t)
	commitFile(t, folder, "a.txt", "committed\n", "second")
	commitFile(t, folder, ".gitignore", "*.log\n", "third")
	runGit(t, folder, "remote", "add", "origin", "https://github.com/acme/app.git")
	writeFile(t, folder, "staged.txt", "staged\n")
	runGit(t, folder, "add", "-A")
	writeFile(t, folder, "a.txt", "not staged\n")
	writeFile(t, folder, "docs/new.txt", "new\n")
	return folder
}

// everything returns all files of a folder, also those of Git, with their content.
func everything(t *testing.T, folder string) map[string]string {
	t.Helper()
	found := map[string]string{}
	require.NoError(t, filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			found[path] = "a folder"
			return nil
		}
		content, err := os.ReadFile(path) //nolint:gosec // The test's own.
		found[path] = string(content)
		return err
	}))
	return found
}

// addToProject adds the session s1, which works in the project's folder.
func (s *server) addToProject(t *testing.T, folder string) sessions.Session {
	t.Helper()
	wanted := sessions.NewSession{ProjectID: s.openProject(t, folder).ID, Name: "Tidy up: a/b?", Location: "project"}
	return decode[sessions.Session](t, s.do(t, http.MethodPut, session, wanted, nil), http.StatusOK)
}

func TestASessionInTheProjectFolder(t *testing.T) {
	t.Parallel()
	dir, repository := t.TempDir(), usedRepository(t)
	before := everything(t, repository)
	unchanged := func(when string) {
		t.Helper()
		assert.Equal(t, before, everything(t, repository), when)
	}
	s := startServerIn(t, dir)
	added := s.addToProject(t, repository)
	assert.Equal(t, repository, added.Folder)
	assert.Equal(t, "project", added.Location)
	assert.Equal(t, "host", added.Runtime)
	assert.Empty(t, added.Branch+added.BaseBranch)
	assert.Equal(t, "ready", added.Worktree.Condition)
	unchanged("created")

	w := s.openWindow(t)
	s.sendMessage(t, "ask")
	w.untilStatus("needs_you")
	res := s.do(t, http.MethodPut, session+"/requests/"+w.rows["head"].Head.Requests[0].ID+"/answer", chat.RequestAnswer{Decision: "allow_once"}, nil)
	require.Equal(t, http.StatusNoContent, res.status, string(res.body))
	w.untilStatus("idle")
	s.sendMessage(t, "sh pwd")
	w.until(func(chat.ChatHead) bool { return len(w.texts()) == 5 })
	assert.Equal(t, repository, w.texts()[4])
	unchanged("after two turns")

	folder := decode[files.FolderContent](t, s.do(t, http.MethodGet, session+"/files?path=", nil, nil), http.StatusOK)
	assert.NotEmpty(t, folder.Entries)
	assert.Equal(t, "not staged\n", decode[files.FileContent](t, s.file(t, "a.txt", ""), http.StatusOK).Text)
	unchanged("read")

	s.kill(t)
	s = startServerIn(t, dir)
	listed := s.list(t)
	require.Len(t, listed, 1)
	assert.Equal(t, added.Folder, listed[0].Folder)
	assert.Equal(t, "project", listed[0].Location)
	w = s.openWindow(t)
	s.do(t, http.MethodPost, session+"/messages/release", nil, nil)
	s.sendMessage(t, "say again")
	w.until(func(chat.ChatHead) bool { return len(w.texts()) > 0 && w.texts()[len(w.texts())-1] == "again" })
	unchanged("started again")
	assert.NotContains(t, s.log(t), "level=ERROR")
}

// The most important test here: the files are the user's.
func TestDeletingASessionLeavesTheProjectFolder(t *testing.T) {
	t.Parallel()
	for _, query := range []string{"", "?worktree=remove", "?worktree=discard", "?worktree=keep"} {
		t.Run(query, func(t *testing.T) {
			t.Parallel()
			s := startServer(t)
			repository := usedRepository(t)
			before := everything(t, repository)
			s.addToProject(t, repository)
			w := s.openWindow(t)
			s.sendMessage(t, "say hello")
			w.untilStatus("idle")

			res := s.do(t, http.MethodDelete, session+query, nil, nil)
			require.Equal(t, http.StatusAccepted, res.status, string(res.body))
			s.untilGone(t)
			again := sessions.NewSession{ProjectID: s.openProject(t, repository).ID, Name: "Tidy up: a/b?", Location: "project"}
			res = s.do(t, http.MethodPut, "/api/v1/sessions/s2", again, nil)
			require.Equal(t, http.StatusOK, res.status, "its name is free: "+string(res.body))
			assert.Equal(t, before, everything(t, repository))
		})
	}
}

// Nothing of the folder is deleted, so nothing has to wait for it.
func TestDeletingASessionWithoutItsProjectFolder(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	repository := usedRepository(t)
	s.addToProject(t, repository)
	require.NoError(t, os.Rename(repository, repository+"-away"))
	s.startDeletion(t, "remove")
	s.untilGone(t)
	assert.NoDirExists(t, repository)
	assert.DirExists(t, repository+"-away")
}

func TestOnlyTheHostWorksInTheProjectFolder(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	repository := newRepository(t)
	project := s.openProject(t, repository)
	for _, runtime := range []string{"docker", "microvm"} {
		wanted := sessions.NewSession{ProjectID: project.ID, Name: "one", Location: "project", Runtime: runtime}
		requireProblem(t, s.do(t, http.MethodPut, session, wanted, nil), http.StatusUnprocessableEntity, problems.TypeRuntimeNeedsWorktree)
	}
	assert.Empty(t, s.list(t))
	noBase := sessions.NewSession{ProjectID: project.ID, Name: "one"}
	requireProblem(t, s.do(t, http.MethodPut, session, noBase, nil), http.StatusUnprocessableEntity, problems.TypeBaseBranchMissing)

	s.addToProject(t, repository)
	w := s.openWindow(t)
	pids := s.hang(t, w)
	for _, runtime := range []string{"docker", "microvm"} {
		res := s.do(t, http.MethodPut, session+"/sandbox/runtime", fields{"runtime": runtime}, nil)
		requireProblem(t, res, http.StatusUnprocessableEntity, problems.TypeRuntimeNeedsWorktree)
	}
	requireProblem(t, s.do(t, http.MethodPost, session+"/worktree/restore", nil, nil), http.StatusConflict, problems.TypeSessionHasNoWorktree)
	state := decode[sessions.SandboxState](t, s.do(t, http.MethodGet, session+"/sandbox", nil, nil), http.StatusOK)
	assert.Equal(t, "running", state.Phase, "nothing was stopped")
	require.Equal(t, http.StatusAccepted, s.do(t, http.MethodPost, session+"/turn/stop", nil, nil).status)
	w.untilStatus("idle")
	s.do(t, http.MethodPost, session+"/sandbox/stop", nil, nil)
	assertGone(t, pids)
}

// gitRoutes returns all routes about branches and code reviews, by operation ID. They come
// from the description of the API, so that a new one cannot be forgotten.
func gitRoutes(t *testing.T) map[string][2]string {
	t.Helper()
	content, err := os.ReadFile("../../../openapi/openapi.json")
	require.NoError(t, err)
	var description struct {
		Paths map[string]map[string]json.RawMessage
	}
	require.NoError(t, json.Unmarshal(content, &description))
	routes := map[string][2]string{}
	for path, methods := range description.Paths {
		for method, raw := range methods {
			var operation struct {
				OperationID string
				Tags        []string
			}
			if json.Unmarshal(raw, &operation) != nil {
				continue // Not an operation, such as its parameters.
			}
			for _, tag := range operation.Tags {
				if tag == "Branches" || tag == "Code reviews" {
					routes[operation.OperationID] = [2]string{strings.ToUpper(method), strings.Replace(path, "{sessionId}", "s1", 1)}
				}
			}
		}
	}
	return routes
}

// gitBodies are requests that fit the schema of each route. The code review has no title, which is
// refused too, but only after a missing worktree.
func gitBodies() map[string]any {
	commit := strings.Repeat("a", 40)
	expected := fields{"head": commit}
	return map[string]any{
		"get-branch": nil, "get-changes": nil, "get-code-review": nil, "retarget-code-review": nil,
		"do-branch-steps":      fields{"shape": "commit", "message": fields{"subject": "x", "body": ""}, "push": "force", "expected": expected},
		"undo-branch-step":     expected,
		"bring-in-commits":     expected,
		"edit-commit":          fields{"action": "drop", "commit": commit, "expected": expected},
		"rebase-branch":        fields{"expected": expected},
		"continue-rebase":      expected,
		"cancel-rebase":        expected,
		"write-commit-message": fields{"shape": "commit"},
		"create-code-review":   fields{"title": "", "body": "", "draft": true, "expected": expected},
		"send-feedback":        fields{"messageId": uuid.NewString(), "itemIds": []string{"x"}},
	}
}

func TestNoGitRequestWithoutAWorktree(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := startServerIn(t, dir)
	repository := usedRepository(t)
	s.addToProject(t, repository)
	before, start := everything(t, repository), len(s.log(t))
	routes, bodies := gitRoutes(t), gitBodies()
	require.GreaterOrEqual(t, len(routes), 14)

	refuse := func(when string) {
		for id, route := range routes {
			body, known := bodies[id]
			require.True(t, known, "%s is new: add a request that it would accept", id)
			res := s.do(t, route[0], route[1], body, nil)
			problem := requireProblem(t, res, http.StatusConflict, problems.TypeSessionHasNoWorktree)
			assert.Contains(t, problem.Detail, "project folder", "%s, %s", id, when)
		}
		for _, more := range []string{"/branch?opened=true", "/code-review?ask=true"} {
			requireProblem(t, s.do(t, http.MethodGet, session+more, nil, nil), http.StatusConflict, problems.TypeSessionHasNoWorktree)
		}
	}
	refuse("at rest")
	// Waiting for the agent would not help, so nothing else is said.
	w := s.openWindow(t)
	s.hang(t, w)
	refuse("while the agent works")
	requireProblem(t, s.do(t, http.MethodGet, "/api/v1/sessions/none/branch", nil, nil), http.StatusNotFound, problems.TypeSessionNotFound)
	require.Equal(t, http.StatusAccepted, s.do(t, http.MethodPost, session+"/turn/stop", nil, nil).status)
	w.untilStatus("idle")

	assert.Equal(t, before, everything(t, repository))
	assert.NoFileExists(t, filepath.Join(dir, "host.json"), "gh changed nothing")
	log := s.log(t)[start:]
	assert.NotContains(t, log, "level=ERROR")
	assert.NotContains(t, log, "level=WARN")
}

// What counts is the worktree, and not where the agent runs.
func TestAHostSessionInAWorktreeKeepsItsGitRequests(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	s.addSession(t, newRepository(t))
	s.openWindow(t).untilCondition("ready")
	listed := s.list(t)[0]
	assert.Equal(t, "host", listed.Runtime)
	assert.Equal(t, "worktree", listed.Location)
	bodies := gitBodies()
	for id, route := range gitRoutes(t) {
		res := s.do(t, route[0], route[1], bodies[id], nil)
		if route[0] == http.MethodGet || id == "retarget-code-review" {
			assert.Equal(t, http.StatusOK, res.status, id)
			continue
		}
		// What they ask for does not fit this branch, which was looked at to know that.
		problem := decode[huma.ErrorModel](t, res, http.StatusConflict)
		assert.Contains(t, []string{problems.TypeBranchChanged, problems.TypeBranchStepImpossible, problems.TypeCodeReviewChanged}, problem.Type, id)
	}
}

// In the Trash, or moved, it would go on where nobody looks.
func TestAProjectFolderThatIsGoneStopsItsAgent(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	repository := newRepository(t)
	s.addToProject(t, repository)
	w := s.openWindow(t)
	pids := s.hang(t, w)

	away := repository + "-away"
	require.NoError(t, os.Rename(repository, away))
	w.untilCondition("project_missing")
	require.Eventually(t, func() bool {
		return decode[sessions.SandboxState](t, s.do(t, http.MethodGet, session+"/sandbox", nil, nil), http.StatusOK).Phase == "stopped"
	}, 10*time.Second, 20*time.Millisecond)
	assertGone(t, pids)
	s.do(t, http.MethodPost, session+"/messages/release", nil, nil)
	s.sendMessage(t, "say hello")
	w.until(func(head chat.ChatHead) bool { return head.Hold == "setup_failed" })
	assert.NoDirExists(t, repository, "nobody makes it again")

	require.NoError(t, os.Rename(away, repository))
	require.Eventually(t, func() bool { return s.list(t)[0].Worktree.Condition == "ready" }, 10*time.Second, 20*time.Millisecond)
	w = s.openWindow(t) // A test reads one for ten seconds.
	require.Equal(t, http.StatusAccepted, s.do(t, http.MethodPost, session+"/messages/release", nil, nil).status)
	w.until(func(chat.ChatHead) bool { return len(w.texts()) > 0 && w.texts()[len(w.texts())-1] == "hello" })
}
