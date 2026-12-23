package agent

import "slices"

// The rules of the outbox. Each function works only on its arguments, and changes
// none of them.

// MaxOutbox is how many messages of a session can wait.
const MaxOutbox = 50

// checkNewMessage says whether a message was accepted before, and if not, whether
// there is room for it.
func checkNewMessage(outbox []OutboxMessage, sent map[MessageID]bool, id MessageID) (known bool, err error) {
	if sent[id] || indexInOutbox(outbox, id) >= 0 {
		return true, nil
	}
	if len(outbox) >= MaxOutbox {
		return false, ErrOutboxFull
	}
	return false, nil
}

// findWithdrawable returns the place of a message that the agent does not have.
func findWithdrawable(outbox []OutboxMessage, sent, id MessageID) (int, error) {
	index := indexInOutbox(outbox, id)
	// A failed message may have reached the agent before; it is not sent again.
	if index < 0 || sent == id {
		return 0, ErrMessageNotWaiting
	}
	return index, nil
}

func indexInOutbox(outbox []OutboxMessage, id MessageID) int {
	return slices.IndexFunc(outbox, func(m OutboxMessage) bool { return m.ID == id })
}

// firstWaiting returns the message to send next. One that failed is skipped.
func firstWaiting(outbox []OutboxMessage) (OutboxMessage, bool) {
	for _, m := range outbox {
		if m.FailureReason == "" {
			return m, true
		}
	}
	return OutboxMessage{}, false
}

func withMessage(outbox []OutboxMessage, m Message) []OutboxMessage {
	if indexInOutbox(outbox, m.ID) >= 0 {
		return outbox
	}
	return append(slices.Clone(outbox), OutboxMessage{Message: m})
}

// withMessageAt puts a message back where it was, or at the end of what is left.
func withMessageAt(outbox []OutboxMessage, index int, m OutboxMessage) []OutboxMessage {
	return slices.Insert(slices.Clone(outbox), min(index, len(outbox)), m)
}

func withoutMessage(outbox []OutboxMessage, id MessageID) []OutboxMessage {
	return slices.DeleteFunc(slices.Clone(outbox), func(m OutboxMessage) bool { return m.ID == id })
}

func withFailure(outbox []OutboxMessage, id MessageID, reason string) []OutboxMessage {
	changed := slices.Clone(outbox)
	if index := indexInOutbox(changed, id); index >= 0 {
		changed[index].FailureReason = reason
	}
	return changed
}

// withoutFailures also returns which messages had failed.
func withoutFailures(outbox []OutboxMessage) (changed []OutboxMessage, failed []MessageID) {
	changed = slices.Clone(outbox)
	for i := range changed {
		if changed[i].FailureReason != "" {
			changed[i].FailureReason = ""
			failed = append(failed, changed[i].ID)
		}
	}
	return changed, failed
}

// describeOutbox says of each message where it is.
func describeOutbox(outbox []OutboxMessage, hold HoldReason, sent MessageID) []WaitingMessage {
	waiting := make([]WaitingMessage, len(outbox))
	for i, m := range outbox {
		waiting[i] = WaitingMessage{Message: m.Message, Delivery: DeliveryWaiting, Reason: m.FailureReason}
		switch {
		case m.FailureReason != "":
			waiting[i].Delivery = DeliveryFailed
		case m.ID == sent:
			waiting[i].Delivery = DeliverySending
		case hold != HoldNone:
			waiting[i].Delivery = DeliveryHeld
		}
	}
	return waiting
}
