package session

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/cgund98/minke/backend/internal/domain/project"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
	sandboxconfig "github.com/cgund98/minke/backend/internal/domain/sandbox/config"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

// SandboxConfigs is the sandboxconfig.Factory.
type SandboxConfigs interface {
	ForProject(ctx context.Context, in project.Project) (sandboxconfig.Config, error)
}

// AgentFiles prepares what the agent's CLI needs in a sandbox that isolates.
type AgentFiles interface {
	Prepare(ctx context.Context, sessionID, projectID string) (sandboxconfig.AgentNeeds, error)
}

// FileCopier copies files that Git ignores into a new worktree.
type FileCopier interface {
	// CopyMissing overwrites nothing.
	CopyMissing(projectFolder, worktreeFolder string, names []string) error
}

// RepositoryChecker looks at what a sandbox would see of the repository.
type RepositoryChecker interface {
	// CheckNoSecrets says which Git setting holds a password.
	CheckNoSecrets(ctx context.Context, repository string) error
}

// WorkspaceOptions is what a Workspace needs.
type WorkspaceOptions struct {
	Repository Repository
	Projects   Projects
	Worktrees  Worktrees
	Configs    SandboxConfigs
	AgentFiles AgentFiles
	Files      FileCopier
	Git        RepositoryChecker
	User       sandbox.User // Who runs Minke.
}

// Workspace tells the sandbox engine what a session's sandbox is made of.
type Workspace struct{ WorkspaceOptions }

var _ sandbox.SessionWorkspace = (*Workspace)(nil)

// NewWorkspace returns a Workspace.
func NewWorkspace(opts WorkspaceOptions) *Workspace { return &Workspace{opts} }

// EnsureFolder waits until the worktree was created, or says why it cannot be used.
func (w *Workspace) EnsureFolder(ctx context.Context, id string) error {
	return w.Worktrees.Ensure(ctx, id)
}

func (w *Workspace) find(ctx context.Context, id string) (Session, project.Project, error) {
	session, err := w.Repository.GetByID(ctx, id)
	if err != nil {
		return Session{}, project.Project{}, err
	}
	in, err := w.Projects.GetByID(ctx, session.ProjectID)
	return session, in, err
}

// ChooseRuntime decides where a new session works.
func (w *Workspace) ChooseRuntime(ctx context.Context, id string) (sandbox.RuntimeName, error) {
	_, in, err := w.find(ctx, id)
	if err != nil {
		return "", err
	}
	config, err := w.Configs.ForProject(ctx, in)
	return config.Runtime, err
}

// Plan reads the project's settings again, and returns what the session's sandbox has to
// be like now, with its setup commands. The runtime is the one that was chosen, whatever
// the settings say by now: a session that was isolated never becomes one that is not.
func (w *Workspace) Plan(ctx context.Context, id string, runtime sandbox.RuntimeName) (sandbox.Spec, []string, error) {
	session, in, err := w.find(ctx, id)
	if err != nil {
		return sandbox.Spec{}, nil, err
	}
	if !runtime.Isolated() {
		return sandbox.Spec{
			Runtime: runtime, Dir: session.Folder(),
			// Without its .git file, the agent's Git would find the project around the worktree.
			Env: []string{"GIT_CEILING_DIRECTORIES=" + filepath.Dir(session.Folder())},
		}, nil, nil
	}
	config, err := w.Configs.ForProject(ctx, in)
	if err != nil {
		return sandbox.Spec{}, nil, err
	}
	gitFolder, err := gitFolderOf(session.Worktree)
	if err != nil {
		return sandbox.Spec{}, nil, err
	}
	if err := w.Git.CheckNoSecrets(ctx, in.Folder); err != nil {
		return sandbox.Spec{}, nil, err
	}
	if err := w.Files.CopyMissing(in.Folder, session.Folder(), config.Copy); err != nil {
		return sandbox.Spec{}, nil, err
	}
	needs, err := w.AgentFiles.Prepare(ctx, id, in.ID)
	if err != nil {
		return sandbox.Spec{}, nil, err
	}
	spec, err := sandboxconfig.BuildSpec(config, sandboxconfig.SessionPaths{
		ProjectID: in.ID, Worktree: session.Folder(), GitFolder: gitFolder,
	}, needs, w.User)
	spec.Runtime = runtime
	return spec, config.Setup, err
}

// gitFolderOf returns the repository's .git. A worktree's registration is in its
// worktrees folder.
func gitFolderOf(w worktree.Worktree) (string, error) {
	worktrees := filepath.Dir(w.Registration)
	if w.Registration == "" || filepath.Base(worktrees) != "worktrees" {
		return "", errors.New("the session's worktree is not registered in its repository")
	}
	return filepath.Dir(worktrees), nil
}
