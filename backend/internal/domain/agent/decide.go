package agent

import "time"

// RequestedState is what people asked for.
type RequestedState struct {
	Closing       bool // Minke is closing, or the session is being deleted.
	StopRequested bool // End the turn. Cleared when none runs.
	Hold          HoldReason
	Outbox        []OutboxMessage
	Model         ModelAndEffort
	// AnsweredRequests are open requests with an answer that was not passed on yet.
	AnsweredRequests []string
}

// ObservedState is what is true, as far as we know.
type ObservedState struct {
	Now time.Time

	StoredHold  HoldReason
	RunIDStored bool
	// LeftoversPossible is true until nothing of an earlier Minke can run.
	LeftoversPossible bool

	HistoryRead bool                         // Since the last agent ended.
	Deliveries  map[MessageID]DeliveryStatus // Of the outbox, at the last read.

	AppWideIssue     bool
	SandboxAvailable bool
	SandboxRunning   bool

	AgentRunning    bool
	TurnRunning     bool
	BackgroundTasks int
	QuietSince      time.Time // Since when no turn runs.
	InterruptedAt   time.Time // When the running turn was asked to end. Zero: it was not.
	Model           ModelAndEffort

	Sent MessageID // Written to this agent, and not yet in the history.
	// NotTaken was written to an agent that was stopped because the message did not
	// appear. The history, read after that, says whether it was taken after all.
	NotTaken   MessageID
	AgentsDied map[MessageID]int
	// Released are messages a person sent again although their delivery is unknown.
	Released map[MessageID]bool
}

// ActionKind is one thing the Supervisor can do.
type ActionKind string

// The actions.
const (
	ActionRest                  ActionKind = "rest"
	ActionSaveHoldReason        ActionKind = "save_hold_reason"
	ActionClearRunID            ActionKind = "clear_run_id"
	ActionStopLeftoverProcesses ActionKind = "stop_leftover_processes"
	ActionReadHistory           ActionKind = "read_history"
	ActionRemoveFromOutbox      ActionKind = "remove_from_outbox"
	ActionMarkMessageFailed     ActionKind = "mark_message_failed"
	ActionStartSandbox          ActionKind = "start_sandbox"
	ActionStartAgent            ActionKind = "start_agent"
	ActionStopAgent             ActionKind = "stop_agent"
	ActionInterruptTurn         ActionKind = "interrupt_turn"
	ActionAnswerRequest         ActionKind = "answer_request"
	ActionSetModelAndEffort     ActionKind = "set_model_and_effort"
	ActionSendMessage           ActionKind = "send_message"
)

// Action is the one thing to do now.
type Action struct {
	Kind      ActionKind
	MessageID MessageID
	RequestID string
	Reason    string
	// LookAgain is when to decide again even if nothing happens. Zero: not needed.
	LookAgain time.Duration
}

const (
	interruptTimeout = 5 * time.Second  // Then the agent is stopped.
	deliveryTimeout  = 10 * time.Second // For a message to appear in the history.
	idleTimeout      = 10 * time.Minute // Then the agent, or the Supervisor, ends.
	maxAgentsDied    = 3
)

// DecideNextAction compares what people asked for with what is true, and names one
// action. It runs after every change, so no rule needs to know what happened
// before. The first rule that matches wins.
func DecideNextAction(requested RequestedState, observed ObservedState) Action {
	if requested.Hold != observed.StoredHold {
		return Action{Kind: ActionSaveHoldReason}
	}
	if observed.RunIDStored && !observed.AgentRunning && !observed.LeftoversPossible {
		return Action{Kind: ActionClearRunID}
	}
	if requested.Closing {
		if observed.AgentRunning {
			return Action{Kind: ActionStopAgent}
		}
		return Action{Kind: ActionRest}
	}
	if observed.LeftoversPossible {
		return Action{Kind: ActionStopLeftoverProcesses}
	}
	// Nothing about delivery is decided before the history was read: what the CLI
	// saved before it died must be known before anything is sent again.
	if !observed.HistoryRead {
		return Action{Kind: ActionReadHistory}
	}
	for _, m := range requested.Outbox {
		if status, ok := observed.Deliveries[m.ID]; ok && status >= DeliveredUnanswered {
			return Action{Kind: ActionRemoveFromOutbox, MessageID: m.ID}
		}
	}
	if requested.Hold == HoldOpenElsewhere {
		if observed.AgentRunning {
			return Action{Kind: ActionStopAgent}
		}
		return Action{Kind: ActionRest}
	}
	if requested.StopRequested && observed.AgentRunning && (observed.TurnRunning || observed.Sent != "") {
		return interrupt(observed)
	}
	if len(requested.AnsweredRequests) > 0 {
		return Action{Kind: ActionAnswerRequest, RequestID: requested.AnsweredRequests[0]}
	}

	next, waiting := firstWaiting(requested.Outbox)
	if !waiting || requested.Hold != HoldNone || observed.AppWideIssue || !observed.SandboxAvailable {
		if !observed.AgentRunning || observed.TurnRunning || observed.BackgroundTasks > 0 || observed.Sent != "" {
			return Action{Kind: ActionRest}
		}
		idle := observed.Now.Sub(observed.QuietSince)
		if idle >= idleTimeout {
			return Action{Kind: ActionStopAgent, Reason: "idle"}
		}
		return Action{Kind: ActionRest, LookAgain: idleTimeout - idle}
	}
	if observed.Sent != "" {
		// Its turn may run for hours; only once that has ended does time count.
		if observed.TurnRunning {
			return Action{Kind: ActionRest}
		}
		quiet := observed.Now.Sub(observed.QuietSince)
		if quiet >= deliveryTimeout {
			// It may still be in the agent's input. Only once the agent is gone can the
			// message be called failed, or it could arrive twice.
			return Action{Kind: ActionStopAgent, MessageID: observed.Sent, Reason: "it did not take the message"}
		}
		return Action{Kind: ActionRest, LookAgain: deliveryTimeout - quiet}
	}
	status, known := observed.Deliveries[next.ID]
	switch {
	case !known: // Added since the last read.
		return Action{Kind: ActionReadHistory}
	case status == DeliveryUnknown && !observed.Released[next.ID]:
		return Action{
			Kind: ActionMarkMessageFailed, MessageID: next.ID,
			Reason: "The agent ended after it had started to work on this. Send it again if it should start over.",
		}
	case observed.NotTaken == next.ID:
		return Action{Kind: ActionMarkMessageFailed, MessageID: next.ID, Reason: "The agent did not take this message."}
	case observed.AgentsDied[next.ID] >= maxAgentsDied:
		return Action{Kind: ActionMarkMessageFailed, MessageID: next.ID, Reason: "The agent ended each time it got this message."}
	case !observed.AgentRunning && !observed.SandboxRunning:
		return Action{Kind: ActionStartSandbox}
	case !observed.AgentRunning:
		return Action{Kind: ActionStartAgent}
	case observed.TurnRunning:
		return interrupt(observed)
	case observed.Model != requested.Model:
		return Action{Kind: ActionSetModelAndEffort}
	}
	return Action{Kind: ActionSendMessage, MessageID: next.ID}
}

// interrupt asks the turn to end, and stops an agent that does not listen.
func interrupt(observed ObservedState) Action {
	if observed.InterruptedAt.IsZero() {
		return Action{Kind: ActionInterruptTurn}
	}
	waited := observed.Now.Sub(observed.InterruptedAt)
	if waited >= interruptTimeout {
		return Action{Kind: ActionStopAgent, Reason: "it did not stop when asked"}
	}
	return Action{Kind: ActionRest, LookAgain: interruptTimeout - waited}
}

// SessionStatus is one word for the state of a session's agent.
type SessionStatus string

// The statuses.
const (
	StatusNeedsYou  SessionStatus = "needs_you"
	StatusWorking   SessionStatus = "working"
	StatusSettingUp SessionStatus = "setting_up"
	StatusIdle      SessionStatus = "idle"
	StatusStopped   SessionStatus = "stopped"
)

// ComputeSessionStatus is never stored, so no session can be stuck on "working".
func ComputeSessionStatus(requested RequestedState, observed ObservedState, live LiveActivity, doing ActionKind) SessionStatus {
	failed := requested.Hold == HoldTurnFailed || requested.Hold == HoldSetupFailed || requested.Hold == HoldStartFailed
	for _, m := range requested.Outbox {
		failed = failed || m.FailureReason != ""
	}
	_, waiting := firstWaiting(requested.Outbox)
	switch {
	case len(live.Requests) > len(requested.AnsweredRequests):
		return StatusNeedsYou
	case observed.TurnRunning:
		return StatusWorking // Also when an earlier message failed: this turn can be stopped.
	case failed:
		return StatusNeedsYou
	case observed.BackgroundTasks > 0, observed.Sent != "":
		return StatusWorking
	case doing == ActionStartSandbox, doing == ActionStartAgent:
		return StatusSettingUp
	case observed.AgentRunning && waiting && requested.Hold == HoldNone && !observed.AppWideIssue:
		return StatusWorking // It is about to get the message.
	case observed.AgentRunning:
		return StatusIdle
	}
	return StatusStopped
}
