//go:build !fakeagent

package bootstrap

import (
	"log/slog"
	"path/filepath"

	"github.com/cgund98/minke/backend/internal/adapters/agentprocess"
	"github.com/cgund98/minke/backend/internal/adapters/claude"
	"github.com/cgund98/minke/backend/internal/adapters/docker"
	"github.com/cgund98/minke/backend/internal/adapters/folders"
	"github.com/cgund98/minke/backend/internal/config"
	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

func newAgentRuntime(cfg config.Config, engine *sandbox.Service, files *claude.SandboxFiles, attachments folders.Attachments, logger *slog.Logger) (agent.Runtime, error) {
	settings, err := claudeSettings()
	if err != nil {
		return nil, err
	}
	onHost := claude.Installation{Command: []string{cfg.ClaudeCommand}, Transcripts: filepath.Join(settings, "projects")}
	installed := func(sessionID string) claude.Installation {
		// A session without a sandbox has no agent either, and no transcript.
		if status, err := engine.Status(sessionID); err == nil && status.Runtime.Isolated() {
			return claude.Installation{Command: []string{docker.GuestCommand, "claude"}, Transcripts: files.Transcripts(sessionID), Isolated: true}
		}
		installation := onHost
		installation.Attachments = attachments.SentFolder(sessionID)
		return installation
	}
	return claude.New(installed, agentprocess.NewProcesses(engine, logger), logger), nil
}
