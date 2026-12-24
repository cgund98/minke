package chat

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"

	"github.com/cgund98/minke/backend/internal/domain/agent"
)

// Reading conversations. Each function gets what it reads from as an argument.

// pageSize is how many entries an older page has.
const pageSize = 200

// SearchMatch is one entry that contains the words searched for.
type SearchMatch struct {
	SessionID string
	Entry     agent.Entry
}

// readOlderItems returns the page before a cursor, and where the one before ends.
func readOlderItems(ctx context.Context, history agent.ConversationHistory, before agent.PageCursor) ([]agent.ChatItem, *agent.PageCursor, error) {
	page, err := history.PageBefore(ctx, before, pageSize)
	if err != nil {
		return nil, nil, err
	}
	return agent.BuildChatItems(page, agent.LiveActivity{}, nil), page.Older(), nil
}

// readFullItem returns the row with that key and all of its output.
func readFullItem(ctx context.Context, history agent.ConversationHistory, key string) (agent.ChatItem, error) {
	entries, err := history.FullEntries(ctx, key)
	if err != nil {
		return agent.ChatItem{}, err
	}
	for _, item := range agent.BuildChatItems(agent.HistoryPage{Entries: entries}, agent.LiveActivity{}, nil) {
		if item.Key == key {
			return item, nil
		}
	}
	return agent.ChatItem{}, agent.ErrNoEntry
}

// readSubagentCalls returns the calls that a subagent has made so far, with cut outputs,
// and what it has said since the last one.
func readSubagentCalls(ctx context.Context, history agent.ConversationHistory, callID string) (calls []agent.ChatItem, said string, err error) {
	entries, err := history.SubagentEntries(ctx, callID, false)
	if err != nil {
		return nil, "", err
	}
	var texts []string
	for _, item := range agent.BuildChatItems(agent.HistoryPage{Entries: entries}, agent.LiveActivity{}, nil) {
		switch item.Kind {
		case agent.ItemTool:
			calls, texts = append(calls, item), nil
		case agent.ItemText:
			texts = append(texts, item.Text)
		}
	}
	return calls, strings.Join(texts, "\n\n"), nil
}

// readFullSubagentCall returns one call of a subagent with all of its output.
func readFullSubagentCall(ctx context.Context, history agent.ConversationHistory, callID, key string) (agent.ChatItem, error) {
	entries, err := history.SubagentEntries(ctx, callID, true)
	if err != nil {
		return agent.ChatItem{}, err
	}
	for _, item := range toolItems(entries) {
		if item.Key == key {
			return item, nil
		}
	}
	return agent.ChatItem{}, agent.ErrNoEntry
}

func toolItems(entries []agent.Entry) []agent.ChatItem {
	items := agent.BuildChatItems(agent.HistoryPage{Entries: entries}, agent.LiveActivity{}, nil)
	return slices.DeleteFunc(items, func(item agent.ChatItem) bool { return item.Kind != agent.ItemTool })
}

// searchConversations returns the newest matches of all sessions. A conversation
// that cannot be read is left out.
func searchConversations(ctx context.Context, repository Repository, runtime agent.Runtime, logger *slog.Logger, words []string, limit int) ([]SearchMatch, error) {
	ids, err := repository.ListSessionIDs(ctx)
	if err != nil {
		return nil, err
	}
	var matches []SearchMatch
	for _, id := range ids {
		stored, err := repository.GetBySessionID(ctx, id)
		if errors.Is(err, agent.ErrNoSession) {
			continue // Deleted meanwhile.
		}
		if err != nil {
			return nil, err
		}
		entries, err := runtime.NewHistory(id, stored.ConversationID).Search(ctx, words, limit)
		if err != nil {
			logger.Warn("could not search a conversation", "session", id, "error", err)
			continue
		}
		for _, entry := range entries {
			matches = append(matches, SearchMatch{SessionID: id, Entry: entry})
		}
	}
	return newestMatches(matches, limit), nil
}

func newestMatches(matches []SearchMatch, limit int) []SearchMatch {
	sorted := slices.Clone(matches)
	slices.SortStableFunc(sorted, func(a, b SearchMatch) int { return b.Entry.At.Compare(a.Entry.At) })
	return sorted[:min(limit, len(sorted))]
}
