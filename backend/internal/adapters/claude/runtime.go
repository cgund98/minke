// Package claude runs Claude Code: it speaks the CLI's stream of JSON lines, and
// reads the transcripts that the CLI writes.
package claude

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/cgund98/minke/backend/internal/adapters/agentprocess"
	"github.com/cgund98/minke/backend/internal/domain/agent"
)

// startTimeout bounds how long the CLI may take to answer for the first time.
const startTimeout = 45 * time.Second

// Runtime is the agent.Runtime for Claude Code.
type Runtime struct {
	installed func(sessionID string) Installation
	processes agentprocess.Starter
	logger    *slog.Logger
}

var _ agent.Runtime = (*Runtime)(nil)

// Installation is the CLI that a session uses. It depends on the session's sandbox.
type Installation struct {
	Command     []string // The CLI, and what comes before its arguments.
	Transcripts string   // The CLI's folder of transcripts, as this program sees it.
	// Attachments is the folder with what the user attached to messages, which the CLI
	// may read without asking.
	Attachments string
	// Isolated means that it runs where it cannot harm the computer. Then it asks nobody
	// before it uses a tool.
	Isolated bool
}

// New returns a Runtime. installed must not wait.
func New(installed func(sessionID string) Installation, processes agentprocess.Starter, logger *slog.Logger) *Runtime {
	return &Runtime{installed: installed, processes: processes, logger: logger}
}

// Name returns the name that is stored with a session.
func (r *Runtime) Name() string { return "claude" }

// NewHistory returns a reader of the conversation's transcript.
func (r *Runtime) NewHistory(sessionID string, id agent.ConversationID) agent.ConversationHistory {
	return newHistory(func() string { return r.installed(sessionID).Transcripts }, id)
}

// StopLeftoverProcesses ends what an earlier Minke left in the session.
func (r *Runtime) StopLeftoverProcesses(ctx context.Context, sessionID string) error {
	return r.processes.StopLeftovers(ctx, sessionID)
}

var errNoConversation = errors.New("the CLI does not know the conversation")

// Start resumes the conversation. A CLI that was killed in its first moments leaves
// an ID that can be neither resumed nor used again, so then a new one begins.
func (r *Runtime) Start(ctx context.Context, options agent.StartOptions) (agent.RunningAgent, error) {
	ctx, cancel := context.WithTimeout(ctx, startTimeout)
	defer cancel()
	if hasTranscript(r.installed(options.SessionID).Transcripts, options.ConversationID) {
		running, err := r.start(ctx, options, options.ConversationID, "--resume")
		if !errors.Is(err, errNoConversation) {
			return running, err
		}
	}
	return r.start(ctx, options, agent.ConversationID(uuid.NewString()), "--session-id")
}

// in is for a history whose folder stays the same.
func in(folder string) func() string { return func() string { return folder } }

func hasTranscript(folder string, id agent.ConversationID) bool {
	file, err := newHistory(in(folder), id).open()
	if err != nil {
		// Also when it cannot be read: then the CLI decides.
		return !errors.Is(err, errNoTranscript)
	}
	_ = file.Close()
	return true
}

// aboutMinke is added to the system prompt of the CLI, which takes a terminal for granted.
const aboutMinke = `You are talking to the user in Minke, a desktop app, not in a terminal. Minke shows pictures in the conversation. ` +
	`To show the user one, save it as PNG, JPEG, GIF, or WebP in the working directory, and write it as a Markdown image with its relative path, on a line of its own: ` +
	`![Dark theme](shots/dark.png). Minke does not load pictures from the web, so download one before you show it. Use a new file name for each version.`

func (r *Runtime) start(ctx context.Context, options agent.StartOptions, id agent.ConversationID, flag string) (agent.RunningAgent, error) {
	installed := r.installed(options.SessionID)
	command, permissions := installed.Command, "manual"
	if installed.Isolated {
		permissions = "bypassPermissions"
	}
	args := append(slices.Clip(command),
		"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
		"--include-partial-messages", "--replay-user-messages",
		// Questions of the agent come this way too, in both modes.
		"--permission-prompt-tool", "stdio", "--permission-mode", permissions,
		"--append-system-prompt", aboutMinke,
	)
	if !installed.Isolated {
		// It has to be there when the CLI starts. In a sandbox, it is.
		if err := os.MkdirAll(installed.Attachments, 0o700); err != nil {
			return nil, err
		}
		args = append(args, "--add-dir", installed.Attachments)
	}
	process, err := r.processes.Start(ctx, options.SessionID, options.RunID, agentprocess.Command{
		Args: append(args, flag, string(id)),
		// Undocumented: a message is saved at once. Without it, 100 ms later.
		Env: []string{"CLAUDE_CODE_EAGER_FLUSH=1"},
	})
	if errors.Is(err, exec.ErrNotFound) {
		return nil, fmt.Errorf("%w: there is no program %q on the PATH", agent.ErrNotInstalled, command[0])
	}
	if err != nil {
		return nil, err
	}
	a := newRunning(id, process, r.logger.With("session", options.SessionID))
	go a.read()
	if err := a.control(ctx, map[string]any{"subtype": "initialize"}, nil); err != nil {
		// The caller never gets this agent, so its events end here.
		stopErr := process.Kill(context.WithoutCancel(ctx))
		for range a.events { //nolint:revive // Read to the end.
		}
		output := process.ErrorOutput()
		switch {
		case stopErr != nil:
			return nil, errors.Join(err, stopErr)
		case strings.Contains(output, "No conversation found"):
			return nil, errNoConversation
		case output != "" && ctx.Err() == nil:
			return nil, errors.New(output)
		}
		return nil, fmt.Errorf("the CLI did not answer: %w", err)
	}
	return a, nil
}
