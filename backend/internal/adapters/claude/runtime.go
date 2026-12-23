// Package claude runs Claude Code: it speaks the CLI's stream of JSON lines, and
// reads the transcripts that the CLI writes.
package claude

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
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
	command   string // Name or path of the CLI.
	projects  string
	processes agentprocess.Starter
	logger    *slog.Logger
}

var _ agent.Runtime = (*Runtime)(nil)

// New returns a Runtime. projects is the folder in which the CLI keeps its
// transcripts, as this program sees it.
func New(command, projects string, processes agentprocess.Starter, logger *slog.Logger) *Runtime {
	return &Runtime{command: command, projects: projects, processes: processes, logger: logger}
}

// Name returns the name that is stored with a session.
func (r *Runtime) Name() string { return "claude" }

// NewHistory returns a reader of the conversation's transcript.
func (r *Runtime) NewHistory(id agent.ConversationID) agent.ConversationHistory {
	return newHistory(r.projects, id)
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
	if r.hasTranscript(options.ConversationID) {
		running, err := r.start(ctx, options, options.ConversationID, "--resume")
		if !errors.Is(err, errNoConversation) {
			return running, err
		}
	}
	return r.start(ctx, options, agent.ConversationID(uuid.NewString()), "--session-id")
}

func (r *Runtime) hasTranscript(id agent.ConversationID) bool {
	file, err := newHistory(r.projects, id).open()
	if err != nil {
		// Also when it cannot be read: then the CLI decides.
		return !errors.Is(err, errNoTranscript)
	}
	_ = file.Close()
	return true
}

func (r *Runtime) start(ctx context.Context, options agent.StartOptions, id agent.ConversationID, flag string) (agent.RunningAgent, error) {
	process, err := r.processes.Start(ctx, options.SessionID, options.RunID, agentprocess.Command{
		Args: []string{
			r.command, "-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
			"--include-partial-messages", "--replay-user-messages",
			"--permission-prompt-tool", "stdio", "--permission-mode", "manual", flag, string(id),
		},
		// Undocumented: a message is saved at once. Without it, 100 ms later.
		Env: []string{"CLAUDE_CODE_EAGER_FLUSH=1"},
	})
	if errors.Is(err, exec.ErrNotFound) {
		return nil, fmt.Errorf("%w: there is no program %q on the PATH", agent.ErrNotInstalled, r.command)
	}
	if err != nil {
		return nil, err
	}
	a := newRunning(id, process, r.logger.With("session", options.SessionID))
	go a.read()
	var info struct {
		Models []struct {
			Value       string   `json:"value"`
			DisplayName string   `json:"displayName"`
			Description string   `json:"description"`
			Efforts     []string `json:"supportedEffortLevels"`
		} `json:"models"`
	}
	if err := a.control(ctx, map[string]any{"subtype": "initialize"}, &info); err != nil {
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
	models := make([]agent.Model, len(info.Models))
	for i, m := range info.Models {
		models[i] = agent.Model{ID: m.Value, Name: m.DisplayName, Description: m.Description, Efforts: m.Efforts}
	}
	a.firstEvent <- agent.Event{Models: models}
	return a, nil
}
