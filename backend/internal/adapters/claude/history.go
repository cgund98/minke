package claude

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"

	"github.com/cgund98/minke/backend/internal/domain/agent"
)

const (
	// maxLine is the longest line that is read, of the stream and of a transcript.
	maxLine = 32 << 20
	// blocksPerLine leaves room for the entries of one line between two positions.
	blocksPerLine = 64
)

var conversationID = regexp.MustCompile(`^[0-9a-fA-F-]{36}$`)

// history reads the transcript of one conversation.
//
// The CLI only appends to the file. So history remembers where each line is, and
// a read looks at new lines only. The lines form a tree: going back to an earlier
// message starts a new branch, and only the newest branch is the conversation.
//
// The agent can write to the folder. So a file is opened inside it only, has to be
// a regular file, and nothing in it is trusted with more than being shown.
type history struct {
	// projects returns the CLI's folder of transcripts. It is another one once the session has
	// moved into a sandbox, or out of one.
	projects func() string
	id       agent.ConversationID

	mu      sync.Mutex // Held during reads of the file, which is local.
	path    string     // Within projects. Empty: not found yet.
	file    os.FileInfo
	scanned int64 // Up to here, whole lines are indexed.
	lines   []indexedLine
	byUUID  map[string]int
	started map[string]bool // Messages for which a tool began.
	leaf    string          // The newest entry of the conversation.
	branch  []int           // The lines of the conversation, in order. Nil: to be computed.
	parsed  map[int][]agent.Entry
}

type indexedLine struct {
	offset, length    int64
	uuid, parent      string
	modelMessage      string
	entries           int
	tools             []string // IDs of the calls and results in it.
	user, result      bool     // A person's message; a tool's result.
	assistant         bool
	open              bool // A turn that ends here was cut off.
	startsModelAnswer bool
}

func newHistory(projects func() string, id agent.ConversationID) *history {
	h := &history{projects: projects, id: id}
	h.reset()
	return h
}

func (h *history) reset() {
	h.file, h.scanned, h.lines, h.leaf, h.branch = nil, 0, nil, "", nil
	h.byUUID, h.started, h.parsed = map[string]int{}, map[string]bool{}, map[int][]agent.Entry{}
}

var errNoTranscript = errors.New("there is no transcript")

// open finds the transcript. Its folder is named after the agent's working folder,
// in a way that is the CLI's own business, so all folders are looked at.
func (h *history) open() (*os.File, error) {
	if !conversationID.MatchString(string(h.id)) {
		return nil, errNoTranscript
	}
	root, err := os.OpenRoot(h.projects())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errNoTranscript
	}
	if err != nil {
		return nil, err
	}
	defer root.Close() //nolint:errcheck // Nothing was written.
	if h.path != "" {
		if file, err := openRegular(root, h.path); err == nil {
			return file, nil
		}
		h.path = ""
	}
	folders, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, err
	}
	var failed error
	for _, folder := range folders {
		if !folder.IsDir() {
			continue // Also a link, which could lead elsewhere.
		}
		name := path.Join(folder.Name(), string(h.id)+".jsonl")
		file, err := openRegular(root, name)
		if err == nil {
			h.path = name
			return file, nil
		}
		// One bad folder must not hide the others. It only counts if none has the
		// transcript, because then it may be in there.
		if !errors.Is(err, fs.ErrNotExist) {
			failed = err
		}
	}
	return nil, cmp.Or(failed, errNoTranscript)
}

func openRegular(root *os.Root, name string) (*os.File, error) {
	// Without O_NONBLOCK, opening a named pipe would wait for a writer.
	file, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = fmt.Errorf("%s is not a regular file", name)
	}
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}

// read brings the index up to date and calls f with the open file. Without a
// transcript, f gets nil and an empty branch.
func (h *history) read(ctx context.Context, f func(io.ReaderAt) error) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	file, err := h.open()
	if errors.Is(err, errNoTranscript) {
		h.reset()
		return f(nil)
	}
	if err != nil {
		return err
	}
	defer file.Close() //nolint:errcheck // Nothing was written.
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if h.file == nil || !os.SameFile(h.file, info) || info.Size() < h.scanned {
		h.reset()
	}
	h.file = info
	if err := h.scan(ctx, io.NewSectionReader(file, h.scanned, info.Size()-h.scanned)); err != nil {
		return err
	}
	if h.branch == nil {
		h.computeBranch()
	}
	return f(file)
}

// ignoredPrefix starts lines that are long and only of use to the CLI.
var ignoredPrefix = []byte(`{"type":"api-request`)

func (h *history) scan(ctx context.Context, r io.Reader) error {
	reader := bufio.NewReaderSize(r, 256<<10)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		raw, length, err := readLine(reader)
		if errors.Is(err, io.EOF) {
			return nil // The rest is a line that is being written.
		}
		if err != nil {
			return err
		}
		offset := h.scanned
		h.scanned += length
		var l line
		if raw == nil || bytes.HasPrefix(raw, ignoredPrefix) || json.Unmarshal(raw, &l) != nil {
			continue
		}
		h.index(&l, offset, int64(len(raw)))
	}
}

// readLine returns a line without its end, and its length with it. A line above
// maxLine is nil.
func readLine(reader *bufio.Reader) (raw []byte, length int64, err error) {
	for {
		part, err := reader.ReadSlice('\n')
		length += int64(len(part))
		if length <= maxLine {
			raw = append(raw, part...)
		} else {
			raw = nil
		}
		switch {
		case errors.Is(err, bufio.ErrBufferFull):
		case err != nil:
			return raw, length, err
		case length > maxLine:
			return nil, length, nil
		default:
			return raw[:len(raw)-1], length, nil
		}
	}
}

func (h *history) index(l *line, offset, length int64) {
	switch {
	case l.Type == "call-started" && l.PromptUUID != "":
		h.started[l.PromptUUID] = true
	case l.Type == "last-prompt":
		if _, ok := h.byUUID[l.LeafUUID]; ok && h.leaf != l.LeafUUID {
			h.leaf, h.branch = l.LeafUUID, nil
		}
	}
	if l.UUID == "" || l.IsSidechain {
		return
	}
	if _, ok := h.byUUID[l.UUID]; ok {
		return // Written twice.
	}
	x := indexedLine{
		offset: offset, length: length, uuid: l.UUID, parent: l.ParentUUID,
		assistant: l.Type == "assistant", modelMessage: l.Message.ID,
	}
	if x.parent == "" {
		x.parent = l.LogicalParentUUID // Over a compaction.
	}
	for _, entry := range l.entries(false) {
		x.entries++
		switch entry.Kind {
		case agent.EntryUser:
			x.user, x.open = true, true
			h.byUUID[entry.ID] = len(h.lines) // Differs from the line's in a queued message.
		case agent.EntryToolResult:
			x.result, x.open = true, true
			x.tools = append(x.tools, entry.Result.CallID)
		case agent.EntryToolCall:
			x.open = true
			x.tools = append(x.tools, entry.Tool.ID)
		case agent.EntryText:
			x.open = l.Message.StopReason == "tool_use"
		default:
			x.open = false
		}
	}
	h.byUUID[l.UUID] = len(h.lines)
	h.lines = append(h.lines, x)
	h.leaf, h.branch = l.UUID, nil
}

// computeBranch walks from the newest entry to the first. Parallel tool calls
// fork the tree, too: every line of a model message on the way belongs to the
// conversation, and every result of its calls.
func (h *history) computeBranch() {
	on := make([]bool, len(h.lines))
	messages := map[string]bool{}
	for uuid := h.leaf; uuid != ""; {
		i, ok := h.byUUID[uuid]
		if !ok || on[i] { // The agent can write a circle.
			break
		}
		on[i] = true
		if h.lines[i].assistant {
			messages[h.lines[i].modelMessage] = true
		}
		uuid = h.lines[i].parent
	}
	h.branch = []int{}
	last := ""
	for i := range h.lines {
		x := &h.lines[i]
		if x.assistant && messages[x.modelMessage] {
			on[i] = true
		}
		if parent, ok := h.byUUID[x.parent]; ok && x.result && on[parent] {
			on[i] = true
		}
		if !on[i] || x.entries == 0 {
			continue
		}
		x.startsModelAnswer = x.assistant && x.modelMessage != last
		if x.assistant {
			last = x.modelMessage
		}
		h.branch = append(h.branch, i)
	}
}

// load returns the entries of the lines branch[from:to].
func (h *history) load(ctx context.Context, file io.ReaderAt, from, to int, full bool) ([]agent.Entry, error) {
	var entries []agent.Entry
	for _, i := range h.branch[from:to] {
		if known, ok := h.parsed[i]; ok && !full {
			entries = append(entries, known...)
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		x := h.lines[i]
		raw := make([]byte, x.length)
		if _, err := file.ReadAt(raw, x.offset); err != nil {
			return nil, err
		}
		var l line
		if err := json.Unmarshal(raw, &l); err != nil {
			return nil, err
		}
		found := l.entries(full)
		for n := range found {
			found[n].Position = x.offset*blocksPerLine + int64(min(n, blocksPerLine-1))
		}
		if !full {
			h.parsed[i] = found
		}
		entries = append(entries, found...)
	}
	return entries, nil
}

// pageStart returns where a page of at least limit entries that ends at to starts.
// It is never inside an answer of the model, or between a call and its result.
func (h *history) pageStart(to, limit int) int {
	count := 0
	for from := to - 1; from > 0; from-- {
		x := h.lines[h.branch[from]]
		count += x.entries
		if count >= limit && !x.result && (!x.assistant || x.startsModelAnswer) {
			return from
		}
	}
	return 0
}

func (h *history) page(ctx context.Context, file io.ReaderAt, from, to int) (agent.HistoryPage, error) {
	if from == to {
		return agent.HistoryPage{}, nil
	}
	entries, err := h.load(ctx, file, from, to, false)
	if err != nil {
		return agent.HistoryPage{}, err
	}
	return agent.HistoryPage{
		Entries: entries, HasOlder: from > 0,
		Start:          agent.PageCursor{Position: entries[0].Position, EntryID: entries[0].ID},
		TurnUnfinished: to == len(h.branch) && h.lines[h.branch[to-1]].open,
	}, nil
}

func (h *history) NewestPage(ctx context.Context, limit int, sent []agent.MessageID) (page agent.HistoryPage, deliveries map[agent.MessageID]agent.DeliveryStatus, err error) {
	err = h.read(ctx, func(file io.ReaderAt) error {
		return h.newest(ctx, file, h.pageStart(len(h.branch), limit), sent, &page, &deliveries)
	})
	return page, deliveries, err
}

func (h *history) PageFrom(ctx context.Context, cursor agent.PageCursor, sent []agent.MessageID) (page agent.HistoryPage, deliveries map[agent.MessageID]agent.DeliveryStatus, err error) {
	err = h.read(ctx, func(file io.ReaderAt) error {
		from, err := h.find(cursor)
		if err != nil {
			return err
		}
		return h.newest(ctx, file, from, sent, &page, &deliveries)
	})
	return page, deliveries, err
}

func (h *history) newest(ctx context.Context, file io.ReaderAt, from int, sent []agent.MessageID, page *agent.HistoryPage, deliveries *map[agent.MessageID]agent.DeliveryStatus) (err error) {
	*page, err = h.page(ctx, file, from, len(h.branch))
	*deliveries = h.deliveries(sent)
	for i := range h.parsed { // Only what the next read needs stays in memory.
		if from == len(h.branch) || i < h.branch[from] {
			delete(h.parsed, i)
		}
	}
	return err
}

func (h *history) PageBefore(ctx context.Context, cursor agent.PageCursor, limit int) (page agent.HistoryPage, err error) {
	err = h.read(ctx, func(file io.ReaderAt) error {
		to, err := h.find(cursor)
		if err != nil {
			return err
		}
		from := h.pageStart(to, limit)
		page, err = h.page(ctx, file, from, to)
		for _, i := range h.branch[from:to] {
			delete(h.parsed, i)
		}
		return err
	})
	return page, err
}

// find returns where in the branch a cursor is.
func (h *history) find(cursor agent.PageCursor) (int, error) {
	at, found := slices.BinarySearchFunc(h.branch, cursor.Position/blocksPerLine, func(i int, offset int64) int {
		return int(min(max(h.lines[i].offset-offset, -1), 1))
	})
	if found {
		uuid, _, _ := strings.Cut(cursor.EntryID, "#") // A line can have several entries.
		if i, ok := h.byUUID[uuid]; ok && i == h.branch[at] {
			return at, nil
		}
	}
	return 0, agent.ErrBranchChanged
}

func (h *history) deliveries(sent []agent.MessageID) map[agent.MessageID]agent.DeliveryStatus {
	statuses := make(map[agent.MessageID]agent.DeliveryStatus, len(sent))
	for _, id := range sent {
		at, stored := h.byUUID[string(id)]
		switch {
		case stored && slices.ContainsFunc(h.lines[at+1:], func(x indexedLine) bool { return x.assistant }):
			statuses[id] = agent.DeliveredAnswered
		case stored:
			statuses[id] = agent.DeliveredUnanswered
		case h.started[string(id)]:
			statuses[id] = agent.DeliveryUnknown
		default:
			statuses[id] = agent.NotDelivered
		}
	}
	return statuses
}

// FullEntries finds an entry by its ID, or a call and its result by the call's.
func (h *history) FullEntries(ctx context.Context, key string) (entries []agent.Entry, err error) {
	err = h.read(ctx, func(file io.ReaderAt) error {
		uuid, _, _ := strings.Cut(key, "#")
		for at, i := range h.branch {
			if h.lines[i].uuid != uuid && h.byUUID[uuid] != i && !slices.Contains(h.lines[i].tools, key) {
				continue
			}
			found, err := h.load(ctx, file, at, at+1, true)
			if err != nil {
				return err
			}
			for _, entry := range found {
				if entry.ID == key || entry.Tool != nil && entry.Tool.ID == key || entry.Result != nil && entry.Result.CallID == key {
					entries = append(entries, entry)
				}
			}
		}
		if len(entries) == 0 {
			return agent.ErrNoEntry
		}
		return nil
	})
	return entries, err
}

func (h *history) Search(ctx context.Context, words []string, limit int) (matches []agent.Entry, err error) {
	words = slices.Clone(words)
	for i := range words {
		words[i] = strings.ToLower(words[i])
	}
	err = h.read(ctx, func(file io.ReaderAt) error {
		for at := len(h.branch) - 1; at >= 0 && len(matches) < limit; at-- {
			found, err := h.load(ctx, file, at, at+1, true)
			if err != nil {
				return err
			}
			for _, entry := range slices.Backward(found) {
				if containsAll(searchable(entry), words) && len(matches) < limit {
					matches = append(matches, entry)
				}
			}
		}
		return nil
	})
	return matches, err
}

func searchable(entry agent.Entry) string {
	switch {
	case entry.Message != nil:
		return entry.Message.Text
	case entry.Tool != nil:
		return entry.Tool.Title + "\n" + entry.Tool.Description
	}
	return entry.Text
}

func containsAll(text string, words []string) bool {
	text = strings.ToLower(text)
	for _, word := range words {
		if !strings.Contains(text, word) {
			return false
		}
	}
	return true
}
