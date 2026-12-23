package chat

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"

	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/chat"
)

func TestExcerptOfAMatch(t *testing.T) {
	excerpt := func(text string) string {
		return toMatch(chat.SearchMatch{Entry: agent.Entry{Text: text}}, "Whale").Text
	}
	assert.Equal(t, "a whale", excerpt("a whale"))
	assert.Contains(t, excerpt(strings.Repeat("x", 1000)+" whale "+strings.Repeat("y", 1000)), "whale")
	// These grow in lower case, so the match seems to be behind the end.
	got := excerpt(strings.Repeat("Ⱥ", 1000) + "whale")
	assert.True(t, utf8.ValidString(got))
	assert.Contains(t, got, "whale")
	assert.Empty(t, excerpt(""))
}
