// Package agent runs one agent CLI per session and keeps the chat true to what it
// does. The CLI owns the conversation; Minke stores only metadata, and the
// messages that the CLI does not have yet.
package agent

import (
	"errors"
	"time"

	"github.com/cgund98/minke/backend/internal/domain/attachment"
)

type (
	// ConversationID is the CLI's own ID for the conversation, not the session's.
	ConversationID string
	// MessageID is a UUID that the sender chose, and the CLI's ID for the message.
	MessageID string
)

// Message is what a person sends.
type Message struct {
	ID   MessageID `json:"-"`
	Text string    `json:"text,omitempty"`
	// Skill is the name of a skill that the message asks the agent to follow. Text then
	// holds the words that go with it, which may be none.
	Skill string `json:"skill,omitempty"`
	// Attachments are files that the agent can read.
	Attachments []attachment.Attachment `json:"attachments,omitempty"`
	Feedback    []Feedback              `json:"feedback,omitempty"`
	// Continue asks the agent to go on after a turn was cut. It is drawn as a
	// record and not as the person's words.
	Continue bool `json:"continue,omitempty"`
	// Note is what Minke tells the agent besides. It is added when the message is sent,
	// and not shown.
	Note string `json:"-"`
}

// Feedback is one remark or failed check of a code review.
type Feedback struct {
	Kind string `json:"kind"` // comment or check
	From string `json:"from"`
	File string `json:"file,omitempty"`
	Line int    `json:"line,omitempty"`
	Text string `json:"text"`
	// Output is the end of what a failed check wrote.
	Output string `json:"output,omitempty"`
}

// EntryKind is what an Entry holds.
type EntryKind string

// The kinds of entries.
const (
	EntryUser        EntryKind = "user"
	EntryText        EntryKind = "text"
	EntryToolCall    EntryKind = "tool_call"
	EntryToolResult  EntryKind = "tool_result"
	EntryInterrupted EntryKind = "interrupted"
	EntryError       EntryKind = "error"
	EntryCompacted   EntryKind = "compacted"
)

// Entry is one settled part of a conversation. It has the same ID in the stream
// and in the history.
type Entry struct {
	ID   string
	Kind EntryKind
	// Position is the order within the history. It never changes. Entries from the
	// stream have none.
	Position int64
	At       time.Time
	// ModelMessageID joins the entries of one answer of the model.
	ModelMessageID string
	Text           string      // Of a text or an error.
	Message        *Message    // Of a user entry.
	Tool           *ToolCall   // Of a call.
	Result         *ToolResult // Of a result.
	Problem        *Problem    // Of an error.
}

// ToolKind groups the tools of all CLIs by what they do.
type ToolKind string

// The kinds of tools.
const (
	ToolCommand  ToolKind = "command"
	ToolEdit     ToolKind = "edit"
	ToolRead     ToolKind = "read"
	ToolSearch   ToolKind = "search"
	ToolWeb      ToolKind = "web"
	ToolAgent    ToolKind = "agent"
	ToolQuestion ToolKind = "question"
	ToolOther    ToolKind = "other"
)

// ToolCall is something the agent does.
type ToolCall struct {
	ID          string
	Kind        ToolKind
	Name        string // The CLI's name for the tool.
	Title       string // The command, path, or pattern.
	Description string
	// Input is all that was sent, as JSON. Only when one entry was asked for.
	Input string `json:",omitempty"`
}

// ToolResult is how a call ended.
type ToolResult struct {
	CallID          string
	Output          string // At most MaxRowOutput, unless one entry was asked for.
	OutputTruncated bool
	Failed          bool
	Decision        Decision // How it was approved, when a person was asked.
	Added, Removed  int      // Lines, of an edit.
	Created         bool     // The edit made a new file.
	ExitCode        *int     // Of a command. Nil: not known.
	Lines           int      // That a read returned, or a search found.
	Files           int      // That a search found.
	Calls           int      // That a subagent made.
	Background      bool     // A subagent has only started. Output says so, and is not its answer.

	// The rest is only there when one entry was asked for.

	Patch   []PatchHunk  `json:",omitempty"` // Of an edit.
	Excerpt *FileExcerpt `json:",omitempty"` // Of a read.
	Image   string       `json:",omitempty"` // Of a picture that was read, as a data: URL.
}

// PatchHunk is a run of lines that an edit changed. Each starts with a space, '+', or '-'.
type PatchHunk struct {
	Before, After int // The number of the first line, before the edit and after it.
	Lines         []string
}

// FileExcerpt is what a tool read of a file.
type FileExcerpt struct {
	First int // The number of the first line.
	Text  string
}

// CallPlace names a tool call of a conversation.
type CallPlace struct {
	Key string
	// Inside is the call of the subagent that made it. Empty: the agent itself did.
	Inside string
}

// MaxRowOutput is how much of a tool's output a row of the chat carries.
const MaxRowOutput = 4 << 10

// Decision is a person's answer to a request for approval.
type Decision string

// The decisions.
const (
	DecisionDeny            Decision = "deny"
	DecisionAllowOnce       Decision = "allow_once"
	DecisionAllowForSession Decision = "allow_session"
)

// Request is something the agent waits for a person to answer.
type Request struct {
	ID   string
	Tool ToolCall
	// Questions is empty for a request for approval.
	Questions []Question
	// CallHash is the same for the same call, also after a restart.
	CallHash string
}

// Question is one of the agent's own questions.
type Question struct {
	Text        string
	Header      string
	MultiSelect bool
	Options     []QuestionOption
}

// QuestionOption is one proposed answer.
type QuestionOption struct {
	Label       string
	Description string
}

// Answer is a person's answer to a Request.
type Answer struct {
	Decision Decision
	// Answers holds the answer to each question, by its text.
	Answers map[string]string
}

// PartialText is text that the model is writing, in whole.
type PartialText struct {
	ModelMessageID string
	// SettledBefore is how many texts of the same model message had settled when
	// this one began.
	SettledBefore int
	Text          string
}

// ProblemKind groups what goes wrong by what a person can do about it.
type ProblemKind string

// The kinds of problems. The first three concern every session of the account.
const (
	ProblemUsageLimit          ProblemKind = "usage_limit"
	ProblemSignedOut           ProblemKind = "signed_out"
	ProblemOffline             ProblemKind = "offline"
	ProblemBusy                ProblemKind = "busy"
	ProblemConversationTooLong ProblemKind = "conversation_too_long"
	ProblemCrashed             ProblemKind = "crashed"
	ProblemSetup               ProblemKind = "setup"
	ProblemNotInstalled        ProblemKind = "not_installed"
	ProblemHistoryUnreadable   ProblemKind = "history_unreadable"
	ProblemOther               ProblemKind = "other"
)

// Problem is why something did not work.
type Problem struct {
	Kind     ProblemKind
	Message  string
	Output   string    // What the agent wrote before it crashed.
	ResetsAt time.Time // Of a usage limit, when known.
}

// AppWide reports whether the problem concerns every session.
func (p *Problem) AppWide() bool {
	return p != nil && (p.Kind == ProblemUsageLimit || p.Kind == ProblemSignedOut || p.Kind == ProblemOffline)
}

func kindOf(p *Problem) ProblemKind {
	if p == nil {
		return ""
	}
	return p.Kind
}

// AppWideIssue is a Problem of every session. It is shown once, and holds all
// messages until it is solved.
type AppWideIssue struct {
	ID    string
	Since time.Time
	Problem
}

// Retry says that the CLI is trying a request again by itself.
type Retry struct {
	Attempt, MaxAttempts int
	Kind                 ProblemKind // Why it failed. Empty: not known.
	At                   time.Time
}

// ModelAndEffort is the choice for a session. Empty fields leave it to the CLI.
type ModelAndEffort struct {
	Model  string
	Effort string
}

// With returns the choice with the given fields replaced. A nil field stays.
func (m ModelAndEffort) With(model, effort *string) ModelAndEffort {
	if model != nil {
		m.Model = *model
	}
	if effort != nil {
		m.Effort = *effort
	}
	return m
}

// Model is one that people can choose. An empty ID leaves the choice to the CLI.
type Model struct {
	ID          string
	Name        string
	Description string
	Efforts     []string
	Older       bool // There is a newer one of its kind.
}

// ContextUsage is what fills the model's context.
type ContextUsage struct {
	Limit int                `json:"limit"` // In tokens.
	Parts []ContextUsagePart `json:"parts"` // All that is used, and nothing else.
}

// ContextUsagePart is one category of a ContextUsage.
type ContextUsagePart struct {
	Name   string `json:"name"`
	Tokens int    `json:"tokens"`
}

// TurnEnd is how a turn ended.
type TurnEnd struct {
	Interrupted bool
	Problem     *Problem // Nil when it went well.
}

// Event is one thing a running agent reports. Exactly one field is set.
type Event struct {
	Entry            *Entry
	Partial          *PartialText
	TurnBegan        bool
	TurnEnded        *TurnEnd
	Request          *Request
	RequestWithdrawn string // The request's ID.
	Retry            *Retry
	BackgroundTasks  *int
}

// HoldReason is why waiting messages are not sent.
type HoldReason string

// The reasons.
const (
	HoldNone           HoldReason = ""
	HoldStopped        HoldReason = "stopped"         // The person pressed Stop.
	HoldTurnFailed     HoldReason = "turn_failed"     // A turn failed or was cut off.
	HoldSandboxStopped HoldReason = "sandbox_stopped" // By the person or from outside.
	HoldSetupFailed    HoldReason = "setup_failed"    // The sandbox did not come up.
	HoldStartFailed    HoldReason = "start_failed"    // The agent did not start in the sandbox.
	HoldMinkeQuit      HoldReason = "minke_quit"      // Minke quit before they were sent.
	HoldOpenElsewhere  HoldReason = "open_elsewhere"  // Another program writes to the conversation.
)

// Errors of the services.
var (
	ErrNotInstalled      = errors.New("the agent CLI is not installed")
	ErrNoSession         = errors.New("no such session")
	ErrClosing           = errors.New("Minke is closing") //nolint:staticcheck // A name.
	ErrOutboxFull        = errors.New("too many messages are waiting")
	ErrMessageNotWaiting = errors.New("the message is not waiting")
	ErrRequestGone       = errors.New("the agent no longer waits for this answer")
	ErrNoEntry           = errors.New("no such entry")
	ErrNoIssue           = errors.New("no such issue")
)

// AlreadyAnsweredError carries the answer that counted.
type AlreadyAnsweredError struct{ Answer Answer }

func (e *AlreadyAnsweredError) Error() string { return "the request was already answered" }
