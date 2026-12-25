package agentprocess

import (
	"context"
	"errors"
	"slices"

	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

// Sandboxes shows the engine's sandboxes to the agent runner.
type Sandboxes struct{ engine *sandbox.Service }

var _ agent.SessionSandbox = (*Sandboxes)(nil)

// NewSandboxes returns the runner's view of the engine.
func NewSandboxes(engine *sandbox.Service) *Sandboxes { return &Sandboxes{engine: engine} }

// EnsureRunning starts the session's sandbox, or joins a start under way.
func (s *Sandboxes) EnsureRunning(ctx context.Context, sessionID string) error {
	err := s.engine.Do(ctx, sessionID, sandbox.CommandStart)
	switch {
	case errors.Is(err, sandbox.ErrReplaced), errors.Is(err, sandbox.ErrDeleting):
		return agent.ErrSandboxStopped
	case errors.Is(err, sandbox.ErrUnavailable):
		return agent.ErrSandboxUnavailable
	case errors.Is(err, sandbox.ErrClosing):
		return context.Canceled // The runner closes first, so nobody is told.
	}
	return err
}

// Status never waits.
func (s *Sandboxes) Status(sessionID string) agent.SandboxStatus {
	status, err := s.engine.Status(sessionID)
	if err != nil {
		return agent.SandboxStatus{} // Deleted.
	}
	return agent.SandboxStatus{
		Available: status.Phase != sandbox.PhaseUnavailable,
		// With a failure, the settings could not be applied. Taken for ready, it would be
		// tried again without end.
		Running:    status.Phase == sandbox.PhaseRunning && status.Failure == nil,
		Restarting: slices.Contains([]sandbox.CommandKind{sandbox.CommandRestart, sandbox.CommandRebuild, sandbox.CommandSwitch}, status.Operation),
		Stage:      stageText[status.Stage],
	}
}

var stageText = map[sandbox.Stage]string{
	sandbox.StageFolder:  "Creating the worktree",
	sandbox.StageSandbox: "Starting the sandbox",
	sandbox.StageCheck:   "Checking the image",
	sandbox.StageSetup:   "Running the setup",
}

// WatchChanges passes on which sandboxes have changed, until ctx ends.
func (s *Sandboxes) WatchChanges(ctx context.Context, changed func(sessionID string)) {
	changes := s.engine.Subscribe()
	defer changes.Close()
	for {
		select {
		case <-ctx.Done():
			return
		case <-changes.Wake():
			for _, id := range changes.Take() {
				changed(id)
			}
		}
	}
}
