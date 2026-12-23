//go:build !fakeagent

package bootstrap

import (
	"cmp"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/cgund98/minke/backend/internal/adapters/agentprocess"
	"github.com/cgund98/minke/backend/internal/adapters/claude"
	"github.com/cgund98/minke/backend/internal/config"
	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

func newAgentRuntime(cfg config.Config, engine *sandbox.Service, logger *slog.Logger) (agent.Runtime, error) {
	transcripts, err := claudeTranscripts()
	if err != nil {
		return nil, err
	}
	return claude.New(cfg.ClaudeCommand, transcripts, agentprocess.NewProcesses(engine, logger), logger), nil
}

// claudeTranscripts returns where Claude's CLI keeps its conversations. It runs on
// this computer, so it looks at the same variable.
func claudeTranscripts() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cmp.Or(os.Getenv("CLAUDE_CONFIG_DIR"), filepath.Join(home, ".claude")), "projects"), nil
}
