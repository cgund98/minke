//go:build fakeagent

package bootstrap

import (
	"log/slog"
	"os"
	"path/filepath"

	"github.com/cgund98/minke/backend/internal/adapters/claude"
	"github.com/cgund98/minke/backend/internal/adapters/fakeagent"
	"github.com/cgund98/minke/backend/internal/config"
	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

// newAgentRuntime returns the agent of the end-to-end tests. This build cannot run
// a real one. With MINKE_FAKE_AGENT=not_installed, the agent cannot start.
func newAgentRuntime(cfg config.Config, _ *sandbox.Service, _ *claude.SandboxFiles, _ *slog.Logger) (agent.Runtime, error) {
	installed := os.Getenv("MINKE_FAKE_AGENT") != "not_installed"
	return fakeagent.New(filepath.Join(cfg.AppPath, "fake-agent"), installed), nil
}
