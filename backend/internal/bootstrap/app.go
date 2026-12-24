package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"sync"
	"time"

	"github.com/cgund98/minke/backend/internal/adapters/agentprocess"
	"github.com/cgund98/minke/backend/internal/adapters/folders"
	"github.com/cgund98/minke/backend/internal/adapters/git"
	"github.com/cgund98/minke/backend/internal/adapters/hostsandbox"
	"github.com/cgund98/minke/backend/internal/adapters/sqlite"
	"github.com/cgund98/minke/backend/internal/adapters/sqlite/repo"
	"github.com/cgund98/minke/backend/internal/config"
	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/branch"
	"github.com/cgund98/minke/backend/internal/domain/chat"
	"github.com/cgund98/minke/backend/internal/domain/events"
	"github.com/cgund98/minke/backend/internal/domain/project"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
	"github.com/cgund98/minke/backend/internal/domain/session"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
	"github.com/cgund98/minke/backend/internal/domain/worktreefiles"
)

// App is everything that runs behind the routes.
type App struct {
	Services

	database    *sqlite.Database
	worktrees   *worktree.Service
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
	hostRuntime, err := hostsandbox.New(filepath.Join(cfg.AppPath, "host-sandboxes"), logger)
	if err != nil {
		return nil, errors.Join(err, database.Close())
	}
	projectRepository := repo.NewProjectRepository(database)
	sessionRepository := repo.NewSessionRepository(database)
	worktreeRepository := repo.NewWorktreeRepository(database)
	bus := events.NewBus()
	worktrees := worktree.NewService(worktreeRepository, git.Worktrees{}, bus, logger)
	turns := worktree.NewTurns()
	engine := sandbox.NewService(sandbox.Options{
		Owner:      database.OwnerID(),
		Repository: repo.NewSandboxRepository(database),
		Workspace:  session.NewWorkspace(sessionRepository, worktrees),
		// Restricts nothing: agents can do all that the user can do.
		Runtime: hostRuntime,
		Logger:  logger,
	})
	agentRuntime, err := newAgentRuntime(cfg, engine, logger)
	if err != nil {
		return nil, errors.Join(err, database.Close())
	}
	agentRepository := repo.NewAgentRepository(database)
	overview := agent.NewOverviewService(bus)
	sandboxes := agentprocess.NewSandboxes(engine)
	supervisors := agent.NewSupervisorService(agent.SupervisorOptions{
		Runtime:    agentRuntime,
		Repository: agentRepository,
		Sandbox:    sandboxes,
		Turns:      turns,
		Notes:      worktrees,
		Overview:   overview,
		Chats:      chat.NewEventPublisher(bus),
		Logger:     logger,
	})
	branches := branch.NewService(branch.Options{
		Repository: repo.NewBranchRepository(database), Worktrees: worktrees, Git: git.Branches{}, Turns: turns, Logger: logger,
		Agent: agentRuntime, Sandboxes: sandboxes,
	})
	turns.WhenEnded(supervisors.Look, branches.AgentEnded)
	chats := chat.NewService(chat.Options{
		Supervisors:  supervisors,
		Runtime:      agentRuntime,
		Repository:   agentRepository,
		Transactions: sqlite.TransactionManager{Database: database},
		Logger:       logger,
	})
	app := &App{
		Services: Services{
			Chats: chats, Overview: overview, Events: bus,
			Projects: project.NewService(projectRepository, folders.Checker{}, git.Inspector{}),
			Sessions: session.NewService(session.Options{
				Repository: sessionRepository, Projects: projectRepository, Folders: folders.Checker{},
				Worktrees: worktrees, Turns: turns, Sandboxes: engine, Agents: supervisors, Logger: logger,
			}),
			Branches: branches,
			Files:    worktreefiles.NewService(worktrees, folders.WorktreeFiles{}, git.IgnoreChecker{}),
		},
		database: database, worktrees: worktrees, sandboxes: engine, supervisors: supervisors,
	}
	// The engine first: the runner waits for it before it touches a session.
	if err := errors.Join(engine.Start(ctx), app.Sessions.Repair(ctx), branches.Repair(ctx), supervisors.Start(ctx)); err != nil {
		return nil, errors.Join(fmt.Errorf("start: %w", err), app.Close(ctx))
	}
	branches.ReadAll(worktreeRepository)
	return app, nil
}

// agentsCloseTimeout leaves the sandboxes their part of the time to close. An agent
// takes about 2 seconds at most, also when it hangs.
const agentsCloseTimeout = 3 * time.Second

// Close stops the agents, then their sandboxes, and closes the files last, because
// all of them write to the database until they have stopped. Meanwhile the worktrees
// give up what they are doing. It takes about 5 seconds at most.
func (a *App) Close(ctx context.Context) error {
	a.closing.Do(func() {
		var files sync.WaitGroup
		files.Go(func() {
			a.Branches.Close()
			a.Sessions.Close()
			a.worktrees.Close()
		})
		agentsCtx, cancel := context.WithTimeout(ctx, agentsCloseTimeout)
		agentsErr := a.supervisors.Close(agentsCtx)
		cancel()
		a.sandboxes.Close(ctx)
		files.Wait()
		a.closeErr = errors.Join(agentsErr, a.database.Close())
	})
	return a.closeErr
}
