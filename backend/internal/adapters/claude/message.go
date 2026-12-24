package claude

import (
	"encoding/json"
	"strings"

	"github.com/cgund98/minke/backend/internal/domain/agent"
)

// What Claude gets besides a person's own words stands in tags at the end of the
// message, one JSON value per line. JSON escapes "<", so no content can end a tag.
const (
	filesOpen     = "\n\n<attached-files>\n"
	filesClose    = "\n</attached-files>"
	feedbackOpen  = "\n\n<review-feedback>\n"
	feedbackClose = "\n</review-feedback>"
	noteOpen      = "\n\n<minke-note>\n"
	noteClose     = "\n</minke-note>"
	continueText  = "<minke-continue>Continue.</minke-continue>"
)

// composeText returns what Claude gets for a message.
func composeText(m agent.Message) string {
	var notes []string
	if m.Note != "" {
		notes = []string{m.Note}
	}
	note := tag(noteOpen, notes, noteClose)
	if m.Continue {
		return continueText + note
	}
	return m.Text + tag(filesOpen, m.Files, filesClose) + tag(feedbackOpen, m.Feedback, feedbackClose) + note
}

func tag[T any](open string, values []T, end string) string {
	if len(values) == 0 {
		return ""
	}
	lines := make([]string, len(values))
	for i, value := range values {
		line, err := json.Marshal(value)
		if err != nil { // Strings and numbers always work.
			panic(err)
		}
		lines[i] = string(line)
	}
	return open + strings.Join(lines, "\n") + end
}

// parseText is the reverse of composeText. Text that only looks like a tag stays
// text.
func parseText(id, text string) *agent.Message {
	m := &agent.Message{ID: agent.MessageID(id)}
	text, notes := cutTag[string](text, noteOpen, noteClose)
	if len(notes) == 1 {
		m.Note = notes[0]
	}
	if text == continueText {
		m.Continue = true
		return m
	}
	text, m.Feedback = cutTag[agent.Feedback](text, feedbackOpen, feedbackClose)
	m.Text, m.Files = cutTag[string](text, filesOpen, filesClose)
	return m
}

func cutTag[T any](text, open, end string) (string, []T) {
	inner, ok := strings.CutSuffix(text, end)
	if !ok {
		return text, nil
	}
	start := strings.LastIndex(inner, open)
	if start < 0 {
		return text, nil
	}
	var values []T
	for line := range strings.SplitSeq(inner[start+len(open):], "\n") {
		var value T
		if json.Unmarshal([]byte(line), &value) != nil {
			return text, nil
		}
		values = append(values, value)
	}
	return text[:start], values
}
