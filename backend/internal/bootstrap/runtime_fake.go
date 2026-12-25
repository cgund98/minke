//go:build fakeagent

package bootstrap

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/cgund98/minke/backend/internal/adapters/claude"
	"github.com/cgund98/minke/backend/internal/adapters/fakeagent"
	"github.com/cgund98/minke/backend/internal/adapters/folders"
	"github.com/cgund98/minke/backend/internal/config"
	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
	"github.com/cgund98/minke/backend/internal/domain/session"
)

// newAgentRuntime returns the agent of the end-to-end tests. This build cannot run
// a real one. With MINKE_FAKE_AGENT=not_installed, the agent cannot start.
func newAgentRuntime(cfg config.Config, _ *claude.HostCommand, _ session.Repository, engine *sandbox.Service, _ *claude.SandboxFiles, _ folders.Attachments, _ *slog.Logger) (agent.Runtime, error) {
	installed := os.Getenv("MINKE_FAKE_AGENT") != "not_installed"
	return fakeagent.New(filepath.Join(cfg.AppPath, "fake-agent"), installed, shellOf(engine)), nil
}

func shellOf(engine *sandbox.Service) fakeagent.Shell {
	return func(ctx context.Context, sessionID, script string) error {
		process, err := engine.StartProcess(ctx, sessionID, sandbox.ProcessID(rand.Text()), sandbox.Command{Args: []string{"sh", "-c", script}})
		if err != nil {
			return err
		}
		defer func() { _ = process.Close() }()
		said, err := io.ReadAll(process.Stderr())
		if err != nil {
			return err
		}
		if code, err := process.Wait(); err != nil || code != 0 {
			return fmt.Errorf("the script ended with %d: %s: %w", code, said, err)
		}
		return nil
	}
}
