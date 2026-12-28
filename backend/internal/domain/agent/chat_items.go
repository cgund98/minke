package agent

import (
	"fmt"
	"slices"
	"time"
)

// Where the rows of each source start. All stay below 2^53, which a JavaScript
// number holds exactly.
const (
	liveOrder    = int64(1) << 50
	partialOrder = int64(1)<<51 - 1
	outboxOrder  = int64(1) << 51
	headOrder    = int64(1) << 52
)

// HeadKey is the key of the row with the session's state. It is always the last.
const HeadKey = "head"

// ItemKind is what a row of the chat shows.
type ItemKind string

// The kinds of rows.
const (
	ItemUser        ItemKind = "user"
	ItemText        ItemKind = "text"
	ItemTool        ItemKind = "tool"
	ItemError       ItemKind = "error"
	ItemInterrupted ItemKind = "interrupted"
	ItemContinued   ItemKind = "continued"
	ItemCompacted   ItemKind = "compacted"
)

// Delivery is where a waiting message is.
type Delivery string

// The states. A message that the agent has is DeliveryDone.
const (
	DeliveryDone    Delivery = ""
	DeliveryWaiting Delivery = "waiting"
	DeliverySending Delivery = "sending"
	DeliveryHeld    Delivery = "held"
	DeliveryFailed  Delivery = "failed"
)

// ChatItem is one row of the chat.
type ChatItem struct {
	Key      string // Stable from first sight to the end, except for text being written.
	Order    int64
	Kind     ItemKind
	At       time.Time
	EndedAt  time.Time // Of a tool that has ended.
	Text     string
	Message  *Message
	Delivery Delivery
	Reason   string // Why a message failed.
	// Open is true for text that is being written and for a tool that runs.
	Open    bool
	Tool    *ToolCall
	Result  *ToolResult
	Problem *Problem
	// Decision is how a person approved the tool.
	Decision Decision
}

// LiveActivity is what the stream has shown and the history does not have yet. It
// belongs to one running agent and is dropped with it: what the CLI did not save,
// it does not remember either.
type LiveActivity struct {
	Settled         []Entry // Positions count from liveOrder, and stay when others go.
	Partial         *PartialText
	Requests        []Request
	Decisions       map[string]Decision // By the call's ID.
	TurnRunning     bool
	Retry           *Retry
	BackgroundTasks int
}

// WaitingMessage is a message of the outbox with its state.
type WaitingMessage struct {
	Message
	Delivery Delivery
	Reason   string
}

// BuildChatItems computes the chat. By ID, the history wins: an entry in both is
// drawn once, from the history. So it does not matter which source was read first.
func BuildChatItems(history HistoryPage, live LiveActivity, outbox []WaitingMessage) []ChatItem {
	entries := slices.Clone(history.Entries)
	known := make(map[string]bool, len(entries))
	for _, entry := range entries {
		known[entry.ID] = true
	}
	for _, entry := range live.Settled {
		if !known[entry.ID] {
			known[entry.ID] = true
			entries = append(entries, entry)
		}
	}

	results := map[string]Entry{}
	calls := map[string]bool{}
	texts := map[string]int{} // Settled, by model message.
	lastUser := -1
	for i, entry := range entries {
		switch entry.Kind {
		case EntryToolResult:
			results[entry.Result.CallID] = entry
		case EntryToolCall:
			calls[entry.Tool.ID] = true
		case EntryText:
			texts[entry.ModelMessageID]++
		case EntryUser:
			lastUser = i
		}
	}

	items := make([]ChatItem, 0, len(entries)+len(outbox)+1)
	for i, entry := range entries {
		item := ChatItem{Key: entry.ID, Order: entry.Position, At: entry.At, Text: entry.Text}
		switch entry.Kind {
		case EntryUser:
			item.Kind, item.Message = ItemUser, entry.Message
			if entry.Message.Continue {
				item.Kind, item.Message = ItemContinued, nil
			}
		case EntryText:
			item.Kind = ItemText
		case EntryToolCall:
			item.Kind, item.Key, item.Tool = ItemTool, entry.Tool.ID, entry.Tool
			item.Decision = live.Decisions[entry.Tool.ID]
			if end, ok := results[entry.Tool.ID]; ok {
				item.Result, item.EndedAt = end.Result, end.At
				if item.Decision == "" {
					item.Decision = end.Result.Decision
				}
			} else {
				// It runs, or its turn was cut off long ago.
				item.Open = live.TurnRunning && i > lastUser
			}
		case EntryInterrupted:
			if betweenMessages(entries, i) {
				continue // A quick second message, not somebody who pressed Stop.
			}
			item.Kind = ItemInterrupted
		case EntryError:
			item.Kind, item.Problem = ItemError, entry.Problem
		case EntryCompacted:
			item.Kind = ItemCompacted
		default: // A result is drawn with its call.
			continue
		}
		items = append(items, item)
	}
	if p := live.Partial; p != nil && p.Text != "" && texts[p.ModelMessageID] <= p.SettledBefore {
		items = append(items, ChatItem{
			Key: "partial:" + p.ModelMessageID, Order: partialOrder, Kind: ItemText, Text: p.Text, Open: true,
		})
	}
	for i, waiting := range outbox {
		if known[string(waiting.ID)] {
			continue // It leaves the outbox when the history has it; the row changes now.
		}
		item := ChatItem{
			Key: string(waiting.ID), Order: outboxOrder + int64(i), Kind: ItemUser,
			Message: &waiting.Message, Delivery: waiting.Delivery, Reason: waiting.Reason,
		}
		if waiting.Continue {
			item.Kind, item.Message = ItemContinued, nil
		}
		items = append(items, item)
	}
	return items
}

func betweenMessages(entries []Entry, i int) bool {
	return i > 0 && entries[i-1].Kind == EntryUser &&
		i+1 < len(entries) && entries[i+1].Kind == EntryUser
}

// withoutSaved drops the entries that the history has. BuildChatItems gives the
// same before and after.
func (l LiveActivity) withoutSaved(history HistoryPage) []Entry {
	saved := make(map[string]bool, len(history.Entries))
	for _, entry := range history.Entries {
		saved[entry.ID] = true
	}
	return slices.DeleteFunc(slices.Clone(l.Settled), func(entry Entry) bool { return saved[entry.ID] })
}

// describeActivity says what a working agent does, from its newest running tool.
func describeActivity(items []ChatItem) string {
	for i, item := range slices.Backward(items) {
		switch {
		case item.Kind == ItemTool && item.Open:
			return describeTool(*item.Tool)
		case item.Kind == ItemText && item.Open:
			return "Writing"
		case item.Kind == ItemUser && item.Message != nil && item.Message.Skill != "" && i == len(items)-1:
			// Nothing came after the message yet: the skill is what the agent starts with.
			return "Following " + item.Message.Skill
		}
	}
	return "Thinking"
}

func describeTool(tool ToolCall) string {
	verb := map[ToolKind]string{
		ToolCommand: "Running", ToolEdit: "Editing", ToolRead: "Reading",
		ToolSearch: "Searching for", ToolWeb: "Looking up", ToolQuestion: "Asking",
	}[tool.Kind]
	switch {
	case verb == "" && tool.Description != "":
		return tool.Description
	case verb == "":
		return "Using " + tool.Name
	case tool.Title == "":
		return verb
	}
	return fmt.Sprintf("%s `%s`", verb, tool.Title)
}
