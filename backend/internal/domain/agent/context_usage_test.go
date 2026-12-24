package agent_test

import (
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/agent/agenttest"
)

func TestContextUsage(t *testing.T) {
	agenttest.InBench(t, func(b *agenttest.Bench) {
		t := b.T
		used := func() int {
			_, head := b.ReadChat()
			require.NotNil(t, head.ContextUsage)
			return head.ContextUsage.Parts[0].Tokens
		}
		_, head := b.ReadChat()
		assert.Nil(t, head.ContextUsage)

		b.SendAndSettle("m1")
		assert.Equal(t, 10, used(), "it is known during the turn")

		// A turn asks now and then, however much happens in it.
		before := b.CLI.ContextQuestions
		for i := range 20 {
			b.CLI.Agent(t).Say(agent.Entry{ID: fmt.Sprint("e", i), Kind: agent.EntryText, ModelMessageID: "x", Text: "Hi"})
			time.Sleep(500 * time.Millisecond)
		}
		synctest.Wait()
		assert.InDelta(t, 2, b.CLI.ContextQuestions-before, 1)

		b.SendAndSettle("m2")
		b.CLI.Agent(t).EndTurn(agent.TurnEnd{})
		b.Settle()
		assert.Equal(t, 20, used())
		assert.Equal(t, 20, b.Repository.Stored(t).ContextUsage.Parts[0].Tokens)

		b.CloseMinke()
		b.StartMinke()
		assert.Equal(t, 20, used(), "it is known without an agent")
		assert.Equal(t, 1, b.CLI.Starts())
	})
}

// An agent that does not say it holds up neither the chat nor the end.
func TestContextUsageIsNoHindrance(t *testing.T) {
	agenttest.InBench(t, func(b *agenttest.Bench) {
		t := b.T
		b.CLI.HidesContext = true
		b.SendAndSettle("m1")
		require.NoError(t, b.StopTurn(t.Context(), "s1"))
		synctest.Wait()
		_, head := b.ReadChat()
		assert.Equal(t, agent.StatusIdle, head.Status, "Stop is heard")
		assert.Nil(t, head.ContextUsage)
		assert.Nil(t, head.Problem)

		b.SendAndSettle("m2")
		began := time.Now()
		b.CloseMinke()
		assert.Less(t, time.Since(began), 2*time.Second)
		b.StartMinke()
	})
}

func TestContextUsageAtTheEndOfATurn(t *testing.T) {
	agenttest.InBench(t, func(b *agenttest.Bench) {
		t := b.T
		b.SendAndSettle("m1")
		b.CLI.Change(func(c *agenttest.CLI) { c.ExtraContext = 5 })
		b.CLI.Agent(t).EndTurn(agent.TurnEnd{})
		_, head := b.ReadChat() // No time has passed, so this is no question of the turn itself.
		assert.Equal(t, 15, head.ContextUsage.Parts[0].Tokens)
	})
}

func TestContextUsageOfAnotherModel(t *testing.T) {
	agenttest.InBench(t, func(b *agenttest.Bench) {
		t := b.T
		b.SendAndSettle("m1")
		b.CLI.Agent(t).EndTurn(agent.TurnEnd{})
		_, head := b.ReadChat()
		assert.Equal(t, 100, head.ContextUsage.Limit)

		require.NoError(t, b.SetModelAndEffort(t.Context(), "s1", new("large"), nil))
		b.SendAndSettle("m2") // Before the turn itself may ask again.
		_, head = b.ReadChat()
		assert.Equal(t, 200, head.ContextUsage.Limit)
	})
}

func TestContextUsageIsForgottenWithItsConversation(t *testing.T) {
	agenttest.InBench(t, func(b *agenttest.Bench) {
		t := b.T
		b.SendAndSettle("m1")
		b.CloseMinke()
		b.CLI.Conversation, b.CLI.HidesContext = "c2", true
		b.StartMinke()
		_, head := b.ReadChat()
		require.NotNil(t, head.ContextUsage)

		b.SendAndSettle("m2")
		_, head = b.ReadChat()
		assert.Nil(t, head.ContextUsage)
		assert.Nil(t, b.Repository.Stored(t).ContextUsage)
	})
}

func TestContextUsageIsAskedAgain(t *testing.T) {
	agenttest.InBench(t, func(b *agenttest.Bench) {
		t := b.T
		b.CLI.HidesContext = true
		b.SendAndSettle("m1")
		for i := range 60 {
			b.CLI.Agent(t).Say(agent.Entry{ID: fmt.Sprint("e", i), Kind: agent.EntryText, ModelMessageID: "x", Text: "Hi"})
			time.Sleep(time.Second)
		}
		synctest.Wait()
		assert.Equal(t, 3, b.CLI.ContextQuestions, "nor is one that works")
		b.CLI.Agent(t).EndTurn(agent.TurnEnd{})
		time.Sleep(time.Minute)
		synctest.Wait()
		given := b.CLI.ContextQuestions
		assert.Equal(t, 6, given)
		time.Sleep(5 * time.Minute)
		synctest.Wait()
		assert.Equal(t, given, b.CLI.ContextQuestions, "an idle agent is not asked forever")

		b.SendAndSettle("m2")
		b.CLI.Agent(t).EndTurn(agent.TurnEnd{})
		b.Settle()
		b.CLI.Change(func(c *agenttest.CLI) { c.HidesContext = false })
		time.Sleep(time.Minute)
		_, head := b.ReadChat()
		require.NotNil(t, head.ContextUsage)
		assert.Equal(t, 20, head.ContextUsage.Parts[0].Tokens)
	})
}
