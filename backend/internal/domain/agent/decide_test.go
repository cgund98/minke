package agent

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestDecideNextAction(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	waiting := []OutboxMessage{{Message: Message{ID: "m1"}}}
	// ready is a running, idle agent with one message to send. Each case changes it.
	tests := map[string]struct {
		change func(r *RequestedState, o *ObservedState)
		want   Action
	}{
		"send": {func(*RequestedState, *ObservedState) {}, Action{Kind: ActionSendMessage, MessageID: "m1"}},
		"a hold is stored first": {
			func(r *RequestedState, _ *ObservedState) { r.Hold, r.Closing = HoldMinkeQuit, true },
			Action{Kind: ActionSaveHoldReason},
		},
		"closing stops the agent": {
			func(r *RequestedState, _ *ObservedState) { r.Closing = true },
			Action{Kind: ActionStopAgent},
		},
		"leftovers come before anything is read or sent": {
			func(_ *RequestedState, o *ObservedState) {
				o.LeftoversPossible, o.RunIDStored, o.AgentRunning, o.HistoryRead = true, true, false, false
			},
			Action{Kind: ActionStopLeftoverProcesses},
		},
		"the history is read before anything is sent": {
			func(_ *RequestedState, o *ObservedState) { o.HistoryRead, o.AgentRunning = false, false },
			Action{Kind: ActionReadHistory},
		},
		"a message that the history does not know about yet": {
			func(_ *RequestedState, o *ObservedState) { o.Deliveries = nil },
			Action{Kind: ActionReadHistory},
		},
		"a delivered message is never sent again": {
			func(_ *RequestedState, o *ObservedState) { o.Deliveries["m1"] = DeliveredUnanswered },
			Action{Kind: ActionRemoveFromOutbox, MessageID: "m1"},
		},
		"a delivered message leaves the outbox in spite of a hold": {
			func(r *RequestedState, o *ObservedState) {
				r.Hold, o.StoredHold = HoldStopped, HoldStopped
				o.Deliveries["m1"] = DeliveredAnswered
			},
			Action{Kind: ActionRemoveFromOutbox, MessageID: "m1"},
		},
		"no sandbox": {
			func(_ *RequestedState, o *ObservedState) { o.AgentRunning, o.SandboxRunning = false, false },
			Action{Kind: ActionStartSandbox},
		},
		"no agent": {
			func(_ *RequestedState, o *ObservedState) { o.AgentRunning = false },
			Action{Kind: ActionStartAgent},
		},
		"a running turn is interrupted for the message": {
			func(_ *RequestedState, o *ObservedState) { o.TurnRunning = true },
			Action{Kind: ActionInterruptTurn},
		},
		"an interrupted turn gets time": {
			func(_ *RequestedState, o *ObservedState) {
				o.TurnRunning, o.InterruptedAt = true, now.Add(-time.Second)
			},
			Action{Kind: ActionRest, LookAgain: 4 * time.Second},
		},
		"an agent that does not listen is stopped": {
			func(_ *RequestedState, o *ObservedState) {
				o.TurnRunning, o.InterruptedAt = true, now.Add(-time.Minute)
			},
			Action{Kind: ActionStopAgent, Reason: "it did not stop when asked"},
		},
		"the model is set before the message": {
			func(r *RequestedState, _ *ObservedState) { r.Model.Model = "opus" },
			Action{Kind: ActionSetModelAndEffort},
		},
		"an issue of the account holds it": {
			func(_ *RequestedState, o *ObservedState) { o.AppWideIssue = true },
			Action{Kind: ActionRest, LookAgain: idleTimeout},
		},
		"an answer goes before the next message": {
			func(r *RequestedState, _ *ObservedState) { r.AnsweredRequests = []string{"r1"} },
			Action{Kind: ActionAnswerRequest, RequestID: "r1"},
		},
		"a sent message is waited for": {
			func(_ *RequestedState, o *ObservedState) { o.Sent = "m1" },
			Action{Kind: ActionRest, LookAgain: deliveryTimeout},
		},
		"a sent message that never appears": {
			func(_ *RequestedState, o *ObservedState) { o.Sent, o.QuietSince = "m1", now.Add(-time.Minute) },
			Action{Kind: ActionStopAgent, MessageID: "m1", Reason: "it did not take the message"},
		},
		"a message that an agent did not take before it was stopped": {
			func(_ *RequestedState, o *ObservedState) { o.NotTaken, o.AgentRunning = "m1", false },
			Action{Kind: ActionMarkMessageFailed, MessageID: "m1", Reason: "The agent did not take this message."},
		},
		"a message that an agent took while it was stopped": {
			func(_ *RequestedState, o *ObservedState) {
				o.NotTaken, o.AgentRunning, o.Deliveries["m1"] = "m1", false, DeliveredUnanswered
			},
			Action{Kind: ActionRemoveFromOutbox, MessageID: "m1"},
		},
		"a message that ends the agent each time": {
			func(_ *RequestedState, o *ObservedState) { o.AgentsDied = map[MessageID]int{"m1": 3} },
			Action{Kind: ActionMarkMessageFailed, MessageID: "m1", Reason: "The agent ended each time it got this message."},
		},
		"a released message of unknown delivery": {
			func(_ *RequestedState, o *ObservedState) {
				o.Deliveries["m1"] = DeliveryUnknown
				o.Released = map[MessageID]bool{"m1": true}
			},
			Action{Kind: ActionSendMessage, MessageID: "m1"},
		},
		"another program writes to the conversation": {
			func(r *RequestedState, o *ObservedState) {
				r.Hold, o.StoredHold, o.TurnRunning = HoldOpenElsewhere, HoldOpenElsewhere, true
			},
			Action{Kind: ActionStopAgent},
		},
		"idle for long": {
			func(r *RequestedState, o *ObservedState) { r.Outbox, o.QuietSince = nil, now.Add(-idleTimeout) },
			Action{Kind: ActionStopAgent, Reason: "idle"},
		},
		"background tasks keep the agent": {
			func(r *RequestedState, o *ObservedState) {
				r.Outbox, o.BackgroundTasks, o.QuietSince = nil, 1, now.Add(-idleTimeout)
			},
			Action{Kind: ActionRest},
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			requested := RequestedState{Outbox: waiting}
			observed := ObservedState{
				Now: now, QuietSince: now, HistoryRead: true, SandboxAvailable: true, SandboxRunning: true,
				AgentRunning: true, Deliveries: map[MessageID]DeliveryStatus{"m1": NotDelivered},
			}
			test.change(&requested, &observed)
			assert.Equal(t, test.want, DecideNextAction(requested, observed))
		})
	}

	t.Run("a message of unknown delivery is not sent again unasked", func(t *testing.T) {
		got := DecideNextAction(RequestedState{Outbox: waiting}, ObservedState{
			HistoryRead: true, SandboxAvailable: true, Deliveries: map[MessageID]DeliveryStatus{"m1": DeliveryUnknown},
		})
		assert.Equal(t, ActionMarkMessageFailed, got.Kind)
	})
}

func TestComputeSessionStatusWithAFailedMessage(t *testing.T) {
	requested := RequestedState{Outbox: []OutboxMessage{{FailureReason: "no"}}}
	assert.Equal(t, StatusNeedsYou, ComputeSessionStatus(requested, ObservedState{AgentRunning: true}, LiveActivity{}, ""))
	running := ObservedState{AgentRunning: true, TurnRunning: true}
	assert.Equal(t, StatusWorking, ComputeSessionStatus(requested, running, LiveActivity{}, ""), "a later turn can be stopped")
	asking := LiveActivity{Requests: []Request{{ID: "r"}}}
	assert.Equal(t, StatusNeedsYou, ComputeSessionStatus(requested, running, asking, ""))
}
