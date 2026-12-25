package claude

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"

	"github.com/cgund98/minke/backend/internal/domain/agent"
)

// maxSubagentNote is the longest file beside a subagent's transcript that is read.
const maxSubagentNote = 1 << 20

// The CLI keeps a transcript for each subagent in <conversation>/subagents/, beside the
// conversation's own: agent-<id>.jsonl, and agent-<id>.meta.json, which names the call
// that started it.
const (
	transcriptEnd   = ".jsonl"
	subagentNoteEnd = ".meta.json"
)

// SubagentEntries reads the subagent's whole transcript. Nothing of it is remembered.
func (h *history) SubagentEntries(ctx context.Context, callID string, full bool) ([]agent.Entry, error) {
	file, err := h.openSubagent(ctx, callID)
	if err != nil || file == nil {
		return nil, err
	}
	defer file.Close() //nolint:errcheck // Nothing was written.
	reader := bufio.NewReaderSize(file, 256<<10)
	var entries []agent.Entry
	var offset int64
	known := map[string]bool{}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		raw, length, err := readLine(reader)
		if errors.Is(err, io.EOF) {
			return entries, nil // The rest is a line that is being written.
		}
		if err != nil {
			return nil, err
		}
		start := offset
		offset += length
		var l line
		if raw == nil || json.Unmarshal(raw, &l) != nil || known[l.UUID] {
			continue
		}
		known[l.UUID] = true
		l.IsSidechain = false // All of this file is.
		for n, entry := range l.entries(full) {
			entry.Position = start*blocksPerLine + int64(min(n, blocksPerLine-1))
			entries = append(entries, entry)
		}
	}
}

// openSubagent returns nil when the CLI keeps nothing about that subagent.
func (h *history) openSubagent(ctx context.Context, callID string) (*os.File, error) {
	folder, err := h.subagentsFolder()
	if err != nil || folder == "" {
		return nil, err
	}
	root, err := os.OpenRoot(h.projects())
	if err != nil {
		return nil, err
	}
	defer root.Close() //nolint:errcheck // Nothing was written.
	files, err := fs.ReadDir(root.FS(), folder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		name, isNote := strings.CutSuffix(file.Name(), subagentNoteEnd)
		if !isNote || startedBy(root, path.Join(folder, file.Name())) != callID {
			continue
		}
		transcript, err := openRegular(root, path.Join(folder, name+transcriptEnd))
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil // It has not begun.
		}
		return transcript, err
	}
	return nil, nil
}

// subagentsFolder is empty when there is no transcript.
func (h *history) subagentsFolder() (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	file, err := h.open()
	if errors.Is(err, errNoTranscript) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	_ = file.Close()
	return path.Join(strings.TrimSuffix(h.path, transcriptEnd), "subagents"), nil
}

// startedBy returns the ID of the call that started a subagent. A note that cannot be
// read names none, and does not hide the others.
func startedBy(root *os.Root, name string) string {
	file, err := openRegular(root, name)
	if err != nil {
		return ""
	}
	defer file.Close() //nolint:errcheck // Nothing was written.
	var note struct {
		ToolUseID string `json:"toolUseId"`
	}
	if json.NewDecoder(io.LimitReader(file, maxSubagentNote)).Decode(&note) != nil {
		return ""
	}
	return note.ToolUseID
}

func (h *history) FindCalls(ctx context.Context, text string) (places []agent.CallPlace, err error) {
	var subagents []string
	err = h.read(ctx, func(file io.ReaderAt) error {
		known := map[string]bool{}
		for at := range h.branch {
			found, err := h.load(ctx, file, at, at+1, true)
			if err != nil {
				return err
			}
			for _, entry := range found {
				if entry.Tool != nil && entry.Tool.Kind == agent.ToolAgent {
					subagents = append(subagents, entry.Tool.ID)
				}
			}
			// A call and its result are on different lines.
			for _, id := range agent.CallsContaining(found, text) {
				if !known[id] {
					known[id] = true
					places = append(places, agent.CallPlace{Key: id})
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, id := range subagents {
		entries, err := h.SubagentEntries(ctx, id, true)
		if err != nil {
			return nil, err
		}
		for _, key := range agent.CallsContaining(entries, text) {
			places = append(places, agent.CallPlace{Key: key, Inside: id})
		}
	}
	return places, nil
}
