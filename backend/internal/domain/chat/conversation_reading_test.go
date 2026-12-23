package chat

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/cgund98/minke/backend/internal/domain/agent"
)

func TestNewestMatches(t *testing.T) {
	at := func(id string, minute int) SearchMatch {
		return SearchMatch{SessionID: id, Entry: agent.Entry{At: time.Date(2026, 1, 1, 0, minute, 0, 0, time.UTC)}}
	}
	matches := []SearchMatch{at("old", 1), at("new", 3), at("middle", 2)}
	assert.Equal(t, []SearchMatch{matches[1], matches[2]}, newestMatches(matches, 2))
	assert.Len(t, newestMatches(matches, 9), 3)
}
