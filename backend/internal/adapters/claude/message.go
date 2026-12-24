package claude

import (
	"encoding/json"
	"path"
	"strings"

	"github.com/google/uuid"

	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/attachment"
	"github.com/cgund98/minke/backend/internal/domain/picture"
)

// What Claude gets besides a person's own words stands in tags at the end of the
// message, one JSON value per line, after a sentence if Claude needs one. JSON escapes "<", so no content can end a tag.
const (
	// Without the sentence, Claude opened the first file and ignored the others. A
	// transcript with another sentence would show it as the person's words.
	filesOpen = "\n\n<attached-files>\n" +
		"The user attached these files to this message. Read all of them before you answer.\n"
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
	return m.Text + tag(filesOpen, attachedFiles(m.Attachments), filesClose) + tag(feedbackOpen, m.Feedback, feedbackClose) + note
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
	if rest, files := cutTag[attachedFile](text, filesOpen, filesClose); len(files) > 0 {
		if attachments, ok := attachmentsOf(files); ok {
			text, m.Attachments = rest, attachments
		}
	}
	m.Text = text
	return m
}

// attachedFile is what Claude gets for an attachment. Claude needs only the path. The
// rest is there for the chat, which is read back from Claude's transcript.
type attachedFile struct {
	Path   string          `json:"path"`
	Kind   attachment.Kind `json:"kind"`
	Width  int             `json:"width,omitempty"`
	Height int             `json:"height,omitempty"`
}

func attachedFiles(attachments []attachment.Attachment) []attachedFile {
	files := make([]attachedFile, len(attachments))
	for i, a := range attachments {
		files[i] = attachedFile{Path: a.Path, Kind: a.Kind, Width: a.Width, Height: a.Height}
	}
	return files
}

// attachmentsOf says false when one of the files is no attachment. An agent can write
// into its transcript, so nothing may open these paths: a file is found by its ID.
func attachmentsOf(files []attachedFile) ([]attachment.Attachment, bool) {
	attachments := make([]attachment.Attachment, 0, len(files))
	ids := map[string]bool{}
	for _, file := range files {
		folder, name := path.Split(file.Path)
		id := path.Base(folder)
		if name == "" || uuid.Validate(id) != nil {
			return nil, false
		}
		if ids[id] {
			continue // A window tells them apart by their IDs.
		}
		ids[id] = true
		a := attachment.Attachment{ID: id, Name: name, Kind: attachment.KindFile, Path: file.Path}
		if file.Kind == attachment.KindImage && file.Width > 0 && file.Height > 0 {
			a = a.WithSize(picture.Size{Width: file.Width, Height: file.Height})
		}
		attachments = append(attachments, a)
	}
	return attachments, true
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
