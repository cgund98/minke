package claude

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/adapters/agentprocess"
	"github.com/cgund98/minke/backend/internal/domain/agent"
)

// oneAnswer is a CLI that reads its whole input, then prints output and ends.
type oneAnswer struct {
	fakeStarter
	output, errorOutput string
	input               string
	hangs               bool
}

func (s *oneAnswer) Start(_ context.Context, _, _ string, command agentprocess.Command) (agentprocess.Process, error) {
	input, stdin := io.Pipe()
	stdout, output := io.Pipe()
	p := &fakeProcess{args: command.Args, stdin: stdin, stdout: stdout, output: output, done: make(chan struct{}), errorOutput: s.errorOutput}
	s.processes = append(s.processes, p)
	go func() {
		text, _ := io.ReadAll(input)
		s.input = string(text)
		if !s.hangs {
			_, _ = io.WriteString(output, s.output)
			p.exit()
		}
	}()
	return p, nil
}

func ask(ctx context.Context, starter agentprocess.Starter) (string, error) {
	runtime := New(claudeWith(""), starter, slog.New(slog.DiscardHandler))
	return runtime.Ask(ctx, agent.OneOffQuestion{SessionID: "s1", Instructions: "Be short.", Text: "What?"})
}

func TestAsk(t *testing.T) {
	t.Parallel()
	starter := &oneAnswer{output: `{"type":"result","is_error":false,"result":"That."}`}
	answer, err := ask(t.Context(), starter)
	require.NoError(t, err)
	assert.Equal(t, "That.", answer)
	assert.Equal(t, "What?", starter.input)
	args := starter.processes[0].args
	assert.Subset(t, args, []string{"--safe-mode", "--no-session-persistence", "Be short."})
	assert.NotContains(t, args, "What?", "every program can read the arguments of others")
}

func TestAskSaysWhyThereIsNoAnswer(t *testing.T) {
	t.Parallel()
	for want, starter := range map[string]*oneAnswer{
		"Not logged in":     {output: `{"type":"result","is_error":true,"result":"Not logged in"}`},
		"unknown option":    {errorOutput: "unknown option"},
		"without an answer": {output: "{}"},
	} {
		_, err := ask(t.Context(), starter)
		var noAnswer *agent.AnswerError
		require.ErrorAs(t, err, &noAnswer)
		assert.Contains(t, noAnswer.Message, want)
	}
	_, err := ask(t.Context(), &missingProgram{})
	require.ErrorIs(t, err, agent.ErrNotInstalled)
}

func TestAskThatIsGivenUpEndsTheCLI(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	starter := &oneAnswer{hangs: true}
	cancel()
	_, err := ask(ctx, starter)
	require.ErrorIs(t, err, context.Canceled)
	assert.True(t, starter.processes[0].killed)
}
