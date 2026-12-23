package agent

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestWrittenElsewhere(t *testing.T) {
	entries := []Entry{
		{ID: "old", Kind: EntryUser, Position: 1}, {ID: "ours", Kind: EntryUser, Position: 2}, {ID: "text", Kind: EntryText, Position: 3},
	}
	ours := map[MessageID]bool{"ours": true}
	assert.False(t, writtenElsewhere(entries, 1, ours), "it was there before the agent started")
	assert.True(t, writtenElsewhere(entries, 0, ours))
	assert.True(t, writtenElsewhere(entries, 1, nil))
}
