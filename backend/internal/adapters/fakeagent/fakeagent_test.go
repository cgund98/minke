package fakeagent

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/attachment"
)

func start(t *testing.T, r *Runtime, id agent.ConversationID) agent.RunningAgent {
	t.Helper()
	a, err := r.Start(t.Context(), agent.StartOptions{SessionID: "s1", ConversationID: id})
	require.NoError(t, err)
	return a
}

// reported returns what the agent has said since the last time, in short, and the
// request that is open. Every event is there once the call that caused it returns.
func reported(a agent.RunningAgent) (said []string, open *agent.Request) {
	for {
		select {
		case event, more := <-a.Events():
			switch {
			case !more:
				return append(said, "gone"), open
			case event.Entry != nil:
				said = append(said, describe(*event.Entry))
			case event.TurnBegan:
				said = append(said, "began")
			case event.Partial != nil:
				said = append(said, "writing "+event.Partial.Text)
			case event.Retry != nil:
				said = append(said, fmt.Sprintf("retry %d of %d", event.Retry.Attempt, event.Retry.MaxAttempts))
			case event.Request != nil:
				said, open = append(said, "request"), event.Request
			case event.RequestWithdrawn != "":
				said = append(said, "withdrawn")
			case event.TurnEnded != nil && event.TurnEnded.Interrupted:
				said = append(said, "ended by us")
			case event.TurnEnded != nil && event.TurnEnded.Problem != nil:
				said = append(said, "ended: "+string(event.TurnEnded.Problem.Kind))
			case event.TurnEnded != nil:
				said = append(said, "ended")
			}
		default:
			return said, open
		}
	}
}

func describe(entry agent.Entry) string {
	switch {
	case entry.Message != nil:
		return "> " + entry.Message.Text
	case entry.Tool != nil:
		return "$ " + entry.Tool.Title
	case entry.Result != nil:
		return "= " + entry.Result.Output
	case entry.Text != "":
		return entry.Text
	}
	return string(entry.Kind)
}

func TestWhatAMessageMakesItDo(t *testing.T) {
	t.Parallel()
	interrupted := []string{"interrupted", "ended by us"}
	tests := map[string]struct {
		said []string
		// afterInterrupt is what follows when the turn goes on.
		afterInterrupt []string
	}{
		"say Hello there": {said: []string{"Hello there", "ended"}},
		"write Half a":    {[]string{"writing Half a"}, append([]string{"Half a"}, interrupted...)},
		"ask me":          {[]string{"$ make", "request"}, append([]string{"withdrawn", "= interrupted"}, interrupted...)},
		"question":        {[]string{"$ " + question, "request"}, append([]string{"withdrawn", "= interrupted"}, interrupted...)},
		"hang":            {nil, interrupted},
		"retry":           {[]string{"retry 3 of 10"}, interrupted},
		"busy":            {said: []string{"Repeated 529 Overloaded errors.", "ended: busy"}},
		"limit":           {said: []string{"You've hit your limit.", "ended: usage_limit"}},
		"sya hi":          {said: []string{`the fake agent does not know "sya"`, "ended: other"}},
	}
	for text, test := range tests {
		t.Run(text, func(t *testing.T) {
			t.Parallel()
			a := start(t, New(t.TempDir(), true, nil), "")
			require.NoError(t, a.SendMessage(t.Context(), agent.Message{ID: "m1", Text: text}))
			said, _ := reported(a)
			assert.Equal(t, append([]string{"began", "> " + text}, test.said...), said)

			require.NoError(t, a.InterruptTurn(t.Context()))
			said, _ = reported(a)
			assert.Equal(t, test.afterInterrupt, said)

			require.NoError(t, a.Stop(t.Context()))
			said, _ = reported(a)
			assert.Equal(t, []string{"gone"}, said)
			require.NoError(t, a.Stop(t.Context()), "again changes nothing")
			assert.ErrorIs(t, a.SendMessage(t.Context(), agent.Message{ID: "m2", Text: "say hi"}), errEnded)
		})
	}
}

func TestWork(t *testing.T) {
	t.Parallel()
	r := New(t.TempDir(), true, nil)
	a := start(t, r, "")
	require.NoError(t, a.SendMessage(t.Context(), agent.Message{ID: "m1", Text: "work"}))
	h := r.NewHistory("s1", a.ConversationID())
	page, _, err := h.NewestPage(t.Context(), 10, nil)
	require.NoError(t, err)
	tests := page.Entries[6].Result
	assert.True(t, tests.OutputTruncated)
	assert.NotContains(t, tests.Output, "needle")
	places, err := h.FindCalls(t.Context(), "needle")
	require.NoError(t, err)
	assert.Equal(t, []agent.CallPlace{{Key: tests.CallID}}, places)
	places, err = h.FindCalls(t.Context(), "hidden")
	require.NoError(t, err)
	require.Len(t, places, 1)
	inner, err := h.SubagentEntries(t.Context(), places[0].Inside, true)
	require.NoError(t, err)
	assert.Equal(t, places[0].Key, inner[0].Tool.ID)
}

func TestAnswers(t *testing.T) {
	t.Parallel()
	a := start(t, New(t.TempDir(), true, nil), "")
	send := func(id agent.MessageID, text string) *agent.Request {
		require.NoError(t, a.SendMessage(t.Context(), agent.Message{ID: id, Text: text}))
		_, open := reported(a)
		require.NotNil(t, open)
		return open
	}
	answer := func(request *agent.Request, answer agent.Answer) []string {
		require.NoError(t, a.AnswerRequest(t.Context(), request.ID, answer))
		said, _ := reported(a)
		return said
	}

	first := send("m1", "ask")
	assert.Equal(t, []string{"= ran", "Done", "ended"}, answer(first, agent.Answer{Decision: agent.DecisionAllowOnce}))
	assert.Empty(t, answer(first, agent.Answer{Decision: agent.DecisionDeny}), "it is answered")

	second := send("m2", "ask")
	assert.NotEqual(t, first.ID, second.ID)
	assert.Equal(t, first.CallHash, second.CallHash)
	assert.Equal(t, []string{"= denied", "Done", "ended"}, answer(second, agent.Answer{Decision: agent.DecisionDeny}))

	drink := send("m3", "question")
	assert.Empty(t, drink.CallHash, "a question is asked each time")
	chosen := agent.Answer{Decision: agent.DecisionAllowOnce, Answers: map[string]string{question: "Tea"}}
	assert.Equal(t, []string{"= Tea", "You chose Tea", "ended"}, answer(drink, chosen))
}

func TestCrash(t *testing.T) {
	t.Parallel()
	r := New(t.TempDir(), true, nil)
	a := start(t, r, "")
	require.NoError(t, a.SendMessage(t.Context(), agent.Message{ID: "m1", Text: "crash"}))
	said, _ := reported(a)
	assert.Equal(t, []string{"began", "> crash", "gone"}, said)
	assert.Contains(t, a.ErrorOutput(), "EIO")

	page, _, err := r.NewHistory("s1", a.ConversationID()).NewestPage(t.Context(), 10, nil)
	require.NoError(t, err)
	assert.True(t, page.TurnUnfinished)
}

func TestTheConversationOutlivesTheRuntime(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	a := start(t, New(folder, true, nil), "gone")
	id := a.ConversationID()
	assert.NotEqual(t, agent.ConversationID("gone"), id, "an unknown conversation begins anew")
	require.NoError(t, a.SendMessage(t.Context(), agent.Message{ID: "m1", Text: "say Before", Attachments: []attachment.Attachment{{ID: "f1", Name: "a.txt"}}}))
	require.NoError(t, a.Stop(t.Context()))

	r := New(folder, true, nil)
	a = start(t, r, id)
	require.Equal(t, id, a.ConversationID())
	require.NoError(t, a.SendMessage(t.Context(), agent.Message{ID: "m2", Continue: true}))
	require.NoError(t, a.SendMessage(t.Context(), agent.Message{ID: "m3", Text: "hang"}))

	h := r.NewHistory("s1", id)
	page, delivered, err := h.NewestPage(t.Context(), 1, []agent.MessageID{"m1", "m3", "m4"})
	require.NoError(t, err)
	var said []string
	for i, entry := range page.Entries {
		said = append(said, describe(entry))
		assert.Equal(t, int64(i+1), entry.Position)
	}
	assert.Equal(t, []string{"> say Before", "Before", "> ", "Went on", "> hang"}, said)
	assert.Equal(t, &agent.Message{ID: "m1", Text: "say Before", Attachments: []attachment.Attachment{{ID: "f1", Name: "a.txt"}}}, page.Entries[0].Message)
	assert.True(t, page.TurnUnfinished)
	assert.False(t, page.HasOlder)
	assert.Equal(t, map[agent.MessageID]agent.DeliveryStatus{
		"m1": agent.DeliveredAnswered, "m3": agent.DeliveredUnanswered, "m4": agent.NotDelivered,
	}, delivered)

	last := page.Entries[4]
	page, _, err = h.PageFrom(t.Context(), agent.PageCursor{Position: 5, EntryID: last.ID}, nil)
	require.NoError(t, err)
	assert.Len(t, page.Entries, 1)
	assert.True(t, page.HasOlder)
	_, _, err = h.PageFrom(t.Context(), agent.PageCursor{Position: 5, EntryID: "other"}, nil)
	require.ErrorIs(t, err, agent.ErrBranchChanged)
	page, err = h.PageBefore(t.Context(), agent.PageCursor{Position: 5, EntryID: last.ID}, 1)
	require.NoError(t, err)
	assert.Len(t, page.Entries, 4)

	found, err := h.Search(t.Context(), []string{"BEFORE"}, 1)
	require.NoError(t, err)
	require.Len(t, found, 1)
	assert.Equal(t, agent.EntryText, found[0].Kind, "the newest first")
	full, err := h.FullEntries(t.Context(), found[0].ID)
	require.NoError(t, err)
	assert.Equal(t, found, full)
	_, err = h.FullEntries(t.Context(), "none")
	assert.ErrorIs(t, err, agent.ErrNoEntry)
}

func TestNotInstalled(t *testing.T) {
	t.Parallel()
	_, err := New(t.TempDir(), false, nil).Start(t.Context(), agent.StartOptions{})
	assert.ErrorIs(t, err, agent.ErrNotInstalled)
}

func TestAnswersWhatMinkeWrites(t *testing.T) {
	folder := t.TempDir()
	shell := func(ctx context.Context, sessionID, script string) error {
		assert.Equal(t, "s1", sessionID)
		command := exec.CommandContext(ctx, "sh", "-c", script)
		command.Dir = folder
		return command.Run()
	}
	file := filepath.Join(folder, "a file.txt")
	require.NoError(t, os.WriteFile(file, []byte("1\n<<<<<<< main\n2\n=======\n3\n>>>>>>> Ours\n"), 0o600))
	a := start(t, New(t.TempDir(), true, shell), "")
	require.NoError(t, a.SendMessage(t.Context(), agent.Message{Text: "Resolve the conflict in `a file.txt`. Leave the rest."}))
	content, err := os.ReadFile(file) //nolint:gosec // The test's own.
	require.NoError(t, err)
	assert.Equal(t, "1\n2\n3\n", string(content))
	require.NoError(t, a.SendMessage(t.Context(), agent.Message{Text: "Address this feedback"}))
	assert.FileExists(t, filepath.Join(folder, "addressed.txt"))
}
