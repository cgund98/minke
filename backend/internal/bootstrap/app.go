package bootstrap

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	goruntime "runtime"
	"sync"
	"time"

	"github.com/cgund98/minke/backend/internal/adapters/agentprocess"
	"github.com/cgund98/minke/backend/internal/adapters/claude"
	"github.com/cgund98/minke/backend/internal/adapters/docker"
	"github.com/cgund98/minke/backend/internal/adapters/folders"
	"github.com/cgund98/minke/backend/internal/adapters/git"
	"github.com/cgund98/minke/backend/internal/adapters/github"
	"github.com/cgund98/minke/backend/internal/adapters/hostports"
	"github.com/cgund98/minke/backend/internal/adapters/hostsandbox"
	"github.com/cgund98/minke/backend/internal/adapters/imagearchive"
	"github.com/cgund98/minke/backend/internal/adapters/microsandbox"
	"github.com/cgund98/minke/backend/internal/adapters/sandboxfile"
	"github.com/cgund98/minke/backend/internal/adapters/skillfiles"
	"github.com/cgund98/minke/backend/internal/adapters/sqlite"
	"github.com/cgund98/minke/backend/internal/adapters/sqlite/repo"
	"github.com/cgund98/minke/backend/internal/config"
	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/attachment"
	"github.com/cgund98/minke/backend/internal/domain/branch"
	"github.com/cgund98/minke/backend/internal/domain/chat"
	"github.com/cgund98/minke/backend/internal/domain/codereview"
	"github.com/cgund98/minke/backend/internal/domain/events"
	"github.com/cgund98/minke/backend/internal/domain/project"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
	sandboxconfig "github.com/cgund98/minke/backend/internal/domain/sandbox/config"
	"github.com/cgund98/minke/backend/internal/domain/session"
	"github.com/cgund98/minke/backend/internal/domain/skill"
	"github.com/cgund98/minke/backend/internal/domain/terminal"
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
	projectRepository := repo.NewProjectRepository(database)
	runtimes, err := newSandboxRuntimes(cfg, database.OwnerID(), logger)
	if err != nil {
		return nil, errors.Join(err, database.Close())
	}
	userSettings, err := claudeSettings()
	if err != nil {
		return nil, errors.Join(err, database.Close())
	}
	agentRepository := repo.NewAgentRepository(database)
	attachedFiles := folders.NewAttachments(cfg.AppPath)
	agentFiles := claude.NewSandboxFiles(cfg.AppPath, attachedFiles.SentFolder, userSettings,
		claude.TokenFile{Path: cfg.ClaudeTokenFile, MayBeMissing: cfg.ClaudeTokenIsDefault}, projectRepository, agentRepository, logger)
	configFiles := sandboxfile.New(logger)
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, errors.Join(err, database.Close())
	}
	hostClaude := claude.NewHostCommand(home, cfg.ClaudeCommand)
	skills := skill.NewResolver(skillfiles.Disk{}, skill.Environment{
		Home: home, AppPath: cfg.AppPath,
		ProjectFolders: func(ctx context.Context) ([]string, error) {
			all, err := projectRepository.List(ctx)
			folders := make([]string, len(all))
			for i, p := range all {
				folders[i] = p.Folder
			}
			return folders, err
		},
	})
	configs := sandboxconfig.NewFactory(
		configFiles, sandboxfile.NewDefaults(cfg.SandboxDefaultsFile()), repo.NewSandboxConfigRepository(database), sandboxconfig.GlobalDefaults, goruntime.NumCPU(),
		imagearchive.NewFinder(goruntime.GOARCH, git.IsTracked), hostClaude, skills)
	sessionRepository := repo.NewSessionRepository(database)
	worktreeRepository := repo.NewWorktreeRepository(database)
	bus := events.NewBus()
	worktrees := worktree.NewService(worktreeRepository, git.Worktrees{}, bus, logger)
	turns := worktree.NewTurns()
	engine := sandbox.NewService(sandbox.Options{
		Owner:      database.OwnerID(),
		Repository: repo.NewSandboxRepository(database),
		Workspace: session.NewWorkspace(session.WorkspaceOptions{
			Repository: sessionRepository, Projects: projectRepository, Worktrees: worktrees,
			Configs: configs, AgentFiles: agentFiles, Skills: skills, Files: configFiles, Git: git.Worktrees{}, GitFiles: git.Worktrees{},
			User: sandbox.User{UID: os.Getuid(), GID: os.Getgid()},
		}),
		Runtimes:  runtimes,
		HostPorts: hostports.New(logger),
		Events:    bus,
		Logger:    logger,
	})
	agentRuntime, err := newAgentRuntime(cfg, hostClaude, sessionRepository, engine, agentFiles, attachedFiles, logger)
	if err != nil {
		return nil, errors.Join(err, database.Close())
	}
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
	reviewHost := github.New(cfg.GHCommand)
	branches := branch.NewService(branch.Options{
		Repository: repo.NewBranchRepository(database), Worktrees: worktrees, Git: git.Branches{}, Turns: turns, Logger: logger,
		Agent: agentRuntime, Sandboxes: sandboxes, Templates: reviewHost,
	})
	turns.WhenEnded(supervisors.Look, branches.AgentEnded)
	sessions := session.NewService(session.Options{
		Repository: sessionRepository, Transactions: sqlite.TransactionManager{Database: database}, Projects: projectRepository, Folders: folders.Checker{}, Configs: configs, Skills: skills,
		Worktrees: worktrees, Attachments: attachedFiles, AgentSettings: agentFiles, Turns: turns, Sandboxes: engine, Agents: supervisors, Events: bus, Logger: logger,
	})
	terminals := terminal.NewService(sessions, terminal.NewSandboxes(engine))
	sessions.WhenDeleted(terminals.Forget)
	attachments := attachment.NewService(sessions, attachedFiles, logger)
	chats := chat.NewService(chat.Options{
		Sessions:     sessions,
		Supervisors:  supervisors,
		Runtime:      agentRuntime,
		Repository:   agentRepository,
		Attachments:  attachments,
		Transactions: sqlite.TransactionManager{Database: database},
		Logger:       logger,
	})
	reviews := codereview.NewService(codereview.Options{
		Host: reviewHost, Repository: repo.NewCodeReviewRepository(database), Sessions: worktreeRepository,
		Branches: branches, Chats: chats, Bus: bus, Logger: logger,
	})
	branches.WhenPushed(reviews.Pushed)
	branches.WhenSourceChanged(reviews.SourceChanged)
	chats.WhenWithdrawn(reviews.Withdrawn)
	sandboxConfigs := sandboxconfig.NewService(configs, projectRepository)
	// Also tells hostClaude where the CLI is.
	if _, err := sandboxConfigs.Defaults(ctx); err != nil {
		logger.Error("could not read the user's defaults for sandboxes", "error", err)
	}
	app := &App{
		Services: Services{
			Chats: chats, Overview: overview, Events: bus,
			Projects:        project.NewService(projectRepository, folders.Checker{}, git.Inspector{}),
			Sessions:        sessions,
			Attachments:     attachments,
			Branches:        branches,
			Reviews:         reviews,
			SandboxConfigs:  sandboxConfigs,
			SandboxRuntimes: engine,
			Sandboxes:       engine,
			Terminals:       terminals,
			Files:           worktreefiles.NewService(session.NewPlaces(sessionRepository, worktrees), folders.WorktreeFiles{}, git.IgnoreChecker{}),
		},
		database: database, worktrees: worktrees, sandboxes: engine, supervisors: supervisors,
	}
	// The engine first: the runner waits for it before it touches a session.
	if err := errors.Join(engine.Start(ctx), app.Sessions.Repair(ctx), branches.Repair(ctx), supervisors.Start(ctx), reviews.Start(ctx)); err != nil {
		return nil, errors.Join(fmt.Errorf("start: %w", err), app.Close(ctx))
	}
	attachments.Repair()
	branches.ReadAll(worktreeRepository)
	sessions.ResumeDeletions() // Last: they take things away from all others.
	return app, nil
}

func newSandboxRuntimes(cfg config.Config, owner string, logger *slog.Logger) (map[sandbox.RuntimeName]sandbox.Runtime, error) {
	// Restricts nothing: agents can do all that the user can do.
	host, err := hostsandbox.New(filepath.Join(cfg.AppPath, "host-sandboxes"), logger)
	if err != nil {
		return nil, err
	}
	hosts, err := docker.DefaultHosts(os.Getenv)
	if err != nil {
		// Only the projects that use Docker need it.
		logger.Warn("cannot use Docker", "error", err)
	}
	return map[sandbox.RuntimeName]sandbox.Runtime{
		sandbox.RuntimeHost: host, sandbox.RuntimeDocker: docker.New(owner, hosts, logger),
		// Always there. Its Probe says why this computer cannot run VMs.
		sandbox.RuntimeMicroVM: microsandbox.New(owner, cfg.MicrosandboxHome, filepath.Join(cfg.AppPath, "guest"), logger),
	}, nil
}

// claudeSettings returns the user's own folder of Claude's CLI. The CLI looks at the same
// variable.
func claudeSettings() (string, error) {
	home, err := os.UserHomeDir()
	return cmp.Or(os.Getenv("CLAUDE_CONFIG_DIR"), filepath.Join(home, ".claude")), err
}

// agentsCloseTimeout leaves the sandboxes their part of the time to close. An agent
// takes about 2 seconds at most, also when it hangs.
const agentsCloseTimeout = 3 * time.Second

// Close stops the agents, then their sandboxes, and closes the files last, because
// all of them write to the database until they have stopped. Meanwhile the worktrees
// give up what they are doing. It takes about 5 seconds at most.
func (a *App) Close(ctx context.Context) error {
	a.closing.Do(func() {
		a.Terminals.Refuse()
		var files sync.WaitGroup
		files.Go(func() {
			a.Reviews.Close()
			a.Branches.Close()
			a.Sessions.Close()
			a.worktrees.Close()
		})
		agentsCtx, cancel := context.WithTimeout(ctx, agentsCloseTimeout)
		agentsErr := a.supervisors.Close(agentsCtx)
		cancel()
		a.sandboxes.Close(ctx) // Ends the shells.
		a.Terminals.Shutdown()
		files.Wait()
		a.closeErr = errors.Join(agentsErr, a.database.Close())
	})
	return a.closeErr
}
