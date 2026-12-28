// Package chat defines the public contract of the chats with the agents.
//
//nolint:revive // The names have to be unique across the API, not only in this package.
package chat

import (
	"time"

	"github.com/cgund98/minke/backend/api/v1/attachments"
	"github.com/cgund98/minke/backend/api/v1/sessions"
)

// MessageDraft is what a person sends.
type MessageDraft struct {
	Text        string          `json:"text,omitempty" doc:"The words of the message. With a skill, its arguments, which may be none"`
	Skill       string          `json:"skill,omitempty" pattern:"^\\S+$" maxLength:"128" doc:"The name of a skill that the agent follows"`
	Attachments []string        `json:"attachments,omitempty" maxItems:"100" uniqueItems:"true" doc:"The IDs of files that were copied before"`
	Feedback    []FeedbackDraft `json:"feedback,omitempty" maxItems:"200" doc:"Remarks and failed checks of a code review"`
}

// ChatMessage is a message as the chat shows it.
type ChatMessage struct {
	Text        string                   `json:"text,omitempty"`
	Skill       string                   `json:"skill,omitempty" doc:"The name of the skill that this message asks for"`
	Attachments []attachments.Attachment `json:"attachments,omitempty"`
	Feedback    []FeedbackDraft          `json:"feedback,omitempty" doc:"Remarks and failed checks of a code review"`
}

// FeedbackDraft is one remark or failed check of a code review.
type FeedbackDraft struct {
	Kind string `json:"kind" enum:"comment,check"`
	From string `json:"from"`
	File string `json:"file,omitempty"`
	Line int    `json:"line,omitempty"`
	Text string `json:"text"`
	// Output is the end of what a failed check wrote.
	Output string `json:"output,omitempty"`
}

// ChatRow is one row of a chat. Exactly one of Item and Head is set.
type ChatRow struct {
	Key      string    `json:"key"`
	Order    int64     `json:"order" doc:"Rows are sorted by this"`
	Revision uint64    `json:"revision,omitempty" doc:"Of the row's last change. Keep the row with the highest one"`
	Item     *ChatItem `json:"item,omitempty"`
	Head     *ChatHead `json:"head,omitempty"`
}

// ChatItem is something that was said or done.
type ChatItem struct {
	Kind          string       `json:"kind" enum:"user,text,tool,error,interrupted,continued,compacted"`
	At            *time.Time   `json:"at,omitempty"`
	EndedAt       *time.Time   `json:"endedAt,omitempty" doc:"Of a tool that has ended"`
	Text          string       `json:"text,omitempty"`
	Message       *ChatMessage `json:"message,omitempty" doc:"Of a user's message"`
	Delivery      string       `json:"delivery,omitempty" enum:"waiting,sending,held,failed" doc:"Of a message that the agent does not have yet"`
	FailureReason string       `json:"failureReason,omitempty" doc:"Why the message was not delivered"`
	Open          bool         `json:"open,omitempty" doc:"The text is being written, or the tool runs"`
	Tool          *ChatTool    `json:"tool,omitempty"`
	Result        *ChatResult  `json:"result,omitempty" doc:"Of a tool that has ended"`
	Decision      string       `json:"decision,omitempty" enum:"deny,allow_once,allow_session" doc:"How a person approved the tool"`
	Problem       *ChatProblem `json:"problem,omitempty"`
}

// ChatTool is something that the agent does.
type ChatTool struct {
	Kind        string `json:"kind" enum:"command,edit,read,search,web,agent,question,other"`
	Name        string `json:"name" doc:"The CLI's name for the tool"`
	Title       string `json:"title,omitempty" doc:"The command, path, or pattern"`
	Description string `json:"description,omitempty"`
	Input       string `json:"input,omitempty" doc:"All that was sent, as JSON. Only in a row that was asked for by its key"`
}

// ChatResult is how a tool ended.
type ChatResult struct {
	Output          string `json:"output"`
	OutputTruncated bool   `json:"outputTruncated,omitempty" doc:"Ask for the row by its key to get all"`
	Failed          bool   `json:"failed,omitempty"`
	Added           int    `json:"added,omitempty" doc:"Lines that an edit added"`
	Removed         int    `json:"removed,omitempty" doc:"Lines that an edit removed"`
	Created         bool   `json:"created,omitempty" doc:"The edit made a new file"`
	ExitCode        *int   `json:"exitCode,omitempty" doc:"Of a command. Missing: not known"`
	Lines           int    `json:"lines,omitempty" doc:"Lines that a read returned, or a search found"`
	Files           int    `json:"files,omitempty" doc:"Files that a search found"`
	Calls           int    `json:"calls,omitempty" doc:"Calls that a subagent made"`
	Background      bool   `json:"background,omitempty" doc:"A subagent has only started, and goes on. The output is not its answer"`

	Patch   []ChatPatchHunk  `json:"patch,omitempty" doc:"Of an edit. Only in a row that was asked for by its key"`
	Excerpt *ChatFileExcerpt `json:"excerpt,omitempty" doc:"Of a read. Only in a row that was asked for by its key"`
	Image   string           `json:"image,omitempty" doc:"A picture that was read, as a data: URL. Only in a row that was asked for by its key"`
}

// ChatPatchHunk is a run of lines that an edit changed.
type ChatPatchHunk struct {
	Before int      `json:"before" doc:"The number of the first line before the edit"`
	After  int      `json:"after" doc:"The number of the first line after the edit"`
	Lines  []string `json:"lines" nullable:"false" doc:"Each starts with a space, '+', or '-'"`
}

// ChatFileExcerpt is what a tool read of a file.
type ChatFileExcerpt struct {
	First int    `json:"first" doc:"The number of the first line"`
	Text  string `json:"text"`
}

// ChatProblem is why something did not work.
type ChatProblem struct {
	Kind     string     `json:"kind" enum:"usage_limit,signed_out,offline,busy,conversation_too_long,crashed,setup,not_installed,history_unreadable,other"`
	Message  string     `json:"message"`
	Output   string     `json:"output,omitempty" doc:"What the agent wrote before it crashed"`
	ResetsAt *time.Time `json:"resetsAt,omitempty" doc:"Of a usage limit, when known"`
}

// ChatHead is the state of a session. It is the last row of the chat.
type ChatHead struct {
	Status      string        `json:"status" enum:"needs_you,working,setting_up,idle,stopped"`
	Since       time.Time     `json:"since"`
	Activity    string        `json:"activity,omitempty"`
	Requests    []ChatRequest `json:"requests,omitempty" doc:"What the agent waits for a person to answer"`
	Retry       *ChatRetry    `json:"retry,omitempty" doc:"The agent tries a failed request again by itself"`
	Hold        string        `json:"hold,omitempty" enum:"stopped,turn_failed,sandbox_stopped,setup_failed,start_failed,minke_quit,open_elsewhere" doc:"Why messages are not sent"`
	Problem     *ChatProblem  `json:"problem,omitempty"`
	CanContinue bool          `json:"canContinue,omitempty" doc:"A turn was cut and can go on"`
	Model       string        `json:"model,omitempty" doc:"Missing: the agent's own choice"`
	Effort      string        `json:"effort,omitempty" doc:"Missing: the agent's own choice"`
	// ContextUsage outlives the agent that said it.
	ContextUsage *ContextUsage `json:"contextUsage,omitempty" doc:"What the agent said last. Missing: it has not said it yet"`
	OlderCursor  string        `json:"olderCursor,omitempty" doc:"Where the page before the first row ends"`
}

// ContextUsage is what fills the context of the model.
type ContextUsage struct {
	Limit int                `json:"limit" doc:"How many tokens have room"`
	Parts []ContextUsagePart `json:"parts" nullable:"false" doc:"All that is used. The rest is free"`
}

// ContextUsagePart is one category.
type ContextUsagePart struct {
	Name   string `json:"name"`
	Tokens int    `json:"tokens"`
}

// ChatRequest is a request for approval, or a question.
type ChatRequest struct {
	ID        string         `json:"id"`
	Tool      ChatTool       `json:"tool"`
	ToolKey   string         `json:"toolKey" doc:"The key of the tool's row"`
	Questions []ChatQuestion `json:"questions,omitempty" doc:"Missing for a request for approval"`
}

// ChatQuestion is one of the agent's own questions.
type ChatQuestion struct {
	Text        string               `json:"text"`
	Header      string               `json:"header,omitempty"`
	MultiSelect bool                 `json:"multiSelect,omitempty"`
	Options     []ChatQuestionOption `json:"options,omitempty"`
}

// ChatQuestionOption is one proposed answer.
type ChatQuestionOption struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// ChatRetry says when the agent tries again.
type ChatRetry struct {
	Attempt     int       `json:"attempt"`
	MaxAttempts int       `json:"maxAttempts"`
	At          time.Time `json:"at"`
	Kind        string    `json:"kind,omitempty" enum:"usage_limit,signed_out,offline,busy,conversation_too_long,crashed,setup,not_installed,history_unreadable,other" doc:"Why it failed, when known"`
}

// ChatModel is a model that the agent offers.
type ChatModel struct {
	ID          string   `json:"id" doc:"Empty: the agent's own choice"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Efforts     []string `json:"efforts,omitempty" doc:"Without any, the model knows no effort. Any other is left to the model"`
	Older       bool     `json:"older,omitempty" doc:"There is a newer one of its kind"`
}

// ChatChangedPayload brings a chat from one revision to the next. It is sent for every
// session, whichever chat is open.
//
// A client with another list or an older revision than previousRevision has missed
// something, and gets the chat again. One with a newer revision ignores the event.
type ChatChangedPayload struct {
	SessionID        string    `json:"sessionId"`
	ListID           string    `json:"listId"`
	PreviousRevision uint64    `json:"previousRevision"`
	Revision         uint64    `json:"revision"`
	Rows             []ChatRow `json:"rows,omitempty" doc:"New and changed rows"`
	Removed          []string  `json:"removed,omitempty" doc:"Keys of rows that are gone"`
}

// OverviewChangedPayload brings the overview from one revision to the next, in the same
// way as ChatChangedPayload.
type OverviewChangedPayload struct {
	ListID           string        `json:"listId"`
	PreviousRevision uint64        `json:"previousRevision"`
	Revision         uint64        `json:"revision"`
	Rows             []OverviewRow `json:"rows,omitempty" doc:"New and changed rows"`
	Removed          []string      `json:"removed,omitempty" doc:"Keys of rows that are gone"`
}

// Overview is the state of all sessions, and the issues that concern all of them.
type Overview struct {
	ListID   string        `json:"listId"`
	Revision uint64        `json:"revision"`
	Rows     []OverviewRow `json:"rows" nullable:"false"`
}

// Models is what people can choose from.
type Models struct {
	Models []ChatModel `json:"models" nullable:"false"`
}

// ModelsOutput is the response of GET /api/v1/models.
type ModelsOutput struct{ Body Models }

// OverviewOutput is the response of GET /api/v1/overview.
type OverviewOutput struct{ Body Overview }

// OverviewRow is one session, or an issue that concerns all of them.
type OverviewRow struct {
	Key      string          `json:"key"`
	Revision uint64          `json:"revision"`
	Session  *SessionSummary `json:"session,omitempty"`
	Issue    *AppIssue       `json:"issue,omitempty"`
}

// SessionSummary is what the list of sessions shows about one.
type SessionSummary struct {
	ID              string    `json:"id"`
	Status          string    `json:"status" enum:"needs_you,working,setting_up,idle,stopped"`
	Since           time.Time `json:"since"`
	Activity        string    `json:"activity,omitempty"`
	Hold            string    `json:"hold,omitempty" enum:"stopped,turn_failed,sandbox_stopped,setup_failed,start_failed,minke_quit,open_elsewhere"`
	WaitingMessages int       `json:"waitingMessages,omitempty"`
	OpenRequests    int       `json:"openRequests,omitempty" doc:"How many requests of the agent wait for an answer"`
	Problem         string    `json:"problem,omitempty" enum:"usage_limit,signed_out,offline,busy,conversation_too_long,crashed,setup,not_installed,history_unreadable,other" doc:"Why the last turn failed"`
	Retrying        bool      `json:"retrying,omitempty" doc:"The agent tries a failed request again by itself"`
}

// AppIssue is a problem of every session, such as a usage limit. All messages wait
// until it is solved.
type AppIssue struct {
	ID      string      `json:"id"`
	Since   time.Time   `json:"since"`
	Problem ChatProblem `json:"problem"`
}

// ChatPage is a part of a chat, oldest row first.
type ChatPage struct {
	ListID      string    `json:"listId,omitempty" doc:"Of the newest page: what the events refer to"`
	Revision    uint64    `json:"revision,omitempty" doc:"Of the newest page: what the events refer to"`
	Rows        []ChatRow `json:"rows" nullable:"false"`
	OlderCursor string    `json:"olderCursor,omitempty" doc:"Missing: there is nothing older"`
}

// PageInput is the request of GET /api/v1/sessions/{sessionId}/chat.
type PageInput struct {
	sessions.SessionInput
	Before string `query:"before" doc:"An olderCursor. Empty: the newest page, which ends with the head"`
}

// PageOutput is the response of GET /api/v1/sessions/{sessionId}/chat.
type PageOutput struct{ Body ChatPage }

// RowInput is the request of GET /api/v1/sessions/{sessionId}/chat/{key}.
type RowInput struct {
	sessions.SessionInput
	Key    string `path:"key" maxLength:"200"`
	Inside string `query:"inside" maxLength:"200" doc:"The key of the subagent's row, for a call that a subagent made"`
}

// RowOutput is the response of GET /api/v1/sessions/{sessionId}/chat/{key}.
type RowOutput struct{ Body ChatRow }

// SubagentCalls is what a subagent has done so far.
type SubagentCalls struct {
	Rows []ChatRow `json:"rows" nullable:"false"`
	Said string    `json:"said,omitempty" doc:"What it has said since its last call. Its answer, once it has ended"`
}

// SubagentCallsInput is the request of GET /api/v1/sessions/{sessionId}/chat/{key}/calls.
type SubagentCallsInput struct {
	sessions.SessionInput
	Key string `path:"key" maxLength:"200" doc:"Of the subagent's row"`
}

// SubagentCallsOutput is the response of GET /api/v1/sessions/{sessionId}/chat/{key}/calls.
type SubagentCallsOutput struct{ Body SubagentCalls }

// CallPlace names a tool's row.
type CallPlace struct {
	Key    string `json:"key"`
	Inside string `json:"inside,omitempty" doc:"The key of the row of the subagent that made the call"`
}

// FoundCalls is the answer to a search in the calls of a session.
type FoundCalls struct {
	Calls []CallPlace `json:"calls" nullable:"false"`
}

// FindCallsInput is the request of GET /api/v1/sessions/{sessionId}/calls.
type FindCallsInput struct {
	sessions.SessionInput
	Text string `query:"text" required:"true" minLength:"1" maxLength:"500" doc:"In what was sent or came back. Upper and lower case are the same"`
}

// FindCallsOutput is the response of GET /api/v1/sessions/{sessionId}/calls.
type FindCallsOutput struct{ Body FoundCalls }

// MessageInput names a message.
type MessageInput struct {
	sessions.SessionInput
	MessageID string `path:"messageId" format:"uuid" doc:"Chosen by the sender. Sending the same ID again changes nothing"`
}

// SendInput is the request of PUT /api/v1/sessions/{sessionId}/messages/{messageId}.
type SendInput struct {
	MessageInput
	Body MessageDraft
}

// RequestAnswer is a person's answer to the agent.
type RequestAnswer struct {
	Decision string            `json:"decision" enum:"deny,allow_once,allow_session"`
	Answers  map[string]string `json:"answers,omitempty" doc:"The answer to each question, by the question's text"`
}

// AnswerInput is the request of
// PUT /api/v1/sessions/{sessionId}/requests/{requestId}/answer.
type AnswerInput struct {
	sessions.SessionInput
	RequestID string `path:"requestId" maxLength:"200"`
	Body      RequestAnswer
}

// AgentChoice is the model and effort for a session. A missing field stays as it
// is, and an empty one leaves the choice to the agent.
type AgentChoice struct {
	Model  *string `json:"model,omitempty" maxLength:"200"`
	Effort *string `json:"effort,omitempty" maxLength:"50"`
}

// AgentInput is the request of PATCH /api/v1/sessions/{sessionId}/agent.
type AgentInput struct {
	sessions.SessionInput
	Body AgentChoice
}

// SearchInput is the request of GET /api/v1/search.
type SearchInput struct {
	Query string `query:"q" required:"true" minLength:"1" maxLength:"500" doc:"Words that a row has to contain, all of them"`
}

// SearchResults are rows of all chats, newest first.
type SearchResults struct {
	Matches []SearchMatch `json:"matches" nullable:"false"`
}

// SearchMatch is one row that contains the words.
type SearchMatch struct {
	SessionID string     `json:"sessionId"`
	Key       string     `json:"key" doc:"The key of the row"`
	At        *time.Time `json:"at,omitempty"`
	Text      string     `json:"text" doc:"The part around the first word"`
}

// SearchOutput is the response of GET /api/v1/search.
type SearchOutput struct{ Body SearchResults }

// IssueInput is the request of POST /api/v1/issues/{issueId}/retry.
type IssueInput struct {
	IssueID string `path:"issueId" maxLength:"100"`
}
