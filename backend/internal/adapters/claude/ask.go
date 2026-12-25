package claude

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"

	"github.com/google/uuid"

	"github.com/cgund98/minke/backend/internal/adapters/agentprocess"
	"github.com/cgund98/minke/backend/internal/domain/agent"
)

// maxAnswer is more than any answer that somebody would want to read.
const maxAnswer = 1 << 20

// Ask runs a CLI of its own for one question. It loads none of the user's hooks, plugins,
// or MCP servers, which could act or take long, and it saves no transcript.
func (r *Runtime) Ask(ctx context.Context, q agent.OneOffQuestion) (string, error) {
	installed := r.installed(q.SessionID)
	if err := installed.checkPath(); err != nil {
		return "", err
	}
	var env []string
	if !installed.Isolated {
		env = besidePath(installed.Command[0])
	}
	process, err := r.processes.Start(ctx, q.SessionID, uuid.NewString(), agentprocess.Command{Env: env, Args: append(slices.Clip(installed.Command),
		"-p", "--output-format", "json", "--tools", "", "--safe-mode", "--no-session-persistence",
		"--system-prompt", q.Instructions,
	)})
	if err != nil {
		return "", installed.startError(err)
	}
	// Ending it also ends a read or write that waits for it.
	stop := context.AfterFunc(ctx, func() { _ = process.Kill(context.WithoutCancel(ctx)) })
	defer stop()
	_, writeErr := io.WriteString(process.Stdin(), q.Text)
	writeErr = errors.Join(writeErr, process.Stdin().Close())
	output, readErr := io.ReadAll(io.LimitReader(process.Stdout(), maxAnswer))
	killErr := process.Kill(context.WithoutCancel(ctx)) // It has ended, unless it says too much.
	if ctx.Err() != nil {
		return "", ctx.Err()
	}

	// One that refuses, such as without a sign-in, says why in its result.
	var answer struct {
		Result  string `json:"result"`
		IsError bool   `json:"is_error"`
	}
	if json.Unmarshal(output, &answer) == nil && answer.Result != "" {
		if answer.IsError {
			return "", &agent.AnswerError{Message: answer.Result}
		}
		return answer.Result, nil
	}
	if text := process.ErrorOutput(); text != "" {
		return "", &agent.AnswerError{Message: text}
	}
	return "", errors.Join(&agent.AnswerError{Message: "Claude Code ended without an answer."}, writeErr, readErr, killErr)
}
