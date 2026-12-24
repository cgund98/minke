package fakeagent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"

	"github.com/cgund98/minke/backend/internal/domain/agent"
)

// save adds an entry to the end of a conversation's file, as one line.
func save(path string, entry agent.Entry) error {
	raw, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = file.Write(append(raw, '\n'))
	return errors.Join(err, file.Close())
}

// history reads the whole file each time. The conversations of a test are short, so
// all of one is always the newest page.
type history struct {
	path string // Empty: there is no conversation yet.
}

// read returns the conversation. The position of an entry is the number of its line.
func (h *history) read() ([]agent.Entry, error) {
	if h.path == "" {
		return nil, nil
	}
	return readEntries(h.path)
}

func readEntries(path string) ([]agent.Entry, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	lines := bytes.Split(raw, []byte("\n"))
	var entries []agent.Entry
	for i, line := range lines[:len(lines)-1] { // After the last end is nothing, or a line that is being written.
		var entry agent.Entry
		if err := json.Unmarshal(line, &entry); err != nil {
			return nil, err
		}
		entry.Position = int64(i + 1)
		if entry.Message != nil {
			entry.Message.ID = agent.MessageID(entry.ID) // Not in its JSON.
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

func (h *history) NewestPage(_ context.Context, _ int, sent []agent.MessageID) (agent.HistoryPage, map[agent.MessageID]agent.DeliveryStatus, error) {
	entries, err := h.read()
	if err != nil {
		return agent.HistoryPage{}, nil, err
	}
	return newPage(entries), deliveries(entries, sent), nil
}

func (h *history) PageFrom(_ context.Context, cursor agent.PageCursor, sent []agent.MessageID) (agent.HistoryPage, map[agent.MessageID]agent.DeliveryStatus, error) {
	entries, err := h.read()
	if err != nil {
		return agent.HistoryPage{}, nil, err
	}
	from := slices.IndexFunc(entries, func(entry agent.Entry) bool {
		return entry.Position == cursor.Position && entry.ID == cursor.EntryID
	})
	if from < 0 {
		return agent.HistoryPage{}, nil, agent.ErrBranchChanged
	}
	page := newPage(entries[from:])
	page.HasOlder = from > 0
	return page, deliveries(entries, sent), nil
}

func (h *history) PageBefore(_ context.Context, cursor agent.PageCursor, _ int) (agent.HistoryPage, error) {
	entries, err := h.read()
	if err != nil {
		return agent.HistoryPage{}, err
	}
	to := slices.IndexFunc(entries, func(entry agent.Entry) bool { return entry.Position >= cursor.Position })
	if to < 0 {
		return agent.HistoryPage{}, agent.ErrBranchChanged
	}
	return newPage(entries[:to]), nil
}

func (h *history) FullEntries(_ context.Context, key string) ([]agent.Entry, error) {
	entries, err := h.read()
	if err != nil {
		return nil, err
	}
	found := slices.DeleteFunc(entries, func(entry agent.Entry) bool {
		return entry.ID != key && (entry.Tool == nil || entry.Tool.ID != key) && (entry.Result == nil || entry.Result.CallID != key)
	})
	if len(found) == 0 {
		return nil, agent.ErrNoEntry
	}
	return found, nil
}

func (h *history) Search(_ context.Context, words []string, limit int) ([]agent.Entry, error) {
	entries, err := h.read()
	if err != nil {
		return nil, err
	}
	var found []agent.Entry
	for _, entry := range slices.Backward(entries) {
		text := strings.ToLower(searchable(entry))
		missing := slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(text, strings.ToLower(word)) })
		if text != "" && !missing && len(found) < limit {
			found = append(found, entry)
		}
	}
	return found, nil
}

// brief returns what a row of the chat carries of an entry.
func brief(entry agent.Entry) agent.Entry {
	if entry.Tool != nil {
		tool := *entry.Tool
		tool.Input = ""
		entry.Tool = &tool
	}
	if entry.Result != nil {
		result := *entry.Result
		result.Patch, result.Excerpt = nil, nil
		if len(result.Output) > agent.MaxRowOutput {
			result.Output, result.OutputTruncated = result.Output[:agent.MaxRowOutput], true
		}
		entry.Result = &result
	}
	return entry
}

// subagentPath is the file of what the subagent of a call has done.
func subagentPath(conversation, callID string) string { return conversation + "." + callID }

func (h *history) SubagentEntries(_ context.Context, callID string, full bool) ([]agent.Entry, error) {
	if h.path == "" {
		return nil, nil
	}
	entries, err := readEntries(subagentPath(h.path, callID))
	if !full {
		for i, entry := range entries {
			entries[i] = brief(entry)
		}
	}
	return entries, err
}

func (h *history) FindCalls(ctx context.Context, text string) ([]agent.CallPlace, error) {
	entries, err := h.read()
	if err != nil {
		return nil, err
	}
	var places []agent.CallPlace
	for _, id := range agent.CallsContaining(entries, text) {
		places = append(places, agent.CallPlace{Key: id})
	}
	for _, entry := range entries {
		if entry.Tool == nil || entry.Tool.Kind != agent.ToolAgent {
			continue
		}
		inner, err := h.SubagentEntries(ctx, entry.Tool.ID, true)
		if err != nil {
			return nil, err
		}
		for _, id := range agent.CallsContaining(inner, text) {
			places = append(places, agent.CallPlace{Key: id, Inside: entry.Tool.ID})
		}
	}
	return places, nil
}

func searchable(entry agent.Entry) string {
	switch {
	case entry.Message != nil:
		return entry.Message.Text
	case entry.Tool != nil:
		return entry.Tool.Title
	}
	return entry.Text
}

func newPage(entries []agent.Entry) agent.HistoryPage {
	if len(entries) == 0 {
		return agent.HistoryPage{}
	}
	entries = slices.Clone(entries)
	for i, entry := range entries {
		entries[i] = brief(entry)
	}
	return agent.HistoryPage{
		Entries: entries,
		Start:   agent.PageCursor{Position: entries[0].Position, EntryID: entries[0].ID},
		TurnUnfinished: slices.Contains(
			[]agent.EntryKind{agent.EntryUser, agent.EntryToolCall, agent.EntryToolResult}, entries[len(entries)-1].Kind),
	}
}

func deliveries(entries []agent.Entry, sent []agent.MessageID) map[agent.MessageID]agent.DeliveryStatus {
	statuses := make(map[agent.MessageID]agent.DeliveryStatus, len(sent))
	for _, id := range sent {
		at := slices.IndexFunc(entries, func(entry agent.Entry) bool { return entry.ID == string(id) })
		switch {
		case at < 0:
			statuses[id] = agent.NotDelivered
		case slices.ContainsFunc(entries[at:], saidByAgent):
			statuses[id] = agent.DeliveredAnswered
		default:
			statuses[id] = agent.DeliveredUnanswered
		}
	}
	return statuses
}

func saidByAgent(entry agent.Entry) bool {
	return entry.Kind == agent.EntryText || entry.Kind == agent.EntryToolCall || entry.Kind == agent.EntryError
}
