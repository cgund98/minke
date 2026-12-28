package claude

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cgund98/minke/backend/internal/domain/agent"
)

// line is one line of the CLI's output or of a transcript. Both hold the same
// messages, and name a few fields differently.
type line struct {
	Type      string    `json:"type"`
	Subtype   string    `json:"subtype"`
	UUID      string    `json:"uuid"`
	Timestamp time.Time `json:"timestamp"`
	Message   struct {
		ID         string          `json:"id"`
		Model      string          `json:"model"`
		Content    json.RawMessage `json:"content"`
		StopReason string          `json:"stop_reason"`
	} `json:"message"`
	// Error is a word on an assistant line, and an object elsewhere.
	Error json.RawMessage `json:"error"`

	// Of a transcript.
	ParentUUID         string `json:"parentUuid"`
	LogicalParentUUID  string `json:"logicalParentUuid"`
	IsSidechain        bool   `json:"isSidechain"`
	IsMeta             bool   `json:"isMeta"`
	IsCompactSummary   bool   `json:"isCompactSummary"`
	APIErrorStatus     int    `json:"apiErrorStatus"`
	APIError           string `json:"apiError"`
	LeafUUID           string `json:"leafUuid"`
	PromptUUID         string `json:"promptUuid"`
	PermissionDecision struct {
		Decision   string `json:"decision"`
		Source     string `json:"source"`
		GrantScope string `json:"grantScope"`
	} `json:"permissionDecision"`
	Attachment struct {
		Type       string `json:"type"`
		SourceUUID string `json:"source_uuid"`
		// Prompt is text or a list of blocks.
		Prompt json.RawMessage `json:"prompt"`
	} `json:"attachment"`
	ToolUseResult json.RawMessage `json:"toolUseResult"`

	// Of the stream.
	ParentToolUseID     string          `json:"parent_tool_use_id"`
	IsSynthetic         bool            `json:"isSynthetic"`
	StreamToolUseResult json.RawMessage `json:"tool_use_result"`
}

type contentBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
	Source    struct {
		Type      string `json:"type"`
		MediaType string `json:"media_type"`
		Data      string `json:"data"`
	} `json:"source"` // Of an image.
}

// blocks reads content that is either a text or a list.
func blocks(raw json.RawMessage) []contentBlock {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return []contentBlock{{Type: "text", Text: text}}
	}
	var list []contentBlock
	if json.Unmarshal(raw, &list) != nil {
		return nil
	}
	return list
}

// hiddenPrefixes start user lines that the CLI wrote, and not a person.
var hiddenPrefixes = []string{
	"<command-name>", "<command-message>", "<local-command-", "<task-notification>", "<system-reminder>",
	"<bash-input>", "<bash-stdout>", "<bash-stderr>",
}

const interruptedPrefix = "[Request interrupted by user"

// entries returns what a line adds to the chat. With full, outputs are not cut.
//
// The first entry has the line's own UUID, and so our ID for a message we sent.
func (l *line) entries(full bool) []agent.Entry {
	if l.IsSidechain || l.ParentToolUseID != "" || l.IsMeta || l.IsCompactSummary || l.IsSynthetic {
		return nil
	}
	var entries []agent.Entry
	add := func(block int, entry agent.Entry) {
		entry.ID, entry.At = l.UUID, l.Timestamp
		if block > 0 {
			entry.ID = fmt.Sprintf("%s#%d", l.UUID, block)
		}
		entries = append(entries, entry)
	}
	switch {
	case l.UUID == "":
	case l.Type == "system" && l.Subtype == "compact_boundary":
		add(0, agent.Entry{Kind: agent.EntryCompacted})
	case l.Type == "attachment" && l.Attachment.Type == "queued_command" && l.Attachment.SourceUUID != "":
		text := joinText(l.Attachment.Prompt)
		entries = append(entries, agent.Entry{
			ID: l.Attachment.SourceUUID, At: l.Timestamp, Kind: agent.EntryUser, Message: parseText(l.Attachment.SourceUUID, text),
		})
	case l.Type == "assistant":
		if problem := l.problem(); problem != nil {
			add(0, agent.Entry{Kind: agent.EntryError, Text: problem.Message, Problem: problem})
			return entries
		}
		for i, block := range blocks(l.Message.Content) {
			switch {
			case block.Type == "text" && block.Text != "" && l.Message.Model != "<synthetic>":
				add(i, agent.Entry{Kind: agent.EntryText, ModelMessageID: l.Message.ID, Text: block.Text})
			case block.Type == "tool_use":
				call, _ := toolCall(block.ID, block.Name, block.Input)
				if full {
					call.Input = string(block.Input)
				}
				add(i, agent.Entry{Kind: agent.EntryToolCall, ModelMessageID: l.Message.ID, Tool: &call})
			}
		}
	case l.Type == "user":
		var texts []string
		for i, block := range blocks(l.Message.Content) {
			switch block.Type {
			case "tool_result":
				add(i, agent.Entry{Kind: agent.EntryToolResult, Result: l.toolResult(block, full)})
			case "text":
				texts = append(texts, block.Text)
			}
		}
		if text := strings.Join(texts, "\n"); text != "" && len(entries) == 0 {
			switch {
			case strings.HasPrefix(text, interruptedPrefix):
				add(0, agent.Entry{Kind: agent.EntryInterrupted})
			case isSkillCommand(text):
				add(0, agent.Entry{Kind: agent.EntryUser, Message: parseText(l.UUID, text)})
			case !hidden(text):
				add(0, agent.Entry{Kind: agent.EntryUser, Message: parseText(l.UUID, text)})
			}
		}
	}
	return entries
}

// builtinCommands are commands of the CLI itself. They are not a message of a person, and so
// they stay hidden. A command that Minke sent is always a skill: text that only looks like a
// command goes with a space in front.
var builtinCommands = []string{
	"compact", "clear", "help", "init", "model", "config", "cost", "context", "status", "exit", "quit",
	"resume", "login", "logout", "doctor", "memory", "mcp", "permissions", "agents", "hooks", "ide", "vim",
	"review", "rewind", "usage", "export", "add-dir", "bug", "terminal-setup", "output-style", "theme", "plugin",
}

// isSkillCommand says whether the line is the person's use of a skill.
func isSkillCommand(text string) bool {
	found := commandLine.FindStringSubmatch(text)
	return found != nil && !slices.Contains(builtinCommands, found[1])
}

func hidden(text string) bool {
	return slices.ContainsFunc(hiddenPrefixes, func(prefix string) bool { return strings.HasPrefix(text, prefix) })
}

func joinText(raw json.RawMessage) string {
	var parts []string
	for _, block := range blocks(raw) {
		switch block.Type {
		case "text":
			parts = append(parts, block.Text)
		case "image":
			parts = append(parts, "[image]")
		}
	}
	return strings.Join(parts, "\n")
}

func (l *line) toolResult(block contentBlock, full bool) *agent.ToolResult {
	result := &agent.ToolResult{CallID: block.ToolUseID, Failed: block.IsError, Output: joinText(block.Content)}
	if !full && len(result.Output) > agent.MaxRowOutput {
		end := agent.MaxRowOutput
		for !utf8.RuneStart(result.Output[end]) {
			end--
		}
		// Cloned, or the whole output would stay in memory.
		result.Output, result.OutputTruncated = strings.Clone(result.Output[:end]), true
	}
	switch d := l.PermissionDecision; {
	case d.Decision == "reject" && d.Source == "user_reject":
		result.Decision = agent.DecisionDeny
	case d.Decision == "accept" && d.Source == "user_temporary" && d.GrantScope == "session":
		result.Decision = agent.DecisionAllowForSession
	case d.Decision == "accept" && d.Source == "user_temporary":
		result.Decision = agent.DecisionAllowOnce
	}
	raw := l.ToolUseResult
	if raw == nil {
		raw = l.StreamToolUseResult
	}
	if match := exitCode.FindStringSubmatch(result.Output); match != nil && result.Failed {
		if code, err := strconv.Atoi(match[1]); err == nil {
			result.ExitCode = &code
		}
	}
	describeResult(result, raw)
	if full {
		result.Image = image(blocks(block.Content))
	} else {
		result.Patch, result.Excerpt = nil, nil
	}
	return result
}

// exitCode is how the output of a command that failed starts. It says it nowhere else.
var exitCode = regexp.MustCompile(`^Exit code (\d+)(?:\n|$)`)

var imageTypes = []string{"image/png", "image/jpeg", "image/gif", "image/webp"}

func image(list []contentBlock) string {
	for _, block := range list {
		if s := block.Source; block.Type == "image" && s.Type == "base64" && slices.Contains(imageTypes, s.MediaType) {
			return "data:" + s.MediaType + ";base64," + s.Data
		}
	}
	return ""
}

// describeResult adds what the CLI notes about a result besides its text. Each tool has
// a form of its own, and some have texts and lists, which say nothing here.
func describeResult(result *agent.ToolResult, raw json.RawMessage) {
	if len(raw) == 0 || raw[0] != '{' {
		return
	}
	var notes struct {
		Type string `json:"type"`
		// Content is the text of a new file, and something else in other tools.
		Content         json.RawMessage `json:"content"`
		StructuredPatch []struct {
			OldStart int      `json:"oldStart"`
			NewStart int      `json:"newStart"`
			Lines    []string `json:"lines"`
		} `json:"structuredPatch"`
		File struct {
			Content   string `json:"content"`
			NumLines  int    `json:"numLines"`
			StartLine int    `json:"startLine"`
		} `json:"file"`
		NumFiles          int    `json:"numFiles"`
		NumLines          int    `json:"numLines"`
		TotalToolUseCount int    `json:"totalToolUseCount"`
		Status            string `json:"status"`
	}
	if json.Unmarshal(raw, &notes) != nil {
		return
	}
	result.Lines, result.Files, result.Calls = notes.NumLines, notes.NumFiles, notes.TotalToolUseCount
	result.Background = notes.Status == "async_launched"
	if notes.Type == "text" && notes.File.NumLines > 0 {
		result.Lines = notes.File.NumLines
		result.Excerpt = &agent.FileExcerpt{First: max(1, notes.File.StartLine), Text: notes.File.Content}
	}
	for _, hunk := range notes.StructuredPatch {
		result.Patch = append(result.Patch, agent.PatchHunk{Before: hunk.OldStart, After: hunk.NewStart, Lines: hunk.Lines})
	}
	var created string
	if notes.Type == "create" {
		result.Created = true
		if json.Unmarshal(notes.Content, &created) == nil && created != "" {
			lines := strings.Split(strings.TrimSuffix(created, "\n"), "\n")
			for i := range lines {
				lines[i] = "+" + lines[i]
			}
			result.Patch = []agent.PatchHunk{{Before: 1, After: 1, Lines: lines}}
		}
	}
	for _, hunk := range result.Patch {
		for _, text := range hunk.Lines {
			switch {
			case strings.HasPrefix(text, "+"):
				result.Added++
			case strings.HasPrefix(text, "-"):
				result.Removed++
			}
		}
	}
}

// problem returns why a request to the model failed, if this line says that.
func (l *line) problem() *agent.Problem {
	var word string
	if len(l.Error) == 0 || json.Unmarshal(l.Error, &word) != nil || word == "" {
		return nil
	}
	if l.APIError == "connection_failed" {
		word = l.APIError
	}
	return problemOf(word, l.APIErrorStatus, joinText(l.Message.Content))
}

func hasAny(text string, parts ...string) bool {
	return slices.ContainsFunc(parts, func(part string) bool { return strings.Contains(text, part) })
}

func problemOf(word string, status int, text string) *agent.Problem {
	problem := &agent.Problem{Kind: agent.ProblemOther, Message: text}
	lower := strings.ToLower(text)
	switch {
	case word == "authentication_failed", word == "oauth_org_not_allowed", status == 401:
		problem.Kind = agent.ProblemSignedOut
	case word == "billing_error":
		problem.Kind = agent.ProblemUsageLimit
	case strings.Contains(lower, "prompt is too long"):
		problem.Kind = agent.ProblemConversationTooLong
	case word == "connection_failed", hasAny(lower, "unable to connect", "connection refused", "connection error", "enotfound"):
		problem.Kind = agent.ProblemOffline
	case word == "rate_limit", word == "overloaded", status == 429, status >= 500:
		// Of the account only if a reset time is known, which the stream says.
		problem.Kind = agent.ProblemBusy
	}
	if problem.Message == "" {
		problem.Message = "The request to Claude failed (" + word + ")."
	}
	return problem
}
