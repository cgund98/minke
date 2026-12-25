package agent_test

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/agent/agenttest"
)

// Whenever the agent dies, a message arrives exactly once and nothing hangs.
func TestAgentDiesAtEachPoint(t *testing.T) {
	for point, wantSends := range map[string]int{"before the message": 2, "after the write": 2, "after it was saved": 1} {
		t.Run(point, func(t *testing.T) {
			agenttest.InBench(t, func(b *agenttest.Bench) {
				t := b.T
				b.CLI.DieAt = point
				b.SendAndSettle("m1")
				b.Settle()
				assert.Len(t, b.CLI.Messages, wantSends)
				rows, head := b.ReadChat()
				require.Len(t, rows, 1)
				assert.Equal(t, agent.DeliveryDone, rows[0].Delivery)
				assert.Empty(t, b.Repository.Stored(t).Outbox)
				if point == "after it was saved" {
					assert.Equal(t, agent.HoldTurnFailed, head.Hold)
					assert.True(t, head.CanContinue)
					require.NotNil(t, head.Problem)
					assert.Equal(t, agent.ProblemCrashed, head.Problem.Kind)
					assert.Equal(t, "EIO: i/o error", head.Problem.Output)
					assert.Equal(t, agent.StatusNeedsYou, head.Status)
				} else {
					assert.Equal(t, agent.StatusWorking, head.Status)
				}
			})
		})
	}
	t.Run("every time", func(t *testing.T) {
		agenttest.InBench(t, func(b *agenttest.Bench) {
			t := b.T
			b.CLI.DieAt, b.CLI.Deaths = "after the write", 100
			b.SendAndSettle("m1")
			assert.Len(t, b.CLI.Messages, agent.MaxAgentsDied)
			rows, head := b.ReadChat()
			assert.Equal(t, agent.DeliveryFailed, rows[0].Delivery)
			assert.NotEmpty(t, rows[0].Reason)
			assert.Equal(t, agent.StatusNeedsYou, head.Status)

			b.CLI.Deaths = 0
			require.NoError(t, b.Release(t.Context(), "s1"))
			b.Settle()
			rows, _ = b.ReadChat()
			assert.Equal(t, agent.DeliveryDone, rows[0].Delivery)
		})
	})
}

func TestTurnFails(t *testing.T) {
	agenttest.InBench(t, func(b *agenttest.Bench) {
		t := b.T
		b.SendAndSettle("m1")
		b.CLI.Agent(t).EndTurn(agent.TurnEnd{Problem: &agent.Problem{Kind: agent.ProblemBusy, Message: "Overloaded"}})
		b.Settle()
		_, head := b.ReadChat()
		assert.Equal(t, agent.HoldTurnFailed, head.Hold)
		assert.True(t, head.CanContinue)
		require.NoError(t, b.Send(t.Context(), "s1", agent.Message{ID: "go", Continue: true}))
		b.Settle()
		rows, head := b.ReadChat()
		assert.Equal(t, agent.ItemContinued, rows[1].Kind)
		assert.Nil(t, head.Problem)
	})
}

func TestSandboxFails(t *testing.T) {
	t.Run("setup", func(t *testing.T) {
		agenttest.InBench(t, func(b *agenttest.Bench) {
			t := b.T
			b.Sandbox.Fail(assert.AnError)
			b.SendAndSettle("m1")
			rows, head := b.ReadChat()
			assert.Equal(t, agent.HoldSetupFailed, head.Hold)
			assert.Equal(t, agent.ProblemSetup, head.Problem.Kind)
			assert.Equal(t, agent.DeliveryHeld, rows[0].Delivery)

			b.Sandbox.Fail(nil) // The agent asks for the sandbox too before it starts.
			b.Sandbox.Set(agent.SandboxStatus{Available: true, Running: true})
			b.Settle()
			assert.Len(t, b.CLI.Messages, 1, "it goes out once the sandbox runs")
		})
	})
	t.Run("the settings of one that runs cannot be applied", func(t *testing.T) {
		agenttest.InBench(t, func(b *agenttest.Bench) {
			t := b.T
			b.SendAndSettle("m1")
			b.CLI.Agent(t).Die()
			b.Settle()
			b.Sandbox.Fail(assert.AnError)
			b.SendAndSettle("m2")
			_, head := b.ReadChat()
			assert.Equal(t, agent.HoldSetupFailed, head.Hold)
			assert.Equal(t, 1, b.CLI.Starts(), "no agent starts with the old settings")
		})
	})
	t.Run("the runtime is away for a while", func(t *testing.T) {
		agenttest.InBench(t, func(b *agenttest.Bench) {
			t := b.T
			b.Sandbox.Fail(agent.ErrSandboxUnavailable)
			b.SendAndSettle("m1")
			b.Sandbox.Fail(nil)
			b.Settle()
			assert.Len(t, b.CLI.Messages, 1)
		})
	})
	t.Run("stopped under the agent", func(t *testing.T) {
		agenttest.InBench(t, func(b *agenttest.Bench) {
			t := b.T
			b.SendAndSettle("m1")
			b.Sandbox.Set(agent.SandboxStatus{Available: true})
			b.CLI.Agent(t).Die()
			b.Settle()
			_, head := b.ReadChat()
			assert.Equal(t, agent.HoldSandboxStopped, head.Hold)
			assert.Equal(t, 1, b.CLI.Starts())
		})
	})
	t.Run("stopped by a person", func(t *testing.T) {
		agenttest.InBench(t, func(b *agenttest.Bench) {
			t := b.T
			b.SendAndSettle("m1")
			require.NoError(t, b.PrepareSandboxStop(t.Context(), "s1"))
			rows, head := b.ReadChat()
			assert.Equal(t, agent.ItemInterrupted, rows[1].Kind)
			assert.Equal(t, agent.HoldSandboxStopped, head.Hold)
		})
	})
	t.Run("started again by a person", func(t *testing.T) {
		agenttest.InBench(t, func(b *agenttest.Bench) {
			t := b.T
			require.NoError(t, b.PrepareSandboxStop(t.Context(), "s1"))
			b.Settle()
			assert.Equal(t, agent.HoldSandboxStopped, b.Repository.Stored(t).HoldReason)
			require.NoError(t, b.SandboxStarted(t.Context(), "s1"))
			b.Settle()
			_, head := b.ReadChat()
			assert.Equal(t, agent.HoldNone, head.Hold)
			assert.Equal(t, agent.HoldNone, b.Repository.Stored(t).HoldReason, "also after a restart of Minke")
		})
	})
	t.Run("started again while a message waits", func(t *testing.T) {
		agenttest.InBench(t, func(b *agenttest.Bench) {
			t := b.T
			b.Sandbox.Fail(agent.ErrSandboxStopped)
			b.SendAndSettle("m1")
			b.Sandbox.Fail(nil)
			require.NoError(t, b.SandboxStarted(t.Context(), "s1"))
			b.Settle()
			_, head := b.ReadChat()
			assert.Equal(t, agent.HoldSandboxStopped, head.Hold)
			assert.Empty(t, b.CLI.Messages, "nobody asked to send it")
		})
	})
}

func TestAgentDoesNotStart(t *testing.T) {
	agenttest.InBench(t, func(b *agenttest.Bench) {
		t := b.T
		b.CLI.StartErr = assert.AnError
		b.SendAndSettle("m1")
		rows, head := b.ReadChat()
		assert.Equal(t, agent.StatusNeedsYou, head.Status)
		assert.Equal(t, agent.HoldStartFailed, head.Hold)
		assert.Contains(t, head.Problem.Message, assert.AnError.Error())
		assert.False(t, head.CanContinue, "no turn was cut")
		assert.Equal(t, agent.DeliveryHeld, rows[0].Delivery)
		assert.Equal(t, agent.HoldStartFailed, b.Repository.Stored(t).HoldReason, "known after a restart")

		b.CLI.StartErr = nil
		require.NoError(t, b.Release(t.Context(), "s1"))
		b.Settle()
		assert.Len(t, b.CLI.Messages, 1)
	})
}

func TestOpenElsewhere(t *testing.T) {
	agenttest.InBench(t, func(b *agenttest.Bench) {
		t := b.T
		b.SendAndSettle("m1")
		b.CLI.Agent(t).Say(agent.Entry{ID: "stranger", Kind: agent.EntryUser, Message: &agent.Message{ID: "stranger", Text: "hi"}})
		b.Settle()
		_, head := b.ReadChat()
		assert.Equal(t, agent.HoldOpenElsewhere, head.Hold)
		assert.Equal(t, agent.StatusStopped, head.Status)
	})
}

func TestCloseAndStartAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := agenttest.NewBench(t)
		b.SendAndSettle("m1")
		b.CloseMinke()
		stored := b.Repository.Stored(t)
		assert.Equal(t, agent.HoldMinkeQuit, stored.HoldReason, "the turn was cut")
		assert.Empty(t, stored.RunID)
		assert.ErrorIs(t, b.Send(context.Background(), "s1", agent.Message{ID: "late"}), agent.ErrClosing)

		b.StartMinke()
		assert.Equal(t, agent.HoldMinkeQuit, b.Summary().Hold)
		rows, head := b.ReadChat()
		assert.Len(t, rows, 1)
		assert.True(t, head.CanContinue)
		assert.Equal(t, 1, b.CLI.Starts(), "no agent starts unasked")
		b.CloseMinke()
	})
}

// After kill -9 the agent of the last run may still be at work.
func TestRecoversFromACrash(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := &agenttest.Bench{T: t, Repository: agenttest.NewRepository(), Sandbox: agenttest.NewSandbox(), CLI: agenttest.NewCLI()}
		m1, m2 := agent.Message{ID: "m1"}, agent.Message{ID: "m2"}
		*b.Repository.Sessions["s1"] = agent.StoredSession{
			ConversationID: "c1", RunID: "r", Outbox: []agent.OutboxMessage{{Message: m1}, {Message: m2}},
		}
		b.CLI.Saved = []agent.Entry{{ID: "m1", Kind: agent.EntryUser, Position: 1, Message: &m1}}
		b.CLI.Delivered["m1"], b.CLI.Leftovers, b.CLI.Unfinished = agent.DeliveredUnanswered, true, true
		b.StartMinke()
		b.Settle()

		assert.False(t, b.CLI.Leftovers, "without being asked")
		stored := b.Repository.Stored(t)
		assert.Empty(t, stored.RunID)
		require.Len(t, stored.Outbox, 1, "m1 was delivered")
		assert.Equal(t, agent.HoldMinkeQuit, stored.HoldReason)
		_, head := b.ReadChat()
		assert.True(t, head.CanContinue)

		require.NoError(t, b.Release(t.Context(), "s1"))
		b.Settle()
		assert.Equal(t, []agent.MessageID{"m2"}, b.CLI.Messages)
		b.CloseMinke()
	})
}

func TestModelAndRemoval(t *testing.T) {
	agenttest.InBench(t, func(b *agenttest.Bench) {
		t := b.T
		model, effort := "opus", "low"
		require.NoError(t, b.SetModelAndEffort(t.Context(), "s1", &model, nil))
		require.NoError(t, b.SetModelAndEffort(t.Context(), "s1", nil, &effort))
		b.SendAndSettle("m1")
		running := b.CLI.Agent(t)
		assert.Equal(t, agent.ModelAndEffort{Model: "opus", Effort: "low"}, running.Model)

		require.NoError(t, b.EndSession(t.Context(), "s1"))
		<-running.Gone
		assert.Equal(t, agent.StatusStopped, b.Summary().Status, "it stays on the list until it is deleted")
		assert.ErrorIs(t, b.Send(t.Context(), "s1", agent.Message{ID: "m2"}), agent.ErrNoSession)
		require.NoError(t, b.EndSession(t.Context(), "s1"), "again changes nothing")

		b.ForgetSession("s1")
		assert.Empty(t, b.Summary().ID)
	})
}

func TestOldRowsLeaveMemory(t *testing.T) {
	agenttest.InBench(t, func(b *agenttest.Bench) {
		t := b.T
		b.SendAndSettle("m1")
		running := b.CLI.Agent(t)
		for i := range agent.MaxHistoryRows + 100 {
			running.Say(agent.Entry{ID: string(rune(0x4e00 + i)), Kind: agent.EntryText, Text: "x"})
			time.Sleep(20 * time.Millisecond)
		}
		b.Settle()
		rows, head := b.ReadChat()
		assert.LessOrEqual(t, len(rows), agent.MaxHistoryRows)
		require.NotNil(t, head.Older)
		older, _, err := b.OlderItems(t.Context(), "s1", *head.Older)
		require.NoError(t, err)
		assert.Len(t, older, 200)
		assert.Less(t, older[200-1].Order, rows[0].Order)
	})
}

// A message that does not appear in the history may still be in the agent's input.
func TestMessageIsNotTaken(t *testing.T) {
	wait := func() { time.Sleep(agent.DeliveryTimeout); synctest.Wait() }
	t.Run("at all", func(t *testing.T) {
		agenttest.InBench(t, func(b *agenttest.Bench) {
			t := b.T
			b.CLI.Unread = true
			b.SendAndSettle("m1")
			wait()
			rows, head := b.ReadChat()
			require.Len(t, rows, 1)
			assert.Equal(t, agent.DeliveryFailed, rows[0].Delivery)
			assert.Equal(t, agent.StatusNeedsYou, head.Status)
			select {
			case <-b.CLI.Agent(t).Gone:
			default:
				assert.Fail(t, "the agent could still take it")
			}

			b.CLI.Unread = false
			require.NoError(t, b.Release(t.Context(), "s1"))
			b.Settle()
			rows, _ = b.ReadChat()
			assert.Equal(t, agent.DeliveryDone, rows[0].Delivery)
			assert.Equal(t, 2, b.CLI.Starts())
			assert.Len(t, b.CLI.Messages, 2)
		})
	})
	t.Run("until the agent is stopped", func(t *testing.T) {
		agenttest.InBench(t, func(b *agenttest.Bench) {
			t := b.T
			b.CLI.Unread, b.CLI.ReadsAtEnd = true, true
			b.SendAndSettle("m1")
			wait()
			rows, head := b.ReadChat()
			require.Len(t, rows, 1)
			assert.Equal(t, agent.DeliveryDone, rows[0].Delivery)
			assert.Empty(t, b.Repository.Stored(t).Outbox)
			assert.True(t, head.CanContinue, "its turn was cut")
			assert.Equal(t, agent.HoldTurnFailed, head.Hold)
			require.NotNil(t, head.Problem, "and nobody asked for that")
			assert.Len(t, b.CLI.Messages, 1)
		})
	})
}

func TestCloseDoesNotWaitForAHangingAgent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := agenttest.NewBench(t)
		b.SendAndSettle("m1")
		b.CLI.Hanging = true
		require.NoError(t, b.StopTurn(t.Context(), "s1"))
		synctest.Wait()

		start := time.Now()
		b.CloseMinke()

		assert.Less(t, time.Since(start), time.Second)
		<-b.CLI.Agent(t).Gone
		assert.Equal(t, agent.HoldStopped, b.Repository.Stored(t).HoldReason)
	})
}

func TestAddingASessionAgainKeepsItsStatus(t *testing.T) {
	agenttest.InBench(t, func(b *agenttest.Bench) {
		t := b.T
		b.SendAndSettle("m1")
		require.Equal(t, agent.StatusWorking, b.Summary().Status)

		b.AddSession("s1")

		assert.Equal(t, agent.StatusWorking, b.Summary().Status)
	})
}

// A commit must not catch half an edit, and a message must not wait forever for one.
func TestAgentAndGitTakeTurns(t *testing.T) {
	agenttest.InBench(t, func(b *agenttest.Bench) {
		t := b.T
		endStep, ok := b.Turns.TakeForGit("s1")
		require.True(t, ok)
		b.SendAndSettle("m1")
		assert.Empty(t, b.CLI.Messages, "a Git step runs")

		endStep()
		b.Settle()
		assert.Len(t, b.CLI.Messages, 1)
		_, ok = b.Turns.TakeForGit("s1")
		assert.False(t, ok, "the agent works")

		tasks := 1
		b.CLI.Agent(t).Reports <- agent.Event{BackgroundTasks: &tasks}
		b.CLI.Agent(t).EndTurn(agent.TurnEnd{})
		b.Settle()
		assert.True(t, b.Turns.AgentWorks("s1"), "its background task may still write")
		tasks = 0
		b.CLI.Agent(t).Reports <- agent.Event{BackgroundTasks: &tasks}
		b.Settle()
		endStep, ok = b.Turns.TakeForGit("s1")
		assert.True(t, ok)
		endStep()

		b.SendAndSettle("m2")
		assert.True(t, b.Turns.AgentWorks("s1"))
		b.CLI.Agent(t).Die()
		b.Settle()
		assert.False(t, b.Turns.AgentWorks("s1"), "one that has died has no turn")
	})
}

func TestTellsTheAgentAboutItsWorktreeOnce(t *testing.T) {
	agenttest.InBench(t, func(b *agenttest.Bench) {
		t := b.T
		b.Notes.Set("look again")
		b.SendAndSettle("m1")
		b.CLI.Agent(t).EndTurn(agent.TurnEnd{})
		b.Settle()
		b.SendAndSettle("m2")
		assert.Equal(t, []string{"look again", ""}, b.CLI.NotesSent)
	})
}
