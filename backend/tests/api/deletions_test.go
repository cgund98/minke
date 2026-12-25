package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/api/v1/branches"
	"github.com/cgund98/minke/backend/api/v1/chat"
	"github.com/cgund98/minke/backend/api/v1/events"
	"github.com/cgund98/minke/backend/api/v1/problems"
	"github.com/cgund98/minke/backend/api/v1/sessions"
)

// startDeletion deletes the session s1, which has to be accepted.
func (s *server) startDeletion(t *testing.T, removal string) {
	t.Helper()
	res := s.do(t, http.MethodDelete, session+"?worktree="+removal, nil, nil)
	require.Equal(t, http.StatusAccepted, res.status, string(res.body))
	assert.Empty(t, res.body)
}

func (s *server) untilGone(t *testing.T) {
	t.Helper()
	require.Eventually(t, func() bool { return len(s.list(t)) == 0 }, 10*time.Second, 20*time.Millisecond)
}

// untilNeedsYou waits until a person has to decide about the deletion of s1.
func (s *server) untilNeedsYou(t *testing.T) sessions.Deletion {
	t.Helper()
	var found sessions.Deletion
	require.Eventually(t, func() bool {
		all := s.list(t)
		if len(all) == 1 && all[0].Deletion != nil {
			found = *all[0].Deletion
		}
		return found.State == "needs_you"
	}, 10*time.Second, 20*time.Millisecond)
	require.NotNil(t, found.Problem)
	return found
}

func TestDeletionIsToldByEvents(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	folder := s.addSession(t, newRepository(t))
	s.openWindow(t).untilCondition("ready")
	stream := s.openEvents(t)

	s.startDeletion(t, "remove")

	for {
		event := readEvent(t, stream)
		if event["event"] == "minke.deletion.v1.changed" {
			changed := decodeEvent[events.DeletionChangedPayload](t, event["data"])
			assert.Equal(t, &sessions.Deletion{State: "working"}, changed.Deletion)
		}
		if event["event"] == "minke.overview.v1.changed" && len(decodeEvent[chat.OverviewChangedPayload](t, event["data"]).Removed) > 0 {
			break
		}
	}
	assert.Empty(t, s.list(t), "whoever is told by the overview finds it gone")
	assert.NoDirExists(t, folder)
	requireProblem(t, s.do(t, http.MethodDelete, session, nil, nil), http.StatusNotFound, problems.TypeSessionNotFound)
}

func TestDeletionWithoutItsRepository(t *testing.T) {
	t.Parallel()
	dir, repository := t.TempDir(), newRepository(t)
	s := startServerIn(t, dir)
	folder := s.addSession(t, repository)
	s.openWindow(t).untilCondition("ready")
	require.NoError(t, os.Rename(repository, repository+"-away"))

	s.startDeletion(t, "remove")
	want := sessions.Deletion{State: "needs_you", Problem: &sessions.DeletionProblem{
		Kind: "project_missing", Message: "The repository is not at its place.", Folder: folder,
	}}
	assert.Equal(t, want, s.untilNeedsYou(t))

	// Nothing else can be done with it.
	archived := true
	for name, res := range map[string]response{
		"archive": s.do(t, http.MethodPatch, session, sessions.SessionChanges{Archived: &archived}, nil),
		"message": s.do(t, http.MethodPut, session+"/messages/"+uuid.NewString(), chat.MessageDraft{Text: "say hi"}, nil),
		"sandbox": s.do(t, http.MethodPost, session+"/sandbox/start", nil, nil),
		"attach":  s.attach(t, session, uuid.NewString(), "x", strings.NewReader("")),
		"step":    s.do(t, http.MethodPost, session+"/branch/steps", branches.BranchSteps{Expected: branches.ExpectedBranch{Head: strings.Repeat("0", 40)}}, nil),
		"restore": s.do(t, http.MethodPost, session+"/worktree/restore", nil, nil),
	} {
		t.Log(name)
		requireProblem(t, res, http.StatusConflict, problems.TypeSessionDeleting)
	}
	requireProblem(t, s.do(t, http.MethodPost, session+"/deletion/cancel", nil, nil), http.StatusConflict, problems.TypeDeletionNotCancelable)

	// The next Minke finds the same.
	s.kill(t)
	s = startServerIn(t, dir)
	assert.Equal(t, want, s.untilNeedsYou(t))
	overview := decode[chat.Overview](t, s.do(t, http.MethodGet, "/api/v1/overview", nil, nil), http.StatusOK)
	assert.Len(t, overview.Rows, 1, "the overview has the sessions of the list")

	require.NoError(t, os.Rename(repository+"-away", repository))
	s.startDeletion(t, "remove")
	s.untilGone(t)
	assert.NoDirExists(t, folder)
	overview = decode[chat.Overview](t, s.do(t, http.MethodGet, "/api/v1/overview", nil, nil), http.StatusOK)
	assert.Empty(t, overview.Rows)
	left, err := os.ReadDir(filepath.Dir(folder))
	require.NoError(t, err)
	assert.Empty(t, left)
}

// What is written while everything is being stopped was not known when the person was asked.
func TestDeletionAsksAboutALateChange(t *testing.T) {
	t.Parallel()
	s, folder := startTerminalServer(t)
	begin := func(id string) {
		s.control(t, "start")
		tab := s.openTab(t, id)
		// A program, because not every shell runs a trap while it waits for a command.
		tab.types("sh -c 'trap \"echo late > late.txt; exit\" HUP TERM; echo tra\"\"pped; while :; do sleep 0.1; done'\r")
		tab.reads("(trapped)")
		s.startDeletion(t, "remove")
		found := s.untilNeedsYou(t)
		assert.True(t, found.CanCancel)
		assert.Equal(t, "changes", found.Problem.Kind)
		assert.Equal(t, folder, found.Problem.Folder)
		assert.Equal(t, 1, found.Problem.Files)
	}
	begin("t1")

	res := s.do(t, http.MethodPost, session+"/deletion/cancel", nil, nil)
	require.Equal(t, http.StatusNoContent, res.status, string(res.body))
	assert.Nil(t, s.list(t)[0].Deletion)
	assert.Equal(t, "late\n", readFile(t, folder, "late.txt"))
	require.NoError(t, os.Remove(filepath.Join(folder, "late.txt")))
	w := s.openWindow(t)
	s.sendMessage(t, "say again")
	require.Equal(t, http.StatusAccepted, s.do(t, http.MethodPost, session+"/messages/release", nil, nil).status)
	w.untilStatus("idle")

	begin("t2")
	s.startDeletion(t, "discard")
	s.untilGone(t)
	assert.NoDirExists(t, folder)
}

func TestDeletionGoesOnAfterACrash(t *testing.T) {
	t.Parallel()
	dir, repository := t.TempDir(), newRepository(t)
	s := startServerIn(t, dir)
	folder := s.addSession(t, repository)
	s.openWindow(t).untilCondition("ready")
	for i := range 3000 { // So that there is something to cut off.
		writeFile(t, folder, filepath.Join("many", strings.Repeat("d", i%50+1), uuid.NewString()), "x")
	}

	s.startDeletion(t, "discard")
	s.kill(t)
	s = startServerIn(t, dir)

	s.untilGone(t)
	left, err := os.ReadDir(filepath.Dir(folder))
	require.NoError(t, err)
	assert.Empty(t, left)
	assert.NotContains(t, askGit(t, repository, "worktree", "list"), folder)
	assert.NotEmpty(t, askGit(t, repository, "rev-parse", "one"), "the branch stays")
}
