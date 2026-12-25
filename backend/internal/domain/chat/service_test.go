package chat_test

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/agent/agenttest"
	"github.com/cgund98/minke/backend/internal/domain/chat"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

func TestSendRunsATurn(t *testing.T) {
	agenttest.InBench(t, func(b *agenttest.Bench) {
		t := b.T
		_, head := b.ReadChat()
		assert.Equal(t, agent.StatusStopped, head.Status)
		assert.Zero(t, b.CLI.Starts(), "reading a chat starts no agent")

		b.SendAndSettle("m1")
		rows, head := b.ReadChat()
		require.Len(t, rows, 1)
		assert.Equal(t, "do m1", rows[0].Message.Text)
		assert.Equal(t, agent.DeliveryDone, rows[0].Delivery)
		assert.Equal(t, agent.StatusWorking, head.Status)
		assert.Equal(t, agent.StatusWorking, b.Summary().Status)
		assert.Empty(t, b.Repository.Stored(t).Outbox)
		assert.NotEmpty(t, b.Repository.Stored(t).RunID)

		running := b.CLI.Agent(t)
		running.Reports <- agent.Event{Partial: &agent.PartialText{ModelMessageID: "x", Text: "Hel"}}
		time.Sleep(time.Second)
		rows, head = b.ReadChat()
		assert.Equal(t, "Hel", rows[1].Text)
		assert.Equal(t, "Writing", head.Activity)

		running.Say(agent.Entry{ID: "e1", Kind: agent.EntryText, ModelMessageID: "x", Text: "Hello"})
		running.EndTurn(agent.TurnEnd{})
		b.Settle()
		rows, head = b.ReadChat()
		require.Len(t, rows, 2)
		assert.Equal(t, "Hello", rows[1].Text)
		assert.Equal(t, agent.StatusIdle, head.Status)
		assert.False(t, head.CanContinue)

		found, err := b.Search(t.Context(), []string{"Hell"}, 10)
		require.NoError(t, err)
		require.Len(t, found, 1)
		item, err := b.FullItem(t.Context(), "s1", "e1")
		require.NoError(t, err)
		assert.Equal(t, "Hello", item.Text)

		time.Sleep(time.Hour)
		synctest.Wait()
		assert.Equal(t, agent.StatusStopped, b.Summary().Status, "an idle agent ends")
		assert.Empty(t, b.Repository.Stored(t).RunID)
		assert.Equal(t, agent.HoldNone, b.Repository.Stored(t).HoldReason)
	})
}

func TestMessageInterruptsATurn(t *testing.T) {
	agenttest.InBench(t, func(b *agenttest.Bench) {
		t := b.T
		b.SendAndSettle("m1")
		b.SendAndSettle("m2")
		rows, head := b.ReadChat()
		require.Len(t, rows, 2, "the interruption between them is not drawn")
		assert.Equal(t, agent.StatusWorking, head.Status)
		assert.Equal(t, []agent.MessageID{"m1", "m2"}, b.CLI.Messages)
		assert.Equal(t, 1, b.CLI.Starts())

		b.CLI.Deaf = true
		b.SendAndSettle("m3")
		b.Settle()
		assert.Equal(t, []agent.MessageID{"m1", "m2", "m3"}, b.CLI.Messages)
		assert.Equal(t, 2, b.CLI.Starts(), "an agent that does not listen is replaced")
	})
}

func TestSendIsIdempotentAndBounded(t *testing.T) {
	agenttest.InBench(t, func(b *agenttest.Bench) {
		t := b.T
		b.Sandbox.Set(agent.SandboxStatus{})
		b.SendAndSettle("m1")
		b.SendAndSettle("m1")
		assert.Len(t, b.Repository.Stored(t).Outbox, 1)
		for i := range agent.MaxOutbox - 1 {
			b.SendAndSettle(string(rune('A' + i)))
		}
		assert.ErrorIs(t, b.Send(t.Context(), "s1", agent.Message{ID: "last"}), agent.ErrOutboxFull)
		assert.ErrorIs(t, b.Send(t.Context(), "s1", agent.Message{ID: "big", Text: string(make([]byte, 1<<20))}), chat.ErrMessageTooLarge)
		assert.ErrorIs(t, b.Send(t.Context(), "other", agent.Message{ID: "x"}), agent.ErrNoSession)

		require.NoError(t, b.Withdraw(t.Context(), "s1", "m1"))
		assert.ErrorIs(t, b.Withdraw(t.Context(), "s1", "m1"), agent.ErrMessageNotWaiting)
		assert.Len(t, b.Repository.Stored(t).Outbox, agent.MaxOutbox-1)

		b.Repository.Failing = true
		assert.ErrorIs(t, b.Send(t.Context(), "s1", agent.Message{ID: "lost"}), agenttest.ErrRepository, "what is not stored is not accepted")
		b.Repository.Failing = false
	})
}

func TestStopTurn(t *testing.T) {
	agenttest.InBench(t, func(b *agenttest.Bench) {
		t := b.T
		b.SendAndSettle("m1")
		require.NoError(t, b.StopTurn(t.Context(), "s1"))
		b.Settle()
		rows, head := b.ReadChat()
		assert.Equal(t, agent.ItemInterrupted, rows[1].Kind)
		assert.Equal(t, agent.StatusIdle, head.Status)
		assert.Equal(t, agent.HoldStopped, b.Repository.Stored(t).HoldReason)

		b.SendAndSettle("m2")
		assert.Equal(t, agent.HoldNone, b.Repository.Stored(t).HoldReason)
		_, head = b.ReadChat()
		assert.Equal(t, agent.StatusWorking, head.Status)
	})
	t.Run("while the sandbox starts", func(t *testing.T) {
		agenttest.InBench(t, func(b *agenttest.Bench) {
			t := b.T
			b.Sandbox.Blocked = true
			b.SendAndSettle("m1")
			_, head := b.ReadChat()
			assert.Equal(t, agent.StatusSettingUp, head.Status)
			require.NoError(t, b.StopTurn(t.Context(), "s1"))
			b.Settle()
			rows, head := b.ReadChat()
			assert.Equal(t, agent.StatusStopped, head.Status)
			assert.Equal(t, agent.DeliveryHeld, rows[0].Delivery)
			assert.Zero(t, b.CLI.Starts())
		})
	})
}

func TestRequests(t *testing.T) {
	agenttest.InBench(t, func(b *agenttest.Bench) {
		t := b.T
		b.SendAndSettle("m1")
		running := b.CLI.Agent(t)
		ask := func(id, hash string) {
			running.Reports <- agent.Event{Request: &agent.Request{ID: id, CallHash: hash, Tool: agent.ToolCall{ID: "tool" + id}}}
			synctest.Wait()
		}
		ask("r1", "h1")
		_, head := b.ReadChat()
		require.Len(t, head.Requests, 1)
		assert.Equal(t, agent.StatusNeedsYou, head.Status)

		require.NoError(t, b.Answer(t.Context(), "s1", "r1", agent.Answer{Decision: agent.DecisionAllowForSession}))
		var second *agent.AlreadyAnsweredError
		require.ErrorAs(t, b.Answer(t.Context(), "s1", "r1", agent.Answer{Decision: agent.DecisionDeny}), &second)
		assert.Equal(t, agent.DecisionAllowForSession, second.Answer.Decision)
		assert.ErrorIs(t, b.Answer(t.Context(), "s1", "r0", agent.Answer{}), agent.ErrRequestGone)
		synctest.Wait()
		assert.Equal(t, []string{"h1"}, b.Repository.Stored(t).AllowedCalls)

		ask("r2", "h1")
		assert.Equal(t, agent.DecisionAllowOnce, running.Answers["r2"].Decision, "the same call is not asked about again")
		ask("r3", "h2")
		assert.NotContains(t, running.Answers, "r3", "another call is")
		running.Reports <- agent.Event{RequestWithdrawn: "r3"}
		synctest.Wait()
		assert.ErrorIs(t, b.Answer(t.Context(), "s1", "r3", agent.Answer{}), agent.ErrRequestGone)
	})
}

func TestAnEffortThatTheModelDoesNotKnowIsLeftToIt(t *testing.T) {
	agenttest.InBench(t, func(b *agenttest.Bench) {
		t := b.T
		b.CLI.KnownModels = []agent.Model{{ID: "large", Efforts: []string{"low", "max"}}, {ID: "old"}}
		for _, test := range []struct{ model, effort, want string }{
			{"large", "max", "max"},
			{"old", "max", ""},
			{"large", "medium", ""},
			{"unlisted", "medium", "medium"},
		} {
			require.NoError(t, b.SetModelAndEffort(t.Context(), "s1", &test.model, &test.effort))
			assert.Equal(t, agent.ModelAndEffort{Model: test.model, Effort: test.want}, b.Repository.Stored(t).ModelAndEffort)
		}
		_, head := b.ReadChat()
		assert.Equal(t, "medium", head.ModelAndEffort.Effort)

		// Also when only the model changes.
		require.NoError(t, b.SetModelAndEffort(t.Context(), "s1", new("old"), nil))
		_, head = b.ReadChat()
		assert.Equal(t, agent.ModelAndEffort{Model: "old"}, head.ModelAndEffort)
	})
}

func TestNothingIsAcceptedDuringADeletion(t *testing.T) {
	agenttest.InBench(t, func(b *agenttest.Bench) {
		t := b.T
		b.SendAndSettle("m1")
		b.Deleting = true
		for name, err := range map[string]error{
			"send":     b.Send(t.Context(), "s1", agent.Message{ID: "m2", Text: "do m2"}),
			"release":  b.Release(t.Context(), "s1"),
			"withdraw": b.Withdraw(t.Context(), "s1", "m1"),
			"stop":     b.StopTurn(t.Context(), "s1"),
			"answer":   b.Answer(t.Context(), "s1", "r1", agent.Answer{}),
			"model":    b.SetModelAndEffort(t.Context(), "s1", new("opus"), nil),
		} {
			require.ErrorIs(t, err, worktree.ErrDeleting, name)
		}
		b.Settle()
		assert.Equal(t, []agent.MessageID{"m1"}, b.CLI.Messages)
	})
}
