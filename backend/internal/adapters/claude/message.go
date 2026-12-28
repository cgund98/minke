package claude

import (
	"encoding/json"
	"path"
	"regexp"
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
	return textOf(m) + tag(filesOpen, attachedFiles(m.Attachments), filesClose) + tag(feedbackOpen, m.Feedback, feedbackClose) + note
}

// textOf is the person's own words. A skill is a command at the start; the words that follow
// it are what the CLI calls its arguments. Words that only look like a command get a space
// in front, so the CLI does not run them: that is how it tells text from a command.
func textOf(m agent.Message) string {
	if m.Skill != "" {
		if m.Text == "" {
			return "/" + m.Skill
		}
		return "/" + m.Skill + " " + m.Text
	}
	if looksLikeCommand(m.Text) {
		return " " + m.Text
	}
	return m.Text
}

// looksLikeCommand says whether the CLI would run the text as a command or a skill: it starts
// with a slash and a name, and no other slash comes in the first word. A path does not.
func looksLikeCommand(text string) bool {
	word, _, _ := strings.Cut(text, " ")
	word, _, _ = strings.Cut(word, "\n")
	return commandWord.MatchString(word)
}

var commandWord = regexp.MustCompile(`^/[^\s/]+$`)

// commandLine is how the transcript shows a command that a person typed.
var commandLine = regexp.MustCompile(`(?s)^<command-message>[^<]*</command-message>\n<command-name>/([^<]+)</command-name>(?:\n<command-args>(.*)</command-args>)?$`)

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
	if found := commandLine.FindStringSubmatch(text); found != nil {
		m.Skill = found[1]
		// What follows the name is trimmed, and so the tags lose the blank lines before them.
		text = found[2]
		if strings.HasPrefix(text, "<") {
			text = "\n\n" + text
		}
		defer func() { m.Text = strings.TrimLeft(m.Text, "\n") }()
	} else if rest, ok := strings.CutPrefix(text, " /"); ok && looksLikeCommand("/"+firstWord(rest)) {
		text = text[1:] // The space that composeText added.
	}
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

func firstWord(text string) string {
	word, _, _ := strings.Cut(text, " ")
	word, _, _ = strings.Cut(word, "\n")
	return word
}
