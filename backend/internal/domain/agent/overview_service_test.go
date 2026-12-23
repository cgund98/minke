package agent_test

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/agent/agenttest"
	"github.com/cgund98/minke/backend/internal/domain/chat"
)

// Every session's changes are on the bus, and each follows the one before.
func TestPublishesEveryChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := agenttest.NewBench(t)
		b.Repository.Add("s2")
		b.AddSession("s2")
		subscription := b.Events.Subscribe()
		defer subscription.Close()
		b.SendAndSettle("m1")
		require.NoError(t, b.SetModelAndEffort(t.Context(), "s2", new("opus"), nil))
		b.CLI.Agent(t).EndTurn(agent.TurnEnd{})
		b.Settle()

		revisions, seen := map[string]uint64{}, map[string]bool{}
		overview := uint64(0)
		for len(subscription.Events()) > 0 {
			switch data := (<-subscription.Events()).Data.(type) {
			case chat.ChangedPayload:
				assert.Equal(t, revisions[data.SessionID], data.Change.PreviousRevision)
				revisions[data.SessionID] = data.Change.Revision
			case agent.OverviewChangedPayload:
				if overview != 0 {
					assert.Equal(t, overview, data.Change.PreviousRevision)
				}
				overview = data.Change.Revision
				for _, row := range data.Change.Rows {
					seen[row.Key+" "+string(row.Value.Session.Status)] = true
				}
			}
		}
		assert.Len(t, revisions, 2)
		assert.True(t, seen["session:s1 working"] && seen["session:s1 idle"], "%v", seen)
		b.CloseMinke()
	})
}

func TestAppWideIssue(t *testing.T) {
	agenttest.InBench(t, func(b *agenttest.Bench) {
		t := b.T
		b.SendAndSettle("m1")
		limit := agent.Problem{Kind: agent.ProblemUsageLimit, Message: "Limit reached", ResetsAt: time.Now().Add(time.Hour)}
		b.CLI.Agent(t).EndTurn(agent.TurnEnd{Problem: &limit})
		b.Settle()
		require.NotNil(t, b.Issue())
		b.SendAndSettle("m2")
		assert.Equal(t, []agent.MessageID{"m1"}, b.CLI.Messages, "it waits")
		_, err := b.RetryIssue("other")
		require.ErrorIs(t, err, agent.ErrNoIssue)

		time.Sleep(time.Hour + time.Minute)
		synctest.Wait()
		assert.Nil(t, b.Issue())
		assert.Equal(t, []agent.MessageID{"m1", "m2"}, b.CLI.Messages, "it goes out once the limit has ended")

		b.CLI.Agent(t).EndTurn(agent.TurnEnd{Problem: &agent.Problem{Kind: agent.ProblemSignedOut}})
		b.Settle()
		cut, err := b.RetryIssue(b.Issue().ID)
		require.NoError(t, err)
		assert.Equal(t, []string{"s1"}, cut, "nothing waits that would start a turn")
		assert.Nil(t, b.Issue())
	})
}
