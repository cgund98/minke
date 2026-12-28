package agent

import (
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// conversation is what the CLI said, in its order.
func conversation() []Entry {
	var entries []Entry
	add := func(e Entry) { entries = append(entries, e) }
	for turn := range 4 {
		id := func(s string) string { return fmt.Sprintf("%s%d", s, turn) }
		add(Entry{ID: id("user"), Kind: EntryUser, Message: &Message{ID: MessageID(id("user")), Text: "hi"}})
		add(Entry{ID: id("text"), Kind: EntryText, ModelMessageID: id("model"), Text: "I will look"})
		add(Entry{ID: id("call"), Kind: EntryToolCall, ModelMessageID: id("model"), Tool: &ToolCall{ID: id("tool"), Name: "Bash"}})
		add(Entry{ID: id("result"), Kind: EntryToolResult, Result: &ToolResult{CallID: id("tool"), Output: "ok"}})
		add(Entry{ID: id("done"), Kind: EntryText, ModelMessageID: id("model2"), Text: "Done"})
	}
	for i := range entries {
		entries[i].Position = int64(i+1) * 64
	}
	return entries
}

type drawn struct {
	key, text, output string
	kind              ItemKind
}

func draw(items []ChatItem) (rows []drawn) {
	for _, item := range items {
		row := drawn{key: item.Key, text: item.Text, kind: item.Kind}
		if item.Result != nil {
			row.output = item.Result.Output
		}
		rows = append(rows, row)
	}
	return rows
}

// The chat has to be the same however much of it the history has already.
func TestChatIsTheSameFromAnyMixOfSources(t *testing.T) {
	entries := conversation()
	want := draw(BuildChatItems(HistoryPage{Entries: entries}, LiveActivity{}, nil))
	require.Len(t, want, 16)
	for saved := range len(entries) + 1 {
		// The stream may also repeat what is saved already.
		for repeated := range saved + 1 {
			live := LiveActivity{TurnRunning: true}
			for i, entry := range entries[saved-repeated:] {
				entry.Position = liveOrder + int64(i)
				live.Settled = append(live.Settled, entry)
			}
			page := HistoryPage{Entries: entries[:saved]}
			items := BuildChatItems(page, live, nil)
			require.Equal(t, want, draw(items), "%d saved, %d repeated", saved, repeated)
			for i := 1; i < len(items); i++ {
				require.Less(t, items[i-1].Order, items[i].Order)
			}
			live.Settled = live.withoutSaved(page)
			require.Equal(t, items, BuildChatItems(page, live, nil), "dropping what is saved changes nothing")
		}
	}
}

func TestBuildChatItems(t *testing.T) {
	user := func(id string) Entry { return Entry{ID: id, Kind: EntryUser, Message: &Message{ID: MessageID(id)}} }
	stop := Entry{ID: "stop", Kind: EntryInterrupted}

	t.Run("partial text gives way to the settled one", func(t *testing.T) {
		live := LiveActivity{Partial: &PartialText{ModelMessageID: "m", Text: "Hel"}}
		items := BuildChatItems(HistoryPage{}, live, nil)
		require.Len(t, items, 1)
		assert.True(t, items[0].Open)
		live.Settled = []Entry{{ID: "a", Kind: EntryText, ModelMessageID: "m", Text: "Hello"}}
		assert.Equal(t, []drawn{{key: "a", text: "Hello", kind: ItemText}}, draw(BuildChatItems(HistoryPage{}, live, nil)))
	})
	t.Run("an interruption between two messages is not drawn", func(t *testing.T) {
		assert.Len(t, BuildChatItems(HistoryPage{Entries: []Entry{user("a"), stop, user("b")}}, LiveActivity{}, nil), 2)
		assert.Len(t, BuildChatItems(HistoryPage{Entries: []Entry{user("a"), stop}}, LiveActivity{}, nil), 2)
	})
	t.Run("a waiting message that was delivered is drawn once", func(t *testing.T) {
		waiting := []WaitingMessage{{Message: Message{ID: "a"}, Delivery: DeliverySending}}
		items := BuildChatItems(HistoryPage{Entries: []Entry{user("a")}}, LiveActivity{}, waiting)
		require.Len(t, items, 1)
		assert.Equal(t, DeliveryDone, items[0].Delivery)
	})
	t.Run("only a call of the running turn is open", func(t *testing.T) {
		call := func(id string) Entry { return Entry{ID: id, Kind: EntryToolCall, Tool: &ToolCall{ID: "t" + id}} }
		page := HistoryPage{Entries: []Entry{user("a"), call("1"), user("b"), call("2")}}
		items := BuildChatItems(page, LiveActivity{TurnRunning: true}, nil)
		assert.False(t, items[1].Open)
		assert.True(t, items[3].Open)
		assert.False(t, BuildChatItems(page, LiveActivity{}, nil)[3].Open)
	})
}

// A reader that starts anywhere and applies every later change has the list.
func TestRevisionedListChanges(t *testing.T) {
	list := NewRevisionedList[int]()
	revision, have := uint64(0), map[string]Row[int]{}
	for i := range 2000 {
		if i%100 == 50 {
			snapshot := list.Snapshot()
			revision, have = snapshot.Revision, map[string]Row[int]{}
			for _, row := range snapshot.Rows {
				have[row.Key] = row
			}
		}
		var rows []Row[int]
		for key := range 5 {
			if rand.IntN(3) > 0 {
				rows = append(rows, Row[int]{Key: fmt.Sprint(key), Order: int64(key), Value: rand.IntN(2)})
			}
		}
		change, changed := list.ReplaceRows(rows)
		if changed {
			require.Equal(t, revision, change.PreviousRevision)
			revision = change.Revision
			for _, row := range change.Rows {
				have[row.Key] = row
			}
			for _, key := range change.Removed {
				delete(have, key)
			}
		}
		snapshot := list.Snapshot()
		require.Equal(t, revision, snapshot.Revision)
		require.Len(t, have, len(snapshot.Rows))
		for _, row := range snapshot.Rows {
			require.Equal(t, row, have[row.Key])
		}
	}
	list.ReplaceRows([]Row[int]{{Key: "old", Order: 1}, {Key: "new", Order: 2}})
	list.ForgetBefore(2)
	_, changed := list.ReplaceRows([]Row[int]{{Key: "new", Order: 2}})
	assert.False(t, changed, "readers keep the old rows that they have")
}

func TestAnAgentThatStartsASkillFollowsIt(t *testing.T) {
	skill := Entry{ID: "a", Kind: EntryUser, Message: &Message{ID: "a", Skill: "write-pr"}}
	assert.Equal(t, "Following write-pr", describeActivity(BuildChatItems(HistoryPage{Entries: []Entry{skill}}, LiveActivity{TurnRunning: true}, nil)))
	plain := Entry{ID: "b", Kind: EntryUser, Message: &Message{ID: "b", Text: "hi"}}
	assert.Equal(t, "Thinking", describeActivity(BuildChatItems(HistoryPage{Entries: []Entry{plain}}, LiveActivity{TurnRunning: true}, nil)))
	text := Entry{ID: "c", Kind: EntryText, Text: "Reading it"}
	assert.Equal(t, "Thinking", describeActivity(BuildChatItems(HistoryPage{Entries: []Entry{skill, text}}, LiveActivity{TurnRunning: true}, nil)), "once something followed, the skill is no longer the news")
}
