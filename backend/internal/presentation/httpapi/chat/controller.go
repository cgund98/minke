// Package chat serves the chats with the agents.
package chat

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	apiv1 "github.com/cgund98/minke/backend/api/v1/chat"
	"github.com/cgund98/minke/backend/api/v1/sessions"
	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/chat"
	"github.com/cgund98/minke/backend/internal/presentation/httpapi/problems"
)

const (
	maxMatches = 50
	// maxBody leaves room above the limit for a message, which answers 413 itself.
	maxBody = 4 << 20
)

// Controller answers requests about chats.
type Controller struct {
	chats    *chat.Service
	overview *agent.OverviewService
}

// NewController returns a Controller.
func NewController(chats *chat.Service, overview *agent.OverviewService) *Controller {
	return &Controller{chats: chats, overview: overview}
}

// RegisterRoutes registers the routes.
func (c *Controller) RegisterRoutes(api huma.API) {
	operation := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: "/api/v1" + path, Summary: summary, Tags: []string{"Chat"}}
	}
	huma.Register(api, operation("get-overview", http.MethodGet, "/overview",
		"Get the state of all sessions. The event stream tells what changes"), c.Overview)
	huma.Register(api, operation("get-models", http.MethodGet, "/models", "List the models that a session can have"), c.Models)
	huma.Register(api, operation("get-chat-page", http.MethodGet, "/sessions/{sessionId}/chat", "Get a part of a chat. The event stream tells what changes in the newest one"), c.Page)
	huma.Register(api, operation("get-chat-row", http.MethodGet, "/sessions/{sessionId}/chat/{key}", "Get one row with all of its output"), c.Row)
	huma.Register(api, operation("get-subagent-calls", http.MethodGet, "/sessions/{sessionId}/chat/{key}/calls",
		"Get the calls that a subagent has made so far"), c.SubagentCalls)
	huma.Register(api, operation("find-calls", http.MethodGet, "/sessions/{sessionId}/calls",
		"Find a text in all calls of a session, with their whole input and output"), c.FindCalls)

	send := operation("send-message", http.MethodPut, "/sessions/{sessionId}/messages/{messageId}",
		"Send a message. It is stored before the answer, and interrupts a running turn")
	send.DefaultStatus, send.MaxBodyBytes = http.StatusAccepted, maxBody
	huma.Register(api, send, c.Send)
	huma.Register(api, operation("withdraw-message", http.MethodDelete, "/sessions/{sessionId}/messages/{messageId}",
		"Take back a message that the agent does not have yet"), c.Withdraw)

	accepted := func(id, path, summary string) huma.Operation {
		o := operation(id, http.MethodPost, path, summary)
		o.DefaultStatus = http.StatusAccepted
		return o
	}
	huma.Register(api, accepted("stop-turn", "/sessions/{sessionId}/turn/stop", "End the turn, and hold waiting messages"), c.Stop)
	huma.Register(api, accepted("continue-turn", "/sessions/{sessionId}/turn/continue",
		"Ask the agent to go on with a turn that was cut"), c.Continue)
	huma.Register(api, accepted("release-messages", "/sessions/{sessionId}/messages/release", "Send all waiting messages now"), c.Release)
	huma.Register(api, accepted("retry-issue", "/issues/{issueId}/retry", "Go on in spite of an issue of the whole app"), c.RetryIssue)

	huma.Register(api, operation("answer-request", http.MethodPut, "/sessions/{sessionId}/requests/{requestId}/answer",
		"Answer a request for approval, or a question. The first answer counts"), c.Answer)
	huma.Register(api, operation("choose-model", http.MethodPatch, "/sessions/{sessionId}/agent",
		"Choose the model and effort from the next message on"), c.ChooseModel)
	huma.Register(api, operation("get-context-usage", http.MethodGet, "/sessions/{sessionId}/context-usage",
		"Ask an idle agent what fills its context"), c.ContextUsage)
	huma.Register(api, operation("search-chats", http.MethodGet, "/search", "Search all chats"), c.Search)
}

// Overview handles GET /api/v1/overview.
func (c *Controller) Overview(_ context.Context, _ *struct{}) (*apiv1.OverviewOutput, error) {
	all := c.overview.Overview()
	return &apiv1.OverviewOutput{Body: apiv1.Overview{ListID: all.ListID, Revision: all.Revision, Rows: toOverviewRows(all.Rows)}}, nil
}

// Models handles GET /api/v1/models.
func (c *Controller) Models(context.Context, *struct{}) (*apiv1.ModelsOutput, error) {
	models := []apiv1.ChatModel{}
	for _, m := range c.chats.Models() {
		models = append(models, apiv1.ChatModel(m))
	}
	return &apiv1.ModelsOutput{Body: apiv1.Models{Models: models}}, nil
}

// Page handles GET /api/v1/sessions/{sessionId}/chat.
func (c *Controller) Page(ctx context.Context, in *apiv1.PageInput) (*apiv1.PageOutput, error) {
	if in.Before == "" {
		newest, err := c.chats.Chat(ctx, in.SessionID)
		if err != nil {
			return nil, problems.From(ctx, err)
		}
		page := apiv1.ChatPage{ListID: newest.ListID, Revision: newest.Revision, Rows: toChatRows(newest.Rows)}
		if n := len(page.Rows); n > 0 && page.Rows[n-1].Head != nil {
			page.OlderCursor = page.Rows[n-1].Head.OlderCursor
		}
		return &apiv1.PageOutput{Body: page}, nil
	}
	before, err := fromCursor(in.Before)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity("before is not an olderCursor")
	}
	items, older, err := c.chats.OlderItems(ctx, in.SessionID, before)
	if err != nil {
		return nil, problems.From(ctx, err)
	}
	return &apiv1.PageOutput{Body: apiv1.ChatPage{Rows: toRows(items), OlderCursor: toCursor(older)}}, nil
}

// Row handles GET /api/v1/sessions/{sessionId}/chat/{key}.
func (c *Controller) Row(ctx context.Context, in *apiv1.RowInput) (*apiv1.RowOutput, error) {
	var item agent.ChatItem
	var err error
	if in.Inside == "" {
		item, err = c.chats.FullItem(ctx, in.SessionID, in.Key)
	} else {
		item, err = c.chats.FullSubagentCall(ctx, in.SessionID, in.Inside, in.Key)
	}
	if err != nil {
		return nil, problems.From(ctx, err)
	}
	return &apiv1.RowOutput{Body: toRow(&item)}, nil
}

// SubagentCalls handles GET /api/v1/sessions/{sessionId}/chat/{key}/calls.
func (c *Controller) SubagentCalls(ctx context.Context, in *apiv1.SubagentCallsInput) (*apiv1.SubagentCallsOutput, error) {
	items, said, err := c.chats.SubagentCalls(ctx, in.SessionID, in.Key)
	if err != nil {
		return nil, problems.From(ctx, err)
	}
	return &apiv1.SubagentCallsOutput{Body: apiv1.SubagentCalls{Rows: toRows(items), Said: said}}, nil
}

// FindCalls handles GET /api/v1/sessions/{sessionId}/calls.
func (c *Controller) FindCalls(ctx context.Context, in *apiv1.FindCallsInput) (*apiv1.FindCallsOutput, error) {
	places, err := c.chats.FindCalls(ctx, in.SessionID, in.Text)
	if err != nil {
		return nil, problems.From(ctx, err)
	}
	found := apiv1.FoundCalls{Calls: make([]apiv1.CallPlace, len(places))}
	for i, place := range places {
		found.Calls[i] = apiv1.CallPlace(place)
	}
	return &apiv1.FindCallsOutput{Body: found}, nil
}

// Send handles PUT /api/v1/sessions/{sessionId}/messages/{messageId}.
func (c *Controller) Send(ctx context.Context, in *apiv1.SendInput) (*struct{}, error) {
	m := fromDraft(in.MessageID, in.Body)
	if strings.TrimSpace(m.Text) == "" && len(m.Attachments) == 0 && len(m.Feedback) == 0 {
		return nil, huma.Error422UnprocessableEntity("the message is empty")
	}
	return nil, problems.From(ctx, c.chats.Send(ctx, in.SessionID, m))
}

// Withdraw handles DELETE /api/v1/sessions/{sessionId}/messages/{messageId}.
func (c *Controller) Withdraw(ctx context.Context, in *apiv1.MessageInput) (*struct{}, error) {
	return nil, problems.From(ctx, c.chats.Withdraw(ctx, in.SessionID, agent.MessageID(strings.ToLower(in.MessageID))))
}

// Stop handles POST /api/v1/sessions/{sessionId}/turn/stop.
func (c *Controller) Stop(ctx context.Context, in *sessions.SessionInput) (*struct{}, error) {
	return nil, problems.From(ctx, c.chats.StopTurn(ctx, in.SessionID))
}

// Continue handles POST /api/v1/sessions/{sessionId}/turn/continue.
func (c *Controller) Continue(ctx context.Context, in *sessions.SessionInput) (*struct{}, error) {
	m := agent.Message{ID: agent.MessageID(uuid.NewString()), Continue: true}
	return nil, problems.From(ctx, c.chats.Send(ctx, in.SessionID, m))
}

// Release handles POST /api/v1/sessions/{sessionId}/messages/release.
func (c *Controller) Release(ctx context.Context, in *sessions.SessionInput) (*struct{}, error) {
	return nil, problems.From(ctx, c.chats.Release(ctx, in.SessionID))
}

// RetryIssue handles POST /api/v1/issues/{issueId}/retry.
func (c *Controller) RetryIssue(ctx context.Context, in *apiv1.IssueInput) (*struct{}, error) {
	cut, err := c.overview.RetryIssue(in.IssueID)
	for _, id := range cut {
		m := agent.Message{ID: agent.MessageID(uuid.NewString()), Continue: true}
		err = errors.Join(err, c.chats.Send(ctx, id, m))
	}
	return nil, problems.From(ctx, err)
}

// Answer handles PUT /api/v1/sessions/{sessionId}/requests/{requestId}/answer. A
// second answer gets a problem that names the first.
func (c *Controller) Answer(ctx context.Context, in *apiv1.AnswerInput) (*struct{}, error) {
	return nil, problems.From(ctx, c.chats.Answer(ctx, in.SessionID, in.RequestID, agent.Answer{
		Decision: agent.Decision(in.Body.Decision), Answers: in.Body.Answers,
	}))
}

// ChooseModel handles PATCH /api/v1/sessions/{sessionId}/agent.
func (c *Controller) ChooseModel(ctx context.Context, in *apiv1.AgentInput) (*struct{}, error) {
	return nil, problems.From(ctx, c.chats.SetModelAndEffort(ctx, in.SessionID, in.Body.Model, in.Body.Effort))
}

// ContextUsage handles GET /api/v1/sessions/{sessionId}/context-usage.
func (c *Controller) ContextUsage(ctx context.Context, in *sessions.SessionInput) (*apiv1.ContextUsageOutput, error) {
	parts, err := c.chats.ContextUsage(ctx, in.SessionID)
	if err != nil {
		return nil, problems.From(ctx, err)
	}
	usage := apiv1.ContextUsage{Parts: make([]apiv1.ContextUsagePart, len(parts))}
	for i, part := range parts {
		usage.Parts[i] = apiv1.ContextUsagePart(part)
	}
	return &apiv1.ContextUsageOutput{Body: usage}, nil
}

// Search handles GET /api/v1/search.
func (c *Controller) Search(ctx context.Context, in *apiv1.SearchInput) (*apiv1.SearchOutput, error) {
	results := apiv1.SearchResults{Matches: []apiv1.SearchMatch{}}
	words := strings.Fields(in.Query)
	if len(words) == 0 {
		return &apiv1.SearchOutput{Body: results}, nil
	}
	matches, err := c.chats.Search(ctx, words, maxMatches)
	if err != nil {
		return nil, problems.From(ctx, err)
	}
	for _, match := range matches {
		results.Matches = append(results.Matches, toMatch(match, words[0]))
	}
	return &apiv1.SearchOutput{Body: results}, nil
}
