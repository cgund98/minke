package claude

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/agent"
)

const testConversation = "11111111-2222-3333-4444-555555555555"

// transcript writes a file as the CLI does. Each line follows the one before,
// unless parent says otherwise.
type transcript struct {
	t        *testing.T
	projects string
	path     string
	last     string
}

func newTranscript(t *testing.T) *transcript {
	t.Helper()
	projects := t.TempDir()
	folder := filepath.Join(projects, "-work-project")
	require.NoError(t, os.Mkdir(folder, 0o700))
	return &transcript{t: t, projects: projects, path: filepath.Join(folder, testConversation+".jsonl")}
}

func (w *transcript) raw(text string) {
	w.t.Helper()
	file, err := os.OpenFile(w.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	require.NoError(w.t, err)
	_, err = file.WriteString(text)
	require.NoError(w.t, err)
	require.NoError(w.t, file.Close())
}

func (w *transcript) add(uuid string, fields map[string]any) {
	w.t.Helper()
	if uuid != "" {
		fields["uuid"] = uuid
		if _, ok := fields["parentUuid"]; !ok {
			fields["parentUuid"] = w.last
		}
		w.last = uuid
	}
	raw, err := json.Marshal(fields)
	require.NoError(w.t, err)
	w.raw(string(raw) + "\n")
}

type object = map[string]any

func user(content any) object {
	return object{"type": "user", "timestamp": "2026-01-02T03:04:05Z", "message": object{"role": "user", "content": content}}
}

func assistant(id, stop string, block object) object {
	return object{"type": "assistant", "message": object{"id": id, "stop_reason": stop, "content": []object{block}}}
}

func text(s string) object { return object{"type": "text", "text": s} }

func bash(id, command string) object {
	return object{"type": "tool_use", "id": id, "name": "Bash", "input": object{"command": command, "description": "Look"}}
}

func result(id, output string) object {
	return user([]object{{"type": "tool_result", "tool_use_id": id, "content": output}})
}

func (w *transcript) turn(n int) {
	id := func(s string) string { return fmt.Sprintf("%s%d", s, n) }
	w.add(id("user"), user(id("question ")))
	w.add(id("text"), assistant(id("a"), "tool_use", text("Looking")))
	w.add(id("call"), assistant(id("a"), "tool_use", bash(id("tool"), "ls")))
	w.add(id("result"), result(id("tool"), "files"))
	w.add(id("done"), assistant(id("b"), "end_turn", text(id("answer "))))
}

func (w *transcript) history() *history { return newHistory(w.projects, testConversation) }

func ids(entries []agent.Entry) string {
	var list []string
	for _, entry := range entries {
		list = append(list, entry.ID)
	}
	return strings.Join(list, " ")
}

func (w *transcript) newest(h *history, limit int, sent ...agent.MessageID) (agent.HistoryPage, map[agent.MessageID]agent.DeliveryStatus) {
	w.t.Helper()
	page, deliveries, err := h.NewestPage(w.t.Context(), limit, sent)
	require.NoError(w.t, err)
	return page, deliveries
}

func TestHistoryPages(t *testing.T) {
	w := newTranscript(t)
	for n := range 5 {
		w.turn(n)
	}
	h := w.history()
	whole, _ := w.newest(h, 1000)
	require.Len(t, whole.Entries, 25)
	assert.False(t, whole.HasOlder)
	assert.False(t, whole.TurnUnfinished)
	assert.Equal(t, "question 0", whole.Entries[0].Message.Text)
	assert.Equal(t, agent.ToolCommand, whole.Entries[2].Tool.Kind)

	for limit := 1; limit < 26; limit++ {
		page, _ := w.newest(h, limit)
		assert.GreaterOrEqual(t, len(page.Entries), limit)
		all := page.Entries
		for page.HasOlder {
			first := page.Entries[0]
			assert.NotEqual(t, agent.EntryToolResult, first.Kind, "never between a call and its result")
			assert.NotContains(t, first.ID, "call", "never inside an answer")
			var err error
			page, err = h.PageBefore(t.Context(), page.Start, limit)
			require.NoError(t, err)
			all = append(page.Entries, all...)
		}
		assert.Equal(t, whole.Entries, all)
	}
}

func TestHistoryFollowsTheFile(t *testing.T) {
	w := newTranscript(t)
	h := w.history()
	page, deliveries := w.newest(h, 10, "user0")
	assert.Empty(t, page.Entries)
	assert.Equal(t, agent.NotDelivered, deliveries["user0"])

	w.add("user0", user("hi"))
	page, deliveries = w.newest(h, 10, "user0")
	assert.True(t, page.TurnUnfinished)
	assert.Equal(t, agent.DeliveredUnanswered, deliveries["user0"])

	w.raw(`{"type":"assistant","uuid":"half","parentUuid":"user0","message":{"id":"m",`)
	next, _, err := h.PageFrom(t.Context(), page.Start, nil)
	require.NoError(t, err)
	assert.Equal(t, "user0", ids(next.Entries), "a line that is being written waits")
	w.raw(`"stop_reason":"end_turn","content":[{"type":"text","text":"Hello"}]}}` + "\n")
	next, deliveries, err = h.PageFrom(t.Context(), page.Start, []agent.MessageID{"user0"})
	require.NoError(t, err)
	assert.Equal(t, "user0 half", ids(next.Entries))
	assert.False(t, next.TurnUnfinished)
	assert.Equal(t, agent.DeliveredAnswered, deliveries["user0"])

	require.NoError(t, os.Remove(w.path))
	w.last = ""
	w.add("other", user("new"))
	_, _, err = h.PageFrom(t.Context(), page.Start, nil)
	require.ErrorIs(t, err, agent.ErrBranchChanged, "another file")
}

func TestHistoryBranches(t *testing.T) {
	t.Run("going back to an earlier message", func(t *testing.T) {
		w := newTranscript(t)
		w.turn(0)
		w.turn(1)
		h := w.history()
		page, _ := w.newest(h, 5)
		again := user("instead")
		again["parentUuid"] = "done0"
		w.add("again", again)
		_, _, err := h.PageFrom(t.Context(), page.Start, nil)
		require.ErrorIs(t, err, agent.ErrBranchChanged)
		page, _ = w.newest(h, 100)
		assert.Equal(t, "user0 text0 call0 result0 done0 again", ids(page.Entries))

		w.add("", object{"type": "last-prompt", "leafUuid": "done1"})
		page, _ = w.newest(h, 100)
		assert.Contains(t, ids(page.Entries), "done1")
		assert.NotContains(t, ids(page.Entries), "again")
	})
	t.Run("parallel calls", func(t *testing.T) {
		w := newTranscript(t)
		w.add("u", user("two"))
		w.add("c1", assistant("a", "tool_use", bash("t1", "one")))
		w.add("c2", assistant("a", "tool_use", bash("t2", "two")))
		second := result("t2", "2")
		w.add("r2", second)
		first := result("t1", "1")
		first["parentUuid"] = "c1"
		w.add("r1", first)
		w.add("done", assistant("b", "end_turn", text("Done")))
		page, _ := w.newest(w.history(), 100)
		assert.Equal(t, "u c1 c2 r2 r1 done", ids(page.Entries))
	})
	t.Run("a compaction", func(t *testing.T) {
		w := newTranscript(t)
		w.turn(0)
		w.add("cut", object{"type": "system", "subtype": "compact_boundary", "parentUuid": nil, "logicalParentUuid": "done0"})
		summary := user("This session is being continued")
		summary["isCompactSummary"] = true
		w.add("summary", summary)
		w.add("name", user("<command-name>/compact</command-name>"))
		w.turn(1)
		page, deliveries := w.newest(w.history(), 100, "name")
		assert.Equal(t, "user0 text0 call0 result0 done0 cut user1 text1 call1 result1 done1", ids(page.Entries))
		assert.Equal(t, agent.DeliveredAnswered, deliveries["name"], "a hidden message was still delivered")
	})
	t.Run("a circle ends", func(t *testing.T) {
		w := newTranscript(t)
		a := user("a")
		a["parentUuid"] = "b"
		w.add("a", a)
		w.add("b", user("b"))
		page, _ := w.newest(w.history(), 100)
		assert.Equal(t, "a b", ids(page.Entries))
	})
}

func TestHistoryDeliveries(t *testing.T) {
	w := newTranscript(t)
	w.turn(0)
	w.add("", object{"type": "call-started", "promptUuid": "lost"})
	w.add("line", object{"type": "attachment", "attachment": object{"type": "queued_command", "prompt": "during", "source_uuid": "queued"}})
	page, deliveries := w.newest(w.history(), 100, "lost", "queued", "never")
	assert.Equal(t, agent.DeliveryUnknown, deliveries["lost"], "a tool began for it")
	assert.Equal(t, agent.DeliveredUnanswered, deliveries["queued"])
	assert.Equal(t, agent.NotDelivered, deliveries["never"])
	assert.Equal(t, "during", page.Entries[len(page.Entries)-1].Message.Text)
}

func TestHistoryOutputAndSearch(t *testing.T) {
	w := newTranscript(t)
	long := strings.Repeat("é", agent.MaxRowOutput)
	w.add("u", user("Find the Whale"))
	w.add("c", assistant("a", "tool_use", bash("t", "cat whale.txt")))
	w.add("r", result("t", long))
	h := w.history()
	page, _ := w.newest(h, 100)
	cut := page.Entries[2].Result
	assert.True(t, cut.OutputTruncated)
	assert.LessOrEqual(t, len(cut.Output), agent.MaxRowOutput)
	assert.True(t, strings.HasPrefix(long, cut.Output), "not cut inside a letter")

	full, err := h.FullEntries(t.Context(), "t")
	require.NoError(t, err)
	assert.Equal(t, "c r", ids(full))
	assert.Equal(t, long, full[1].Result.Output)
	_, err = h.FullEntries(t.Context(), "nothing")
	require.ErrorIs(t, err, agent.ErrNoEntry)

	found, err := h.Search(t.Context(), []string{"WHALE"}, 10)
	require.NoError(t, err)
	assert.Equal(t, "c u", ids(found), "newest first")
	found, err = h.Search(t.Context(), []string{"whale", "find"}, 10)
	require.NoError(t, err)
	assert.Equal(t, "u", ids(found))
}

// The agent can write to the folder, so nothing in it may lead elsewhere or hang.
func TestHistoryStaysInItsFolder(t *testing.T) {
	secret := filepath.Join(t.TempDir(), "secret")
	require.NoError(t, os.WriteFile(secret, []byte(`{"type":"user","uuid":"s","message":{"content":"secret"}}`+"\n"), 0o600))
	for name, plant := range map[string]func(path string) error{
		"link":   func(path string) error { return os.Symlink(secret, path) },
		"pipe":   func(path string) error { return syscall.Mkfifo(path, 0o600) },
		"folder": func(path string) error { return os.Mkdir(path, 0o700) },
	} {
		t.Run(name, func(t *testing.T) {
			w := newTranscript(t)
			require.NoError(t, plant(w.path))
			_, _, err := w.history().NewestPage(t.Context(), 10, nil)
			require.Error(t, err)
		})
	}
	t.Run("an ID that is a path", func(t *testing.T) {
		w := newTranscript(t)
		page, _, err := newHistory(w.projects, "../../../../etc/passwd").NewestPage(t.Context(), 10, nil)
		require.NoError(t, err)
		assert.Empty(t, page.Entries)
	})
	t.Run("nonsense", func(t *testing.T) {
		w := newTranscript(t)
		w.raw("not JSON\n[]\n\n{\"type\":7}\n" + `{"type":"api-request","uuid":"x"}` + "\n")
		w.turn(0)
		page, _ := w.newest(w.history(), 10)
		assert.Len(t, page.Entries, 5)
	})
}

func TestHistoryOfAClosedContext(t *testing.T) {
	w := newTranscript(t)
	w.turn(0)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, _, err := w.history().NewestPage(ctx, 10, nil)
	require.ErrorIs(t, err, context.Canceled)
}

func TestHistoryFindsItsFolderBesideBadOnes(t *testing.T) {
	w := newTranscript(t)
	w.turn(0)
	require.NoError(t, os.Symlink(t.TempDir(), filepath.Join(w.projects, "-a-link")))
	closed := filepath.Join(w.projects, "-closed")
	require.NoError(t, os.Mkdir(closed, 0))

	page, _ := w.newest(w.history(), 10)
	assert.Len(t, page.Entries, 5)

	require.NoError(t, os.Remove(w.path))
	_, _, err := w.history().NewestPage(t.Context(), 10, nil)
	require.ErrorIs(t, err, os.ErrPermission, "it may be in there")
	require.NoError(t, os.Remove(closed))
	_, _, err = w.history().NewestPage(t.Context(), 10, nil)
	require.NoError(t, err, "a link does not count")
}

// The first block of a line can be one that the chat does not show.
func TestHistoryPageThatStartsAtALaterBlock(t *testing.T) {
	w := newTranscript(t)
	w.turn(0)
	w.add("second", object{"type": "assistant", "message": object{"id": "m", "stop_reason": "end_turn", "content": []object{
		{"type": "thinking", "thinking": "Hm"}, text("Hello"),
	}}})
	h := w.history()
	page, _ := w.newest(h, 1)
	require.Equal(t, "second#1", ids(page.Entries))
	require.True(t, page.HasOlder)

	older, err := h.PageBefore(t.Context(), page.Start, 100)
	require.NoError(t, err)
	assert.Len(t, older.Entries, 5)
	again, _, err := h.PageFrom(t.Context(), page.Start, nil)
	require.NoError(t, err)
	assert.Equal(t, "second#1", ids(again.Entries))
}
