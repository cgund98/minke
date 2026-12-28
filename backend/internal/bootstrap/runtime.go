//go:build !fakeagent

package bootstrap

import (
	"context"
	"log/slog"
	"path/filepath"

	"github.com/cgund98/minke/backend/internal/adapters/agentprocess"
	"github.com/cgund98/minke/backend/internal/adapters/claude"
	"github.com/cgund98/minke/backend/internal/adapters/folders"
	"github.com/cgund98/minke/backend/internal/adapters/guest"
	"github.com/cgund98/minke/backend/internal/config"
	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
	"github.com/cgund98/minke/backend/internal/domain/session"
)

func newAgentRuntime(_ config.Config, hostClaude *claude.HostCommand, sessions session.Repository, engine *sandbox.Service, files *claude.SandboxFiles, attachments folders.Attachments, logger *slog.Logger) (agent.Runtime, error) {
	settings, err := claudeSettings()
	if err != nil {
		return nil, err
	}
	onHost := claude.Installation{Transcripts: filepath.Join(settings, "projects")}
	installed := func(sessionID string) claude.Installation {
		// A session without a sandbox has no agent either, and no transcript.
		if status, err := engine.Status(sessionID); err == nil && status.Runtime.Isolated() {
			return claude.Installation{
				Command: []string{guest.Command, "claude"}, Transcripts: files.Transcripts(sessionID), Isolated: true,
				AddDirs: claude.SkillDirs(engine.Skills(sessionID)),
			}
		}
		installation := onHost
		installation.Command = []string{hostClaude.Program()}
		installation.Attachments = attachments.SentFolder(sessionID)
		return installation
	}
	runtime := claude.New(installed, agentprocess.NewProcesses(engine, logger), logger)
	runtime.InProject(func(ctx context.Context, sessionID string) (bool, error) {
		found, err := sessions.GetByID(ctx, sessionID)
		return err == nil && found.Worktree == nil, err
	})
	return runtime, nil
}
