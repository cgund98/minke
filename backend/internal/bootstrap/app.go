package bootstrap

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/cgund98/minke/backend/internal/adapters/agentprocess"
	"github.com/cgund98/minke/backend/internal/adapters/claude"
	"github.com/cgund98/minke/backend/internal/adapters/folders"
	"github.com/cgund98/minke/backend/internal/adapters/git"
	"github.com/cgund98/minke/backend/internal/adapters/hostsandbox"
	"github.com/cgund98/minke/backend/internal/adapters/sqlite"
	"github.com/cgund98/minke/backend/internal/adapters/sqlite/repo"
	"github.com/cgund98/minke/backend/internal/config"
	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/chat"
	"github.com/cgund98/minke/backend/internal/domain/events"
	"github.com/cgund98/minke/backend/internal/domain/project"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
	"github.com/cgund98/minke/backend/internal/domain/session"
)

// App is everything that runs behind the routes.
type App struct {
	Services

	database    *sqlite.Database
	sandboxes   *sandbox.Service
	supervisors *agent.SupervisorService
	closing     sync.Once
	closeErr    error
}

// NewApp opens the files and starts the services. That also repairs what a crash
// left behind.
func NewApp(ctx context.Context, cfg config.Config, logger *slog.Logger) (_ *App, err error) {
	database, err := sqlite.Open(ctx, cfg.DBPath())
	if err != nil {
		return nil, fmt.Errorf("open the database: %w", err)
	}
	transcripts, err := claudeTranscripts()
	if err != nil {
		return nil, errors.Join(err, database.Close())
	}
	hostRuntime, err := hostsandbox.New(filepath.Join(cfg.AppPath, "host-sandboxes"), logger)
	if err != nil {
		return nil, errors.Join(err, database.Close())
	}
	projectRepository := repo.NewProjectRepository(database)
	sessionRepository := repo.NewSessionRepository(database)
	engine := sandbox.NewService(sandbox.Options{
		Owner:      database.OwnerID(),
		Repository: repo.NewSandboxRepository(database),
		Workspace:  session.NewWorkspace(sessionRepository, folders.Checker{}),
		// Restricts nothing: agents can do all that the user can do.
		Runtime: hostRuntime,
		Logger:  logger,
	})
	bus := events.NewBus()
	claudeRuntime := claude.New(cfg.ClaudeCommand, transcripts, agentprocess.NewProcesses(engine, logger), logger)
	agentRepository := repo.NewAgentRepository(database)
	overview := agent.NewOverviewService(bus)
	supervisors := agent.NewSupervisorService(agent.SupervisorOptions{
		Runtime:    claudeRuntime,
		Repository: agentRepository,
		Sandbox:    agentprocess.NewSandboxes(engine),
		Overview:   overview,
		Chats:      chat.NewEventPublisher(bus),
		Logger:     logger,
	})
	chats := chat.NewService(chat.Options{
		Supervisors:  supervisors,
		Runtime:      claudeRuntime,
		Repository:   agentRepository,
		Transactions: sqlite.TransactionManager{Database: database},
		Logger:       logger,
	})
	app := &App{
		Services: Services{
			Chats: chats, Overview: overview, Events: bus,
			Projects: project.NewService(projectRepository, folders.Checker{}, git.Inspector{}),
			Sessions: session.NewService(sessionRepository, projectRepository, folders.Checker{}, engine, supervisors, logger),
		},
		database: database, sandboxes: engine, supervisors: supervisors,
	}
	// The engine first: the runner waits for it before it touches a session.
	if err := errors.Join(engine.Start(ctx), app.Sessions.Repair(ctx), supervisors.Start(ctx)); err != nil {
		return nil, errors.Join(fmt.Errorf("start: %w", err), app.Close(ctx))
	}
	return app, nil
}

// agentsCloseTimeout leaves the sandboxes their part of the time to close. An agent
// takes about 2 seconds at most, also when it hangs.
const agentsCloseTimeout = 3 * time.Second

// Close stops the agents, then their sandboxes, and closes the files last, because
// all of them write to the database until they have stopped. It takes about 5
// seconds at most.
func (a *App) Close(ctx context.Context) error {
	a.closing.Do(func() {
		agentsCtx, cancel := context.WithTimeout(ctx, agentsCloseTimeout)
		agentsErr := a.supervisors.Close(agentsCtx)
		cancel()
		a.sandboxes.Close(ctx)
		a.closeErr = errors.Join(agentsErr, a.database.Close())
	})
	return a.closeErr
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
