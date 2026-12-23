package agent

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func outboxOf(ids ...MessageID) (outbox []OutboxMessage) {
	for _, id := range ids {
		outbox = append(outbox, OutboxMessage{Message: Message{ID: id}})
	}
	return outbox
}

func TestCheckNewMessage(t *testing.T) {
	var full []OutboxMessage
	for i := range MaxOutbox {
		full = append(full, outboxOf(MessageID(strconv.Itoa(i)))...)
	}
	for name, test := range map[string]struct {
		outbox []OutboxMessage
		sent   map[MessageID]bool
		id     MessageID
		known  bool
		err    error
	}{
		"new":                    {outbox: outboxOf("a"), id: "b"},
		"waits already":          {outbox: outboxOf("a"), id: "a", known: true},
		"was sent":               {sent: map[MessageID]bool{"a": true}, id: "a", known: true},
		"no room":                {outbox: full, id: "b", err: ErrOutboxFull},
		"no room, but it is one": {outbox: full, id: "0", known: true},
	} {
		t.Run(name, func(t *testing.T) {
			known, err := checkNewMessage(test.outbox, test.sent, test.id)
			assert.Equal(t, test.known, known)
			assert.ErrorIs(t, err, test.err)
		})
	}
}

func TestFindWithdrawable(t *testing.T) {
	index, err := findWithdrawable(outboxOf("a", "b"), "a", "b")
	require.NoError(t, err)
	assert.Equal(t, 1, index)
	_, err = findWithdrawable(outboxOf("a", "b"), "a", "a")
	require.ErrorIs(t, err, ErrMessageNotWaiting, "the agent has it")
	_, err = findWithdrawable(outboxOf("a"), "", "c")
	require.ErrorIs(t, err, ErrMessageNotWaiting)
}

func TestChangeOutbox(t *testing.T) {
	before := outboxOf("a", "b", "c")
	assert.Equal(t, outboxOf("a", "c"), withoutMessage(before, "b"))
	assert.Equal(t, outboxOf("a", "b", "c", "d"), withMessage(before, Message{ID: "d"}))
	assert.Equal(t, before, withMessage(before, Message{ID: "b"}), "it is there")
	assert.Equal(t, before, withMessageAt(outboxOf("a", "c"), 1, before[1]))
	assert.Equal(t, outboxOf("a", "c"), withMessageAt(outboxOf("a"), 2, before[2]), "others left meanwhile")

	failed := withFailure(before, "a", "no")
	next, waiting := firstWaiting(failed)
	assert.True(t, waiting)
	assert.Equal(t, MessageID("b"), next.ID)
	again, ids := withoutFailures(failed)
	assert.Equal(t, before, again)
	assert.Equal(t, []MessageID{"a"}, ids)
	assert.Equal(t, "no", failed[0].FailureReason, "the arguments stay as they were")
	assert.Equal(t, outboxOf("a", "b", "c"), before, "the arguments stay as they were")
}

func TestDescribeOutbox(t *testing.T) {
	outbox := withFailure(outboxOf("failed", "sent", "waiting"), "failed", "no")
	deliveries := func(hold HoldReason) (found []Delivery) {
		for _, m := range describeOutbox(outbox, hold, "sent") {
			found = append(found, m.Delivery)
		}
		return found
	}
	assert.Equal(t, []Delivery{DeliveryFailed, DeliverySending, DeliveryWaiting}, deliveries(HoldNone))
	assert.Equal(t, []Delivery{DeliveryFailed, DeliverySending, DeliveryHeld}, deliveries(HoldStopped))
}
