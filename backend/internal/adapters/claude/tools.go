package claude

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"github.com/cgund98/minke/backend/internal/domain/agent"
)

const questionTool = "AskUserQuestion"

// toolInput holds the fields that name what a tool acts on.
type toolInput struct {
	Command      string `json:"command"`
	Description  string `json:"description"`
	FilePath     string `json:"file_path"`
	NotebookPath string `json:"notebook_path"`
	Path         string `json:"path"`
	Pattern      string `json:"pattern"`
	Query        string `json:"query"`
	URL          string `json:"url"`
	Questions    []struct {
		Question    string `json:"question"`
		Header      string `json:"header"`
		MultiSelect bool   `json:"multiSelect"`
		Options     []struct {
			Label       string `json:"label"`
			Description string `json:"description"`
		} `json:"options"`
	} `json:"questions"`
}

func toolCall(id, name string, raw json.RawMessage) (agent.ToolCall, toolInput) {
	var in toolInput
	// Another tool may use a name for something else. Then its title is empty.
	_ = json.Unmarshal(raw, &in)
	call := agent.ToolCall{ID: id, Name: name, Description: in.Description, Kind: agent.ToolOther}
	switch name {
	case "Bash", "PowerShell":
		call.Kind, call.Title = agent.ToolCommand, in.Command
	case "Edit", "MultiEdit", "Write", "NotebookEdit":
		call.Kind, call.Title = agent.ToolEdit, cmp.Or(in.FilePath, in.NotebookPath)
	case "Read":
		call.Kind, call.Title = agent.ToolRead, in.FilePath
	case "Grep", "Glob", "ToolSearch":
		call.Kind, call.Title = agent.ToolSearch, cmp.Or(in.Pattern, in.Query)
	case "WebFetch", "WebSearch":
		call.Kind, call.Title = agent.ToolWeb, cmp.Or(in.URL, in.Query)
	case "Agent", "Task":
		call.Kind, call.Title = agent.ToolAgent, in.Description
	case questionTool:
		call.Kind = agent.ToolQuestion
		if len(in.Questions) > 0 {
			call.Title = in.Questions[0].Question
		}
	}
	return call, in
}

func questions(in toolInput) (list []agent.Question) {
	for _, q := range in.Questions {
		question := agent.Question{Text: q.Question, Header: q.Header, MultiSelect: q.MultiSelect}
		for _, o := range q.Options {
			question.Options = append(question.Options, agent.QuestionOption{Label: o.Label, Description: o.Description})
		}
		list = append(list, question)
	}
	return list
}

// callHash is the same only for exactly the same call. Of a command, what Claude
// words anew each time and how long it may take are left out. In another tool, such
// as one that files an issue, a description can be what counts. A call that cannot
// be read has no hash, so it is always asked about.
func callHash(name string, raw json.RawMessage) string {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var input map[string]any
	if decoder.Decode(&input) != nil {
		return ""
	}
	switch name {
	case "Bash", "PowerShell":
		delete(input, "description")
		delete(input, "timeout")
	}
	canonical, err := json.Marshal([]any{name, input}) // Sorts the keys.
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:])
}
