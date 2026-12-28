package chat

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	apiv1 "github.com/cgund98/minke/backend/api/v1/chat"
	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/attachment"
	"github.com/cgund98/minke/backend/internal/domain/chat"
	"github.com/cgund98/minke/backend/internal/presentation/httpapi/attachments"
)

func optionalTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	t = t.UTC()
	return &t
}

func toCursor(c *agent.PageCursor) string {
	if c == nil {
		return ""
	}
	return fmt.Sprintf("%d.%s", c.Position, c.EntryID)
}

func fromCursor(text string) (agent.PageCursor, error) {
	position, id, _ := strings.Cut(text, ".")
	at, err := strconv.ParseInt(position, 10, 64)
	return agent.PageCursor{Position: at, EntryID: id}, err
}

// ToChatChangedPayload returns the public form of an event.
func ToChatChangedPayload(e chat.ChangedPayload) apiv1.ChatChangedPayload {
	return apiv1.ChatChangedPayload{
		SessionID: e.SessionID, ListID: e.Change.ListID, PreviousRevision: e.Change.PreviousRevision,
		Revision: e.Change.Revision, Rows: toChatRows(e.Change.Rows), Removed: e.Change.Removed,
	}
}

// ToOverviewChangedPayload returns the public form of an event.
func ToOverviewChangedPayload(e agent.OverviewChangedPayload) apiv1.OverviewChangedPayload {
	return apiv1.OverviewChangedPayload{
		ListID: e.Change.ListID, PreviousRevision: e.Change.PreviousRevision,
		Revision: e.Change.Revision, Rows: toOverviewRows(e.Change.Rows), Removed: e.Change.Removed,
	}
}

func toChatRows(rows []agent.Row[agent.ChatRow]) []apiv1.ChatRow {
	list := make([]apiv1.ChatRow, len(rows))
	for i, row := range rows {
		list[i] = apiv1.ChatRow{Key: row.Key, Order: row.Order, Revision: row.Revision}
		if row.Value.Head != nil {
			list[i].Head = toHead(row.Value.Head)
		} else {
			list[i].Item = toItem(row.Value.Item)
		}
	}
	return list
}

func toOverviewRows(rows []agent.Row[agent.OverviewRow]) []apiv1.OverviewRow {
	list := make([]apiv1.OverviewRow, len(rows))
	for i, row := range rows {
		list[i] = apiv1.OverviewRow{Key: row.Key, Revision: row.Revision}
		if s := row.Value.Session; s != nil {
			list[i].Session = &apiv1.SessionSummary{
				ID: s.ID, Status: string(s.Status), Since: s.Since.UTC(), Activity: s.Activity,
				Hold: string(s.Hold), WaitingMessages: s.WaitingMessages, OpenRequests: s.OpenRequests,
				Problem: string(s.Problem), Retrying: s.Retrying,
			}
		}
		if issue := row.Value.Issue; issue != nil {
			list[i].Issue = &apiv1.AppIssue{ID: issue.ID, Since: issue.Since.UTC(), Problem: *toProblem(&issue.Problem)}
		}
	}
	return list
}

func toRow(item *agent.ChatItem) apiv1.ChatRow {
	return apiv1.ChatRow{Key: item.Key, Order: item.Order, Item: toItem(item)}
}

func toRows(items []agent.ChatItem) []apiv1.ChatRow {
	rows := make([]apiv1.ChatRow, len(items))
	for i := range items {
		rows[i] = toRow(&items[i])
	}
	return rows
}

func toItem(item *agent.ChatItem) *apiv1.ChatItem {
	public := &apiv1.ChatItem{
		Kind: string(item.Kind), At: optionalTime(item.At), EndedAt: optionalTime(item.EndedAt), Text: item.Text, Delivery: string(item.Delivery),
		FailureReason: item.Reason, Open: item.Open, Decision: string(item.Decision), Problem: toProblem(item.Problem),
	}
	if m := item.Message; m != nil {
		public.Message = &apiv1.ChatMessage{Text: m.Text, Skill: m.Skill}
		for _, a := range m.Attachments {
			public.Message.Attachments = append(public.Message.Attachments, attachments.ToAttachment(a))
		}
		for _, f := range m.Feedback {
			public.Message.Feedback = append(public.Message.Feedback, apiv1.FeedbackDraft(f))
		}
	}
	if item.Tool != nil {
		tool := toTool(*item.Tool)
		public.Tool = &tool
	}
	if r := item.Result; r != nil {
		public.Result = toResult(r)
	}
	return public
}

func toResult(r *agent.ToolResult) *apiv1.ChatResult {
	result := &apiv1.ChatResult{
		Output: r.Output, OutputTruncated: r.OutputTruncated, Failed: r.Failed, Added: r.Added, Removed: r.Removed,
		Created: r.Created, ExitCode: r.ExitCode, Lines: r.Lines, Files: r.Files, Calls: r.Calls, Background: r.Background, Image: r.Image,
	}
	for _, hunk := range r.Patch {
		result.Patch = append(result.Patch, apiv1.ChatPatchHunk(hunk))
	}
	if r.Excerpt != nil {
		result.Excerpt = &apiv1.ChatFileExcerpt{First: r.Excerpt.First, Text: r.Excerpt.Text}
	}
	return result
}

func toTool(t agent.ToolCall) apiv1.ChatTool {
	return apiv1.ChatTool{Kind: string(t.Kind), Name: t.Name, Title: t.Title, Description: t.Description, Input: t.Input}
}

func toProblem(p *agent.Problem) *apiv1.ChatProblem {
	if p == nil {
		return nil
	}
	return &apiv1.ChatProblem{Kind: string(p.Kind), Message: p.Message, Output: p.Output, ResetsAt: optionalTime(p.ResetsAt)}
}

func toHead(h *agent.Head) *apiv1.ChatHead {
	head := &apiv1.ChatHead{
		Status: string(h.Status), Since: h.Since.UTC(), Activity: h.Activity, Hold: string(h.Hold),
		Problem: toProblem(h.Problem), CanContinue: h.CanContinue, OlderCursor: toCursor(h.Older),
		Model: h.ModelAndEffort.Model, Effort: h.ModelAndEffort.Effort,
	}
	if usage := h.ContextUsage; usage != nil {
		head.ContextUsage = &apiv1.ContextUsage{Limit: usage.Limit, Parts: make([]apiv1.ContextUsagePart, len(usage.Parts))}
		for i, part := range usage.Parts {
			head.ContextUsage.Parts[i] = apiv1.ContextUsagePart(part)
		}
	}
	if h.Retry != nil {
		head.Retry = &apiv1.ChatRetry{Attempt: h.Retry.Attempt, MaxAttempts: h.Retry.MaxAttempts, At: h.Retry.At.UTC(), Kind: string(h.Retry.Kind)}
	}
	for _, r := range h.Requests {
		request := apiv1.ChatRequest{ID: r.ID, Tool: toTool(r.Tool), ToolKey: r.Tool.ID}
		for _, q := range r.Questions {
			question := apiv1.ChatQuestion{Text: q.Text, Header: q.Header, MultiSelect: q.MultiSelect}
			for _, o := range q.Options {
				question.Options = append(question.Options, apiv1.ChatQuestionOption(o))
			}
			request.Questions = append(request.Questions, question)
		}
		head.Requests = append(head.Requests, request)
	}
	return head
}

func fromDraft(id string, d apiv1.MessageDraft) agent.Message {
	m := agent.Message{ID: agent.MessageID(strings.ToLower(id)), Text: d.Text, Skill: d.Skill}
	for _, id := range d.Attachments {
		m.Attachments = append(m.Attachments, attachment.Attachment{ID: id})
	}
	for _, f := range d.Feedback {
		m.Feedback = append(m.Feedback, agent.Feedback(f))
	}
	return m
}

// excerptLength is about how many bytes of a match a search shows.
const excerptLength = 200

func toMatch(m chat.SearchMatch, word string) apiv1.SearchMatch {
	match := apiv1.SearchMatch{SessionID: m.SessionID, Key: m.Entry.ID, At: optionalTime(m.Entry.At)}
	text := m.Entry.Text
	switch {
	case m.Entry.Message != nil:
		text = m.Entry.Message.Text
	case m.Entry.Tool != nil:
		match.Key, text = m.Entry.Tool.ID, m.Entry.Tool.Title
	}
	// Lower case can have another length, so the place is only about right.
	at := max(0, strings.Index(strings.ToLower(text), strings.ToLower(word)))
	start := min(max(0, at-excerptLength/4), max(0, len(text)-excerptLength))
	for start < len(text) && !utf8.RuneStart(text[start]) {
		start++
	}
	end := min(start+excerptLength, len(text))
	for end < len(text) && !utf8.RuneStart(text[end]) {
		end--
	}
	match.Text = text[start:end]
	return match
}
