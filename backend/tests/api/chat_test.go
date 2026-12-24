package api

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/api/v1/chat"
	"github.com/cgund98/minke/backend/api/v1/events"
	"github.com/cgund98/minke/backend/api/v1/problems"
	"github.com/cgund98/minke/backend/api/v1/sessions"
)

const session = "/api/v1/sessions/s1"

// addSession adds the session s1, and returns the folder of its worktree. The same
// project again changes nothing.
func (s *server) addSession(t *testing.T, folder string) string {
	t.Helper()
	opened := s.openProject(t, folder)
	got := decode[sessions.Session](t, s.do(t, http.MethodPut, session, sessions.NewSession{ProjectID: opened.ID, Name: "one", BaseBranch: "main"}, nil), http.StatusOK)
	require.Equal(t, filepath.Join(opened.Folder, ".minke/worktrees/one"), got.Folder)
	return got.Folder
}

func (s *server) sendMessage(t *testing.T, text string) string {
	t.Helper()
	id := uuid.NewString()
	res := s.do(t, http.MethodPut, session+"/messages/"+id, chat.MessageDraft{Text: text}, nil)
	require.Equal(t, http.StatusAccepted, res.status, string(res.body))
	return id
}

// window shows one chat as a window of Minke does: it opens the event stream, gets
// the chat, and applies the changes that follow.
type window struct {
	t        *testing.T
	server   *server
	stream   *bufio.Reader
	rows     map[string]chat.ChatRow
	overview map[string]string // Statuses that sessions have had since, by ID.
	listID   string
	revision uint64
	// condition is that of the worktree, once an event has told it.
	condition string
}

func (s *server) openWindow(t *testing.T) *window {
	t.Helper()
	w := &window{t: t, server: s, stream: s.openEvents(t), overview: map[string]string{}}
	w.load()
	return w
}

func (w *window) load() {
	w.t.Helper()
	page := decode[chat.ChatPage](w.t, w.server.do(w.t, http.MethodGet, session+"/chat", nil, nil), http.StatusOK)
	w.rows, w.listID, w.revision = map[string]chat.ChatRow{}, page.ListID, page.Revision
	for _, row := range page.Rows {
		w.rows[row.Key] = row
	}
}

func decodeEvent[T any](t *testing.T, data string) T {
	t.Helper()
	decoder := json.NewDecoder(strings.NewReader(data))
	decoder.DisallowUnknownFields()
	var envelope events.Envelope[T]
	require.NoError(t, decoder.Decode(&envelope), data)
	return envelope.Data
}

func (w *window) read() {
	w.t.Helper()
	got := readEvent(w.t, w.stream)
	switch got["event"] {
	case "minke.worktree.v1.changed":
		w.condition = decodeWorktree(w.t, got["data"]).Condition
	case "minke.overview.v1.changed":
		for _, row := range decodeEvent[chat.OverviewChangedPayload](w.t, got["data"]).Rows {
			w.overview[row.Session.ID] += row.Session.Status + " "
		}
	case "minke.chat.v1.changed":
		change := decodeEvent[chat.ChatChangedPayload](w.t, got["data"])
		switch {
		case change.SessionID != "s1", change.ListID == w.listID && change.Revision <= w.revision:
			return
		case change.ListID != w.listID, change.PreviousRevision != w.revision:
			w.load()
			return
		}
		w.revision = change.Revision
		for _, row := range change.Rows {
			w.rows[row.Key] = row
		}
		for _, key := range change.Removed {
			delete(w.rows, key)
		}
	}
}

// until reads the stream until the chat is as wanted.
func (w *window) until(wanted func(head chat.ChatHead) bool) {
	w.t.Helper()
	for {
		if head, ok := w.rows["head"]; ok && wanted(*head.Head) {
			return
		}
		w.read()
	}
}

func (w *window) untilStatus(status string) {
	w.t.Helper()
	w.until(func(head chat.ChatHead) bool { return head.Status == status })
}

func (w *window) texts() (texts []string) {
	rows := make([]chat.ChatRow, 0, len(w.rows))
	for _, row := range w.rows {
		at := 0
		for at < len(rows) && rows[at].Order < row.Order {
			at++
		}
		rows = append(rows[:at], append([]chat.ChatRow{row}, rows[at:]...)...)
	}
	for _, row := range rows {
		switch {
		case row.Item == nil:
		case row.Item.Message != nil:
			texts = append(texts, "> "+row.Item.Message.Text)
		case row.Item.Tool != nil && row.Item.Result != nil:
			texts = append(texts, "$ "+row.Item.Tool.Title+": "+row.Item.Result.Output)
		case row.Item.Tool != nil:
			texts = append(texts, "$ "+row.Item.Tool.Title)
		case row.Item.Text != "":
			texts = append(texts, row.Item.Text)
		default:
			texts = append(texts, "("+row.Item.Kind+")")
		}
	}
	return texts
}

func TestChat(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	s.addSession(t, newRepository(t))
	w := s.openWindow(t)
	w.untilStatus("stopped")

	id := s.sendMessage(t, "say Hello there")
	res := s.do(t, http.MethodPut, session+"/messages/"+id, chat.MessageDraft{Text: "say Hello there"}, nil)
	require.Equal(t, http.StatusAccepted, res.status, "again changes nothing")
	w.untilStatus("idle")
	assert.Equal(t, []string{"> say Hello there", "Hello there"}, w.texts())
	overview := decode[chat.Overview](t, s.do(t, http.MethodGet, "/api/v1/overview", nil, nil), http.StatusOK)
	require.Len(t, overview.Rows, 1)
	assert.Equal(t, "idle", overview.Rows[0].Session.Status)

	sandbox := decode[sessions.SandboxState](t, s.do(t, http.MethodGet, session+"/sandbox", nil, nil), http.StatusOK)
	assert.Equal(t, "running", sandbox.Phase)
	assert.False(t, sandbox.Isolated)
	details := decode[sessions.SandboxDetails](t, s.do(t, http.MethodGet, session+"/sandbox/details", nil, nil), http.StatusOK)
	assert.Equal(t, "current", details.Settings)
	assert.NotEmpty(t, details.RuntimeName)
	assert.Empty(t, details.ID, "nobody can look for it")
	assert.Nil(t, details.MemoryUsedMB)
	assert.Empty(t, details.Ports)

	found := decode[chat.SearchResults](t, s.do(t, http.MethodGet, "/api/v1/search?q=THERE", nil, nil), http.StatusOK)
	require.Len(t, found.Matches, 2)
	row := decode[chat.ChatRow](t, s.do(t, http.MethodGet, session+"/chat/"+found.Matches[0].Key, nil, nil), http.StatusOK)
	assert.Equal(t, "Hello there", row.Item.Text)

	res = s.do(t, http.MethodDelete, session, nil, nil)
	require.Equal(t, http.StatusNoContent, res.status, string(res.body))
	assert.Equal(t, http.StatusNotFound, s.do(t, http.MethodGet, session+"/sandbox", nil, nil).status)
	assert.Equal(t, http.StatusNotFound, s.do(t, http.MethodGet, session+"/chat", nil, nil).status)
	assert.Empty(t, decode[sessions.SessionList](t, s.do(t, http.MethodGet, "/api/v1/sessions", nil, nil), http.StatusOK).Sessions)
	assert.NotContains(t, s.log(t), "Hello there", "the log holds no conversations")
}

func TestCallsOfASubagent(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	s.addSession(t, newRepository(t))
	w := s.openWindow(t)
	w.untilStatus("stopped")
	calls := func(query string) []chat.CallPlace {
		return decode[chat.FoundCalls](t, s.do(t, http.MethodGet, session+"/calls?text="+query, nil, nil), http.StatusOK).Calls
	}
	assert.Empty(t, calls("needle"), "there is no conversation yet")
	s.sendMessage(t, "delegate")
	w.untilStatus("idle")

	row := decode[chat.ChatRow](t, s.do(t, http.MethodGet, session+"/chat/agent-call", nil, nil), http.StatusOK)
	assert.JSONEq(t, `{"description":"Look","prompt":"Look around"}`, row.Item.Tool.Input)
	assert.NotNil(t, row.Item.EndedAt)
	assert.Empty(t, w.rows["agent-call"].Item.Tool.Input, "rows of the chat stay small")

	inner := decode[chat.SubagentCalls](t, s.do(t, http.MethodGet, session+"/chat/agent-call/calls", nil, nil), http.StatusOK)
	require.Len(t, inner.Rows, 1)
	assert.Equal(t, "ls", inner.Rows[0].Item.Tool.Title)
	assert.True(t, inner.Rows[0].Item.Result.OutputTruncated)
	assert.Equal(t, "Only a needle", inner.Said)
	row = decode[chat.ChatRow](t, s.do(t, http.MethodGet, session+"/chat/inner-call?inside=agent-call", nil, nil), http.StatusOK)
	assert.Contains(t, row.Item.Result.Output, "needle")
	assert.Equal(t, []chat.CallPlace{{Key: "inner-call", Inside: "agent-call"}}, calls("NEEDLE"))
}

// A window hears of every session on its one connection.
func TestOneStreamTellsOfAllSessions(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	s.addSession(t, newRepository(t))
	res := s.do(t, http.MethodPut, "/api/v1/sessions/other", sessions.NewSession{ProjectID: s.openProject(t, newRepository(t)).ID, Name: "one", BaseBranch: "main"}, nil)
	require.Equal(t, http.StatusOK, res.status)
	w := s.openWindow(t)

	res = s.do(t, http.MethodPut, "/api/v1/sessions/other/messages/"+uuid.NewString(), chat.MessageDraft{Text: "ask"}, nil)
	require.Equal(t, http.StatusAccepted, res.status)
	for !strings.HasSuffix(w.overview["other"], "working needs_you ") {
		w.read()
	}
	assert.Empty(t, w.texts(), "the open chat is another one")
}

func TestApproval(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	s.addSession(t, newRepository(t))
	w := s.openWindow(t)

	s.sendMessage(t, "ask")
	w.untilStatus("needs_you")
	request := w.rows["head"].Head.Requests[0]
	assert.Equal(t, "make", request.Tool.Title)
	assert.Contains(t, w.rows, request.ToolKey)

	path := session + "/requests/" + request.ID + "/answer"
	res := s.do(t, http.MethodPut, path, chat.RequestAnswer{Decision: "allow_session"}, nil)
	require.Equal(t, http.StatusNoContent, res.status, string(res.body))
	res = s.do(t, http.MethodPut, path, chat.RequestAnswer{Decision: "deny"}, nil)
	// The turn may have ended meanwhile, and its requests with it.
	assert.Contains(t, []int{http.StatusConflict, http.StatusGone}, res.status)
	if res.status == http.StatusConflict {
		problem := requireProblem(t, res, http.StatusConflict, problems.TypeRequestAlreadyAnswered)
		assert.Equal(t, "allow_session", problem.Errors[0].Value, "it says which answer counted")
	}
	w.untilStatus("idle")
	assert.Equal(t, []string{"> ask", "$ make: ran", "Done"}, w.texts())

	// The same call again is not asked about.
	s.sendMessage(t, "ask")
	for len(w.texts()) < 6 {
		assert.Empty(t, w.rows["head"].Head.Requests)
		w.read()
	}
	assert.Equal(t, "$ make: ran", w.texts()[4])
}

func TestStopATurn(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	s.addSession(t, newRepository(t))
	w := s.openWindow(t)
	pids := s.hang(t, w)

	require.Equal(t, http.StatusAccepted, s.do(t, http.MethodPost, session+"/turn/stop", nil, nil).status)
	w.untilStatus("idle")
	assert.Equal(t, "stopped", w.rows["head"].Head.Hold)

	state := decode[sessions.SandboxState](t, s.do(t, http.MethodPost, session+"/sandbox/stop", nil, nil), http.StatusOK)
	assert.Equal(t, "stopped", state.Phase)
	assertGone(t, pids)
	w.untilStatus("stopped")
}

// hang sends a message whose turn does not end, and returns the IDs of the CLI's
// process and of the program that it started.
func (s *server) hang(t *testing.T, w *window) []int {
	t.Helper()
	return s.work(t, w, "hang")
}

func (s *server) work(t *testing.T, w *window, word string) []int {
	t.Helper()
	path := filepath.Join(t.TempDir(), "pids")
	s.sendMessage(t, word+" "+path)
	var raw []byte
	require.Eventually(t, func() bool {
		raw, _ = os.ReadFile(path)
		return len(raw) > 0
	}, 10*time.Second, 10*time.Millisecond)
	w.untilStatus("working")
	var pids []int
	for _, field := range strings.Fields(string(raw)) {
		pid, err := strconv.Atoi(field)
		require.NoError(t, err)
		pids = append(pids, pid)
	}
	return pids
}

func assertGone(t *testing.T, pids []int) {
	t.Helper()
	for _, pid := range pids {
		assert.ErrorIs(t, syscall.Kill(pid, 0), syscall.ESRCH, "process %d still runs", pid)
	}
}

func TestStopsItsAgents(t *testing.T) {
	t.Parallel()
	appPath, folder := t.TempDir(), newRepository(t)
	s := startServerIn(t, appPath)
	s.addSession(t, folder)
	pids := s.hang(t, s.openWindow(t))

	s.send(t, `{"event":"shutdown"}`)
	s.waitForCleanExit(t)
	assertGone(t, pids)

	s = startServerIn(t, appPath)
	w := s.openWindow(t)
	w.until(func(head chat.ChatHead) bool { return head.CanContinue || head.Hold == "minke_quit" })
	assert.Equal(t, "stopped", w.rows["head"].Head.Status, "no agent starts unasked")
}

// The interruption is still waited for when the shutdown comes.
func TestStopsAnAgentThatDoesNotListen(t *testing.T) {
	t.Parallel()
	appPath := t.TempDir()
	s := startServerIn(t, appPath)
	s.addSession(t, newRepository(t))
	pids := s.work(t, s.openWindow(t), "deaf")
	require.Equal(t, http.StatusAccepted, s.do(t, http.MethodPost, session+"/turn/stop", nil, nil).status)
	require.Eventually(t, func() bool { return strings.Contains(s.log(t), "interrupt_turn") }, 5*time.Second, 5*time.Millisecond)

	s.send(t, `{"event":"shutdown"}`)
	s.waitForCleanExit(t)
	assertGone(t, pids)
	assert.NotContains(t, s.log(t), "could not stop a sandbox")

	s = startServerIn(t, appPath)
	state := decode[sessions.SandboxState](t, s.do(t, http.MethodGet, session+"/sandbox", nil, nil), http.StatusOK)
	assert.Equal(t, "stopped", state.Phase)
}

// After kill -9 nothing of the old server runs that could clean up.
func TestRecoversAfterACrash(t *testing.T) {
	t.Parallel()
	appPath, folder := t.TempDir(), newRepository(t)
	s := startServerIn(t, appPath)
	s.addSession(t, folder)
	pids := s.hang(t, s.openWindow(t))
	s.kill(t)

	s = startServerIn(t, appPath)
	w := s.openWindow(t)
	w.until(func(head chat.ChatHead) bool { return head.CanContinue })
	assertGone(t, pids)
	head := w.rows["head"].Head
	// The message counts as waiting until the server has read the transcript. The
	// crash may come before or after that.
	assert.Contains(t, []string{"minke_quit", "turn_failed"}, head.Hold)
	assert.Equal(t, "crashed", head.Problem.Kind)

	require.Equal(t, http.StatusAccepted, s.do(t, http.MethodPost, session+"/turn/continue", nil, nil).status)
	w.untilStatus("idle")
	assert.Contains(t, w.texts(), "(continued)")
}

// The agent of the new server continues the transcript of the old one.
func TestKeepsTheConversationAfterARestart(t *testing.T) {
	t.Parallel()
	appPath := t.TempDir()
	s := startServerIn(t, appPath)
	s.addSession(t, newRepository(t))
	w := s.openWindow(t)
	assert.Nil(t, w.rows["head"].Head.ContextUsage)
	s.sendMessage(t, "say before")
	w.until(func(head chat.ChatHead) bool { return head.Status == "idle" && head.ContextUsage != nil })
	usage := &chat.ContextUsage{Limit: 200_000, Parts: []chat.ContextUsagePart{
		{Name: "Messages", Tokens: 94_000}, {Name: "Tools"}, {Name: "System prompt", Tokens: 4_000}, {Name: "Memory files"},
	}}
	assert.Equal(t, usage, w.rows["head"].Head.ContextUsage)
	s.send(t, `{"event":"shutdown"}`)
	s.waitForCleanExit(t)

	s = startServerIn(t, appPath)
	w = s.openWindow(t)
	assert.Equal(t, usage, w.rows["head"].Head.ContextUsage, "it is known before an agent runs")
	s.sendMessage(t, "say after")
	w.untilStatus("idle")
	want := []string{"> say before", "before", "> say after", "after"}
	assert.Equal(t, want, w.texts())
	assert.Equal(t, want, s.openWindow(t).texts(), "a new window reads it again")
}

func TestTheCLICrashesInATurn(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	s.addSession(t, newRepository(t))
	w := s.openWindow(t)

	s.sendMessage(t, "crash")
	w.until(func(head chat.ChatHead) bool { return head.Problem != nil || head.Status == "idle" })
	head := w.rows["head"].Head
	require.NotNil(t, head.Problem)
	assert.Equal(t, "crashed", head.Problem.Kind)
	assert.Contains(t, head.Problem.Output, "EIO: i/o error")
	assert.Equal(t, "turn_failed", head.Hold)

	w.until(func(head chat.ChatHead) bool { return head.CanContinue })
	require.Equal(t, http.StatusAccepted, s.do(t, http.MethodPost, session+"/turn/continue", nil, nil).status)
	w.untilStatus("idle")
	assert.Equal(t, []string{"> crash", "(continued)"}, w.texts())
}

func TestOnlyOneServerPerDatabase(t *testing.T) {
	t.Parallel()
	appPath := t.TempDir()
	startServerIn(t, appPath)

	cmd := exec.Command(binary, "--app-path", appPath)
	cmd.Stdin = strings.NewReader(`{"token":"` + token + `"}` + "\n")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	require.Error(t, cmd.Run())
	assert.Contains(t, stderr.String(), "another Minke")
}

func TestRefusesWhatCannotWork(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	folder := newRepository(t)
	s.addSession(t, folder)
	s.addSession(t, folder)
	project, other := s.openProject(t, folder).ID, s.openProject(t, newRepository(t)).ID

	message := session + "/messages/" + uuid.NewString()
	for _, test := range []struct {
		name, method, path string
		body               any
		status             int
		problem            string
	}{
		{"another project", http.MethodPut, session, sessions.NewSession{ProjectID: other, Name: "one", BaseBranch: "main"}, http.StatusConflict, problems.TypeSessionProjectDiffers},
		{"an unknown project", http.MethodPut, "/api/v1/sessions/s2", sessions.NewSession{ProjectID: "x", Name: "two", BaseBranch: "main"}, http.StatusNotFound, problems.TypeProjectNotFound},
		{"a name that is taken", http.MethodPut, "/api/v1/sessions/s2", sessions.NewSession{ProjectID: project, Name: "ONE", BaseBranch: "main"}, http.StatusConflict, problems.TypeSessionNameTaken},
		{"a name with a slash", http.MethodPut, "/api/v1/sessions/s2", sessions.NewSession{ProjectID: project, Name: "a/b", BaseBranch: "main"}, http.StatusUnprocessableEntity, problems.TypeSessionNameUnusable},
		{"an empty name", http.MethodPatch, session, sessions.SessionChanges{Name: new("")}, http.StatusUnprocessableEntity, problems.TypeSessionNameUnusable},
		{"changes to no session", http.MethodPatch, "/api/v1/sessions/s2", sessions.SessionChanges{Archived: new(true)}, http.StatusNotFound, problems.TypeSessionNotFound},
		{"a strange ID", http.MethodPut, "/api/v1/sessions/a.b", sessions.NewSession{ProjectID: project, Name: "two", BaseBranch: "main"}, http.StatusUnprocessableEntity, ""},
		{"no session", http.MethodPut, "/api/v1/sessions/s2/messages/" + uuid.NewString(), chat.MessageDraft{Text: "x"}, http.StatusNotFound, problems.TypeSessionNotFound},
		{"an empty message", http.MethodPut, message, chat.MessageDraft{Text: " "}, http.StatusUnprocessableEntity, ""},
		{"a message ID of another kind", http.MethodPut, session + "/messages/1", chat.MessageDraft{Text: "x"}, http.StatusUnprocessableEntity, ""},
		{"a huge message", http.MethodPut, message, chat.MessageDraft{Text: strings.Repeat("x", 1<<20)}, http.StatusRequestEntityTooLarge, problems.TypeMessageTooLarge},
		{"a message that does not wait", http.MethodDelete, message, nil, http.StatusConflict, problems.TypeMessageNotWaiting},
		{"a request that is gone", http.MethodPut, session + "/requests/x/answer", chat.RequestAnswer{Decision: "deny"}, http.StatusGone, problems.TypeRequestGone},
		{"an unknown row", http.MethodGet, session + "/chat/x", nil, http.StatusNotFound, problems.TypeRowNotFound},
		{"an unknown call of a subagent", http.MethodGet, session + "/chat/x?inside=y", nil, http.StatusNotFound, problems.TypeRowNotFound},
		{"calls with no text", http.MethodGet, session + "/calls?text=", nil, http.StatusUnprocessableEntity, ""},
		{"calls of no session", http.MethodGet, "/api/v1/sessions/s2/calls?text=x", nil, http.StatusNotFound, problems.TypeSessionNotFound},
		{"a cursor of another kind", http.MethodGet, session + "/chat?before=x", nil, http.StatusUnprocessableEntity, ""},
		{"an unknown issue", http.MethodPost, "/api/v1/issues/x/retry", nil, http.StatusNotFound, problems.TypeIssueNotFound},
		{"an unknown command", http.MethodPost, session + "/sandbox/delete", nil, http.StatusUnprocessableEntity, ""},
	} {
		res := s.do(t, test.method, test.path, test.body, nil)
		require.Equal(t, test.status, res.status, "%s: %s", test.name, res.body)
		requireProblem(t, res, test.status, test.problem)
	}
	assert.Equal(t, http.StatusNoContent, s.do(t, http.MethodPatch, session+"/agent", chat.AgentChoice{Model: new("opus")}, nil).status)

	// They are there before any agent has run.
	models := decode[chat.Models](t, s.do(t, http.MethodGet, "/api/v1/models", nil, nil), http.StatusOK).Models
	assert.Equal(t, chat.ChatModel{Name: "Default model", Efforts: models[0].Efforts}, models[0])
	assert.Equal(t, "claude-opus-5-6", models[1].ID)
	assert.False(t, models[1].Older)
	assert.True(t, models[len(models)-1].Older)
}
