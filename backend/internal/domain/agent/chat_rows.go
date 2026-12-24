package agent

import (
	"cmp"
	"time"
)

// Head is a session's state: the last row of its chat.
type Head struct {
	Status   SessionStatus
	Since    time.Time
	Activity string // While it works or is set up.
	Requests []Request
	Retry    *Retry
	Hold     HoldReason
	Problem  *Problem
	// CanContinue offers to go on with a turn that was cut.
	CanContinue    bool
	ModelAndEffort ModelAndEffort
	// ContextUsage is as the agent said last. Nil: it has not said it yet.
	ContextUsage *ContextUsage
	// Older is where the page before the first row ends. Nil: there is none.
	Older *PageCursor
}

// ChatRow is one row of a chat: an item, or the head.
type ChatRow struct {
	Item *ChatItem
	Head *Head
}

func buildChatRows(items []ChatItem, head Head) []Row[ChatRow] {
	rows := make([]Row[ChatRow], 0, len(items)+1)
	for i := range items {
		rows = append(rows, Row[ChatRow]{Key: items[i].Key, Order: items[i].Order, Value: ChatRow{Item: &items[i]}})
	}
	return append(rows, Row[ChatRow]{Key: HeadKey, Order: headOrder, Value: ChatRow{Head: &head}})
}

// describeProgress says what a session does while it works or is set up.
func describeProgress(status SessionStatus, doing ActionKind, items []ChatItem, sandboxStage string) string {
	switch {
	case status == StatusWorking:
		return describeActivity(items)
	case doing == ActionStartAgent:
		return "Starting the agent"
	case doing == ActionStartSandbox:
		return cmp.Or(sandboxStage, "Starting the sandbox")
	}
	return ""
}

// canContinue reports whether the last turn was cut and nothing runs now.
func canContinue(observed ObservedState, page HistoryPage, problem *Problem) bool {
	if observed.TurnRunning || observed.Sent != "" {
		return false
	}
	cut := observed.HistoryRead && !observed.AgentRunning && page.TurnUnfinished
	failed := problem != nil && problem.Kind != ProblemSetup && problem.Kind != ProblemNotInstalled && len(page.Entries) > 0
	return cut || failed
}
