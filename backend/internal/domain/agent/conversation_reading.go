package agent

import "slices"

// Reading conversations. Each function gets what it reads from as an argument.

// pageSize is how many entries a chat opens with.
const pageSize = 200

// Older returns where the page before this one ends. Nil: there is none.
func (p HistoryPage) Older() *PageCursor {
	if !p.HasOlder {
		return nil
	}
	return &p.Start
}

// writtenElsewhere reports whether the conversation has a message after a position
// that is not one of ours.
func writtenElsewhere(entries []Entry, after int64, sent map[MessageID]bool) bool {
	for _, entry := range slices.Backward(entries) {
		if entry.Position <= after {
			return false
		}
		if entry.Kind == EntryUser && !sent[MessageID(entry.ID)] {
			return true
		}
	}
	return false
}
