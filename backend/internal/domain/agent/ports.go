package agent

import (
	"context"
	"errors"
	"time"
)

// Runtime is one kind of agent CLI. One value serves every session.
type Runtime interface {
	Name() string
	// Models returns what people can choose from. They are the same for every session.
	Models() []Model
	// NewHistory returns a reader of the session's conversation. With an empty id it is
	// empty.
	NewHistory(sessionID string, id ConversationID) ConversationHistory
	// Start resumes the conversation, or begins a new one when the ID is empty or
	// can no longer be used. RunningAgent.ConversationID says which.
	Start(ctx context.Context, options StartOptions) (RunningAgent, error)
	// Ask returns the answer to one question outside every conversation. The agent has no
	// tools, and nothing of it is kept. The session's sandbox has to run. When there is
	// no answer, that is an *AnswerError or ErrNotInstalled.
	Ask(ctx context.Context, q OneOffQuestion) (string, error)
	// StopLeftoverProcesses returns when nothing that an earlier Minke started in
	// the session runs any more.
	StopLeftoverProcesses(ctx context.Context, sessionID string) error
}

// OneOffQuestion is for Runtime.Ask.
type OneOffQuestion struct {
	SessionID    string
	Instructions string // What to do with the text.
	Text         string
}

// AnswerError is why the agent did not answer a OneOffQuestion, for people.
type AnswerError struct{ Message string }

func (e *AnswerError) Error() string { return e.Message }

// StartOptions says what to start.
type StartOptions struct {
	SessionID      string
	ConversationID ConversationID
	RunID          string // Names the process.
}

// ErrBranchChanged means that the conversation no longer passes through a cursor.
var ErrBranchChanged = errors.New("the conversation went on from an earlier entry")

// PageCursor is a place in the history: the first entry of a page.
type PageCursor struct {
	Position int64
	EntryID  string
}

// HistoryPage is a run of entries, oldest first. It is never cut inside a model
// message, or between a call and its result.
type HistoryPage struct {
	Entries  []Entry
	Start    PageCursor
	HasOlder bool
	// TurnUnfinished is true when the conversation ends inside a turn. If no agent
	// runs, that turn was cut off.
	TurnUnfinished bool
}

// ConversationHistory is the conversation as the CLI keeps it. Reading it never
// starts an agent. It may be used by several goroutines.
type ConversationHistory interface {
	// NewestPage returns the newest entries, and whether each given message was
	// delivered.
	NewestPage(ctx context.Context, limit int, sent []MessageID) (HistoryPage, map[MessageID]DeliveryStatus, error)
	// PageFrom returns everything from the cursor to the end, or ErrBranchChanged.
	PageFrom(ctx context.Context, cursor PageCursor, sent []MessageID) (HistoryPage, map[MessageID]DeliveryStatus, error)
	// PageBefore returns the page that ends just before the cursor.
	PageBefore(ctx context.Context, cursor PageCursor, limit int) (HistoryPage, error)
	// FullEntries returns the uncut entries behind one row of the chat.
	FullEntries(ctx context.Context, key string) ([]Entry, error)
	// Search returns the newest entries that contain every word.
	Search(ctx context.Context, words []string, limit int) ([]Entry, error)
	// SubagentEntries returns what the subagent of a call has said and done so far.
	// Outputs are cut unless full is set. It is empty when nothing is known.
	SubagentEntries(ctx context.Context, callID string, full bool) ([]Entry, error)
	// FindCalls returns the calls, also of subagents, that have a text in what was
	// sent or came back. Upper and lower case are the same.
	FindCalls(ctx context.Context, text string) ([]CallPlace, error)
}

// DeliveryStatus is what the CLI's own store says about a message we sent.
type DeliveryStatus int

// The statuses.
const (
	DeliveryUnknown     DeliveryStatus = iota // A tool began for it, but it is not stored: ask the person.
	NotDelivered                              // Sending it again is safe.
	DeliveredUnanswered                       // Stored, nothing after it: offer Continue, never resend.
	DeliveredAnswered
)

// RunningAgent is one started agent CLI. Its methods may be called at the same
// time.
type RunningAgent interface {
	ConversationID() ConversationID
	// Events closes once, after the process is gone. It has to be read all the time.
	Events() <-chan Event
	SendMessage(ctx context.Context, m Message) error
	InterruptTurn(ctx context.Context) error
	AnswerRequest(ctx context.Context, requestID string, a Answer) error
	SetModelAndEffort(ctx context.Context, m ModelAndEffort) error
	// ContextUsage also answers during a turn.
	ContextUsage(ctx context.Context) (ContextUsage, error)
	// ErrorOutput is the end of what the CLI wrote to its error output.
	ErrorOutput() string
	// Stop lets the CLI save, then ends the whole process tree. It takes about 2
	// seconds at most.
	Stop(ctx context.Context) error
}

// SandboxStatus is what matters to an agent about its sandbox.
type SandboxStatus struct {
	Available  bool // False while the sandbox runtime does not answer.
	Running    bool // Ready for an agent. False too when it runs but its last command failed.
	Restarting bool
	Stage      string // What is being set up, while it starts.
}

// Errors of SessionSandbox.EnsureRunning.
var (
	// ErrSandboxStopped means that a later stop won.
	ErrSandboxStopped = errors.New("the sandbox was stopped")
	// ErrSandboxUnavailable means that the sandbox runtime does not answer.
	ErrSandboxUnavailable = errors.New("the sandbox runtime does not answer")
)

// SessionSandbox is all the runner needs from the sandbox engine.
type SessionSandbox interface {
	// EnsureRunning returns when the sandbox runs with the project's current settings,
	// and its setup is done.
	EnsureRunning(ctx context.Context, sessionID string) error
	// Status never waits.
	Status(sessionID string) SandboxStatus
	// WatchChanges calls changed with the ID of each session whose sandbox changed,
	// until ctx ends.
	WatchChanges(ctx context.Context, changed func(sessionID string))
}

// WorktreeTurns lets the agent and Git steps take turns in a session's worktree. None of
// its methods waits.
type WorktreeTurns interface {
	// TakeForAgent returns false while a Git step runs. Its end calls
	// SupervisorService.Look.
	TakeForAgent(sessionID string) bool
	EndForAgent(sessionID string)
}

// WorktreeNotes are what the agent has to know about its worktree before it goes on.
type WorktreeNotes interface {
	// Note returns "" when there is nothing to say.
	Note(ctx context.Context, sessionID string) (string, error)
	NoteDelivered(ctx context.Context, sessionID string) error
}

// ChatPublisher tells everyone who shows a chat what has changed in it.
type ChatPublisher interface {
	// PublishChatChange never waits. Each change of a session follows the one before.
	PublishChatChange(sessionID string, change ListChange[ChatRow])
}

// OutboxMessage is a message that the CLI does not have yet.
type OutboxMessage struct {
	Message
	FailureReason string // Why it will not be sent by itself.
}

// StoredSession is what Minke knows about a session's agent.
type StoredSession struct {
	ConversationID ConversationID
	ModelAndEffort ModelAndEffort
	HoldReason     HoldReason
	RunID          string // Set before a process starts, cleared after its end was seen.
	AllowedCalls   []string
	Outbox         []OutboxMessage
	// ContextUsage is what the agent said last. Nil: it has not said it yet.
	ContextUsage *ContextUsage
	// LastActiveAt is when a person last wrote, or when the session was added.
	LastActiveAt time.Time
}
