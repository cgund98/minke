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

func (w *transcript) history() *history { return newHistory(in(w.projects), testConversation) }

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
	t.Run("a skill", func(t *testing.T) {
		w := newTranscript(t)
		w.add("skill", user("<command-message>write-pr</command-message>\n<command-name>/write-pr</command-name>\n<command-args>for the fix</command-args>"))
		body := user("Base directory for this skill: /minke/listed/me-skills/.claude/skills/write-pr")
		body["isMeta"] = true
		w.add("body", body)
		w.add("name", user("<command-message>compact</command-message>\n<command-name>/compact</command-name>"))
		page, _ := w.newest(w.history(), 100)
		assert.Equal(t, "skill", ids(page.Entries), "the skill's text and the CLI's own commands are no messages")
		assert.Equal(t, &agent.Message{ID: "skill", Skill: "write-pr", Text: "for the fix"}, page.Entries[0].Message)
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
		page, _, err := newHistory(in(w.projects), "../../../../etc/passwd").NewestPage(t.Context(), 10, nil)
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

func toolUse(id, name string, input object) object {
	return object{"type": "tool_use", "id": id, "name": name, "input": input}
}

func (w *transcript) call(id, name string, input object, end object) {
	w.add("call-"+id, assistant("a-"+id, "tool_use", toolUse(id, name, input)))
	w.add("end-"+id, end)
}

func noted(end object, notes any) object {
	end["toolUseResult"] = notes
	return end
}

func failed(id, output string) object {
	return user([]object{{"type": "tool_result", "tool_use_id": id, "content": output, "is_error": true}})
}

func (w *transcript) result(h *history, id string) (brief, full *agent.ToolResult) {
	w.t.Helper()
	page, _ := w.newest(h, 1000)
	for _, entry := range page.Entries {
		if entry.Result != nil && entry.Result.CallID == id {
			brief = entry.Result
		}
	}
	entries, err := h.FullEntries(w.t.Context(), id)
	require.NoError(w.t, err)
	require.Len(w.t, entries, 2)
	return brief, entries[1].Result
}

func TestFactsOfACall(t *testing.T) {
	w := newTranscript(t)
	w.add("u", user("Go"))
	w.call("new", "Write", object{"file_path": "/w/a"}, noted(result("new", "ok"), object{"type": "create", "content": "one\ntwo\n"}))
	w.call("edit", "Edit", object{"file_path": "/w/a"}, noted(result("edit", "ok"), object{"structuredPatch": []object{
		{"oldStart": 4, "newStart": 5, "lines": []string{" same", "-old", "+new", "+more"}},
	}}))
	w.call("read", "Read", object{"file_path": "/w/a"}, noted(result("read", "     7\tone"), object{
		"type": "text", "file": object{"content": "one", "numLines": 1, "startLine": 7},
	}))
	w.call("files", "Grep", object{"pattern": "x"}, noted(result("files", "a\nb"), object{"mode": "files_with_matches", "numFiles": 2}))
	w.call("agent", "Agent", object{"description": "Look"}, noted(result("agent", "Found"), object{
		"status": "completed", "content": []object{text("Found")}, "totalToolUseCount": 6,
	}))
	w.call("later", "Agent", object{"description": "Look"}, noted(result("later", "Async agent launched successfully."), object{
		"status": "async_launched", "isAsync": true,
	}))
	w.call("fail", "Bash", object{"command": "make"}, noted(failed("fail", "Exit code 12\nno"), "Error: Exit code 12\nno"))
	w.call("says", "Bash", object{"command": "echo"}, result("says", "Exit code 3"))
	w.call("picture", "Read", object{"file_path": "/w/a.png"}, user([]object{{
		"type": "tool_result", "tool_use_id": "picture",
		"content": []object{{"type": "image", "source": object{"type": "base64", "media_type": "image/png", "data": "AAAA"}}},
	}}))
	w.call("script", "Read", object{"file_path": "/w/a.svg"}, user([]object{{
		"type": "tool_result", "tool_use_id": "script",
		"content": []object{{"type": "image", "source": object{"type": "base64", "media_type": "image/svg+xml", "data": "AAAA"}}},
	}}))
	h := w.history()

	brief, full := w.result(h, "new")
	assert.True(t, brief.Created)
	assert.Equal(t, 2, brief.Added)
	assert.Nil(t, brief.Patch, "rows stay small")
	assert.Equal(t, []agent.PatchHunk{{Before: 1, After: 1, Lines: []string{"+one", "+two"}}}, full.Patch)

	brief, full = w.result(h, "edit")
	assert.Equal(t, []int{2, 1}, []int{brief.Added, brief.Removed})
	assert.False(t, brief.Created)
	assert.Equal(t, []agent.PatchHunk{{Before: 4, After: 5, Lines: []string{" same", "-old", "+new", "+more"}}}, full.Patch)

	brief, full = w.result(h, "read")
	assert.Equal(t, 1, brief.Lines)
	assert.Nil(t, brief.Excerpt)
	assert.Equal(t, &agent.FileExcerpt{First: 7, Text: "one"}, full.Excerpt)

	brief, _ = w.result(h, "files")
	assert.Equal(t, 2, brief.Files)
	brief, _ = w.result(h, "agent")
	assert.Equal(t, 6, brief.Calls)
	assert.False(t, brief.Background)
	brief, _ = w.result(h, "later")
	assert.True(t, brief.Background, "its output is not an answer")
	brief, _ = w.result(h, "fail")
	require.NotNil(t, brief.ExitCode)
	assert.Equal(t, 12, *brief.ExitCode)
	brief, _ = w.result(h, "says")
	assert.Nil(t, brief.ExitCode, "a command that worked can print anything")

	brief, full = w.result(h, "picture")
	assert.Empty(t, brief.Image)
	assert.Equal(t, "data:image/png;base64,AAAA", full.Image)
	_, full = w.result(h, "script")
	assert.Empty(t, full.Image)

	page, _ := w.newest(h, 1000)
	assert.Empty(t, page.Entries[1].Tool.Input)
	entries, err := h.FullEntries(t.Context(), "edit")
	require.NoError(t, err)
	assert.JSONEq(t, `{"file_path":"/w/a"}`, entries[0].Tool.Input)
}

// subagent writes the transcript of a subagent as the CLI does.
func (w *transcript) subagent(id, startedBy string, lines ...object) {
	w.t.Helper()
	folder := filepath.Join(strings.TrimSuffix(w.path, ".jsonl"), "subagents")
	require.NoError(w.t, os.MkdirAll(folder, 0o700))
	note, err := json.Marshal(object{"toolUseId": startedBy})
	require.NoError(w.t, err)
	require.NoError(w.t, os.WriteFile(filepath.Join(folder, "agent-"+id+".meta.json"), note, 0o600))
	inner := &transcript{t: w.t, path: filepath.Join(folder, "agent-"+id+".jsonl")}
	for i, fields := range lines {
		fields["isSidechain"] = true
		inner.add(fmt.Sprintf("%s-%d", id, i), fields)
	}
}

func TestSubagentsAndFindingCalls(t *testing.T) {
	w := newTranscript(t)
	w.add("u", user("Find the whale"))
	w.call("shell", "Bash", object{"command": "echo \"a\tb\""}, result("shell", strings.Repeat("x", agent.MaxRowOutput)+"Whale"))
	w.call("first", "Agent", object{"description": "Look"}, result("first", "Nothing"))
	w.call("second", "Agent", object{"description": "Look again"}, result("second", "Nothing"))
	h := w.history()
	none, err := h.SubagentEntries(t.Context(), "first", false)
	require.NoError(t, err)
	assert.Empty(t, none)

	long := strings.Repeat("y", agent.MaxRowOutput+1)
	w.subagent("one", "first", user("Look"), assistant("m", "tool_use", bash("inner", "cat whale.txt")), result("inner", long))
	w.subagent("two", "second", user("Look"))
	folder := filepath.Join(strings.TrimSuffix(w.path, ".jsonl"), "subagents")
	require.NoError(t, os.WriteFile(filepath.Join(folder, "agent-bad.meta.json"), []byte("{"), 0o600))

	entries, err := h.SubagentEntries(t.Context(), "first", false)
	require.NoError(t, err)
	assert.Equal(t, "one-0 one-1 one-2", ids(entries))
	assert.True(t, entries[2].Result.OutputTruncated)
	entries, err = h.SubagentEntries(t.Context(), "first", true)
	require.NoError(t, err)
	assert.Equal(t, long, entries[2].Result.Output)

	places, err := h.FindCalls(t.Context(), "WHALE")
	require.NoError(t, err)
	assert.Equal(t, []agent.CallPlace{{Key: "shell"}, {Key: "inner", Inside: "first"}}, places, "also where rows are cut")
	places, err = h.FindCalls(t.Context(), "\"a\tb\"")
	require.NoError(t, err)
	assert.Equal(t, []agent.CallPlace{{Key: "shell"}}, places, "as it was written, not as JSON")
}

func TestSubagentsStayInTheFolder(t *testing.T) {
	w := newTranscript(t)
	w.call("t", "Agent", object{"description": "Look"}, result("t", "Nothing"))
	w.subagent("one", "t")
	outside := filepath.Join(t.TempDir(), "secret.jsonl")
	require.NoError(t, os.WriteFile(outside, []byte("{}\n"), 0o600))
	folder := filepath.Join(strings.TrimSuffix(w.path, ".jsonl"), "subagents")
	require.NoError(t, os.Symlink(outside, filepath.Join(folder, "agent-one.jsonl")))
	_, err := w.history().SubagentEntries(t.Context(), "t", true)
	require.Error(t, err)
}
