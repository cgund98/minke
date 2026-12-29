package session

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/cgund98/minke/backend/internal/domain/project"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
	sandboxconfig "github.com/cgund98/minke/backend/internal/domain/sandbox/config"
	"github.com/cgund98/minke/backend/internal/domain/skill"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

// SandboxConfigs is the sandboxconfig.Factory.
type SandboxConfigs interface {
	ForRuntime(ctx context.Context, in project.Project, runtime sandbox.RuntimeName) (sandboxconfig.Config, error)
}

// SkillResolver finds the skills that a project's and the user's settings name.
type SkillResolver interface {
	// Resolve returns a *skill.RefusedError for an entry that may not be used.
	Resolve(ctx context.Context, projectFolder string, entries []skill.Entry) (skill.Result, error)
	// ResolveAgents is the same for the agents setting.
	ResolveAgents(ctx context.Context, projectFolder string, entries []skill.Entry) (skill.AgentResult, error)
	// Discover lists the skills that the CLI reads by itself.
	Discover(projectFolder string) []skill.Found
	// Text reads a SKILL.md.
	Text(file string) (string, error)
}

// AgentFiles prepares what the agent's CLI needs in a sandbox that isolates.
type AgentFiles interface {
	// Prepare is told whether sandboxes of a project may share files, and which skills the
	// settings name.
	Prepare(ctx context.Context, sessionID, projectID string, mayShare bool, skills []skill.Listed, agents []skill.ListedAgent) (sandboxconfig.AgentNeeds, error)
	// CopyConversation takes the session's conversation out of a sandbox that isolates, to
	// where agents on this computer look for it, or into one. The original stays.
	CopyConversation(ctx context.Context, sessionID string, intoSandbox bool) error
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

// GitFileLocker keeps a worktree's .git file from being changed, also by root in a VM.
type GitFileLocker interface {
	LockGitFile(w worktree.Worktree) error
	UnlockGitFile(w worktree.Worktree) (wasLocked bool, err error)
}

// WorkspaceOptions is what a Workspace needs.
type WorkspaceOptions struct {
	Repository Repository
	Projects   Projects
	Worktrees  Worktrees
	Configs    SandboxConfigs
	AgentFiles AgentFiles
	Skills     SkillResolver // May be nil: then no skill is listed.
	Files      FileCopier
	Git        RepositoryChecker
	GitFiles   GitFileLocker
	User       sandbox.User // Who runs Minke.
}

// Workspace tells the sandbox engine what a session's sandbox is made of.
type Workspace struct{ WorkspaceOptions }

var _ sandbox.SessionWorkspace = (*Workspace)(nil)

// NewWorkspace returns a Workspace.
func NewWorkspace(opts WorkspaceOptions) *Workspace { return &Workspace{opts} }

// EnsureFolder waits until the worktree was created, or says why it cannot be used. The
// project's own folder only has to be there.
func (w *Workspace) EnsureFolder(ctx context.Context, id string) error {
	session, err := w.Repository.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if session.Worktree != nil {
		return w.Worktrees.Ensure(ctx, id)
	}
	if status := w.Worktrees.CheckProjectFolder(projectFolderOf(session)); status.Condition != worktree.ConditionReady {
		return &worktree.ConditionError{Status: status}
	}
	return nil
}

func projectFolderOf(s Session) worktree.ProjectFolder {
	return worktree.ProjectFolder{SessionID: s.ID, Folder: s.ProjectFolder}
}

func (w *Workspace) find(ctx context.Context, id string) (Session, project.Project, error) {
	session, err := w.Repository.GetByID(ctx, id)
	if err != nil {
		return Session{}, project.Project{}, err
	}
	in, err := w.Projects.GetByID(ctx, session.ProjectID)
	return session, in, err
}

// MoveConversation has nothing to do between two runtimes that isolate: those sandboxes mount
// the same folder.
func (w *Workspace) MoveConversation(ctx context.Context, id string, from, to sandbox.RuntimeName) error {
	if from.Isolated() == to.Isolated() {
		return nil
	}
	return w.AgentFiles.CopyConversation(ctx, id, to.Isolated())
}

// Plan reads the project's settings again, and returns what the session's sandbox has to
// be like now, with its setup commands. The runtime is the one that a person chose, whatever
// the settings say by now: they alone never take a session's isolation away.
func (w *Workspace) Plan(ctx context.Context, id string, runtime sandbox.RuntimeName) (sandbox.Spec, []string, error) {
	session, in, err := w.find(ctx, id)
	if err != nil {
		return sandbox.Spec{}, nil, err
	}
	if session.Worktree == nil {
		if runtime.Isolated() {
			return sandbox.Spec{}, nil, ErrNeedsWorktree
		}
		return sandbox.Spec{Dir: session.Folder()}, nil, nil
	}
	if !runtime.Isolated() {
		return sandbox.Spec{
			Dir: session.Folder(),
			// Without its .git file, the agent's Git would find the project around the worktree.
			Env: []string{"GIT_CEILING_DIRECTORIES=" + filepath.Dir(session.Folder())},
		}, nil, nil
	}
	config, err := w.Configs.ForRuntime(ctx, in, runtime)
	if err != nil {
		return sandbox.Spec{}, nil, err
	}
	gitFolder, err := gitFolderOf(*session.Worktree)
	if err != nil {
		return sandbox.Spec{}, nil, err
	}
	if err := w.Git.CheckNoSecrets(ctx, in.Folder); err != nil {
		return sandbox.Spec{}, nil, err
	}
	if err := w.Files.CopyMissing(in.Folder, session.Folder(), config.Copy); err != nil {
		return sandbox.Spec{}, nil, err
	}
	listed, err := w.listedSkills(ctx, in, config)
	if err != nil {
		return sandbox.Spec{}, nil, err
	}
	agents, err := w.listedAgents(ctx, in, config)
	if err != nil {
		return sandbox.Spec{}, nil, err
	}
	// Locks on files do not work between VMs.
	needs, err := w.AgentFiles.Prepare(ctx, id, in.ID, runtime != sandbox.RuntimeMicroVM, listed, agents)
	if err != nil {
		return sandbox.Spec{}, nil, err
	}
	spec, err := sandboxconfig.BuildSpec(config, runtime, sandboxconfig.SessionPaths{
		ProjectID: in.ID, Worktree: session.Folder(), GitFolder: gitFolder,
	}, needs, w.User)
	return spec, config.Setup, err
}

// listedSkills finds the skills that the settings name. A path that is refused is a problem
// of the settings.
func (w *Workspace) listedSkills(ctx context.Context, in project.Project, config sandboxconfig.Config) ([]skill.Listed, error) {
	if w.Skills == nil || len(config.Skills) == 0 {
		return nil, nil
	}
	found, err := w.Skills.Resolve(ctx, in.Folder, config.Skills)
	var refused *skill.RefusedError
	if errors.As(err, &refused) {
		return nil, &sandboxconfig.InvalidError{Message: refused.Message}
	}
	return found.Listed, err
}

// listedAgents finds the agent files that the settings name, as listedSkills does for skills.
func (w *Workspace) listedAgents(ctx context.Context, in project.Project, config sandboxconfig.Config) ([]skill.ListedAgent, error) {
	if w.Skills == nil || len(config.Agents) == 0 {
		return nil, nil
	}
	found, err := w.Skills.ResolveAgents(ctx, in.Folder, config.Agents)
	var refused *skill.RefusedError
	if errors.As(err, &refused) {
		return nil, &sandboxconfig.InvalidError{Message: refused.Message}
	}
	return found.Listed, err
}

// BeforeStart locks the worktree's .git file for a VM. An agent that is root in there can take
// a read-only mount away.
func (w *Workspace) BeforeStart(ctx context.Context, id string, runtime sandbox.RuntimeName) error {
	if runtime != sandbox.RuntimeMicroVM {
		return nil
	}
	session, err := w.Repository.GetByID(ctx, id)
	if err != nil || session.Worktree == nil {
		return err
	}
	return w.GitFiles.LockGitFile(*session.Worktree)
}

// AfterStop unlocks it, so that the user can move and delete the folder.
func (w *Workspace) AfterStop(ctx context.Context, id string, runtime sandbox.RuntimeName) error {
	if runtime != sandbox.RuntimeMicroVM {
		return nil
	}
	session, err := w.Repository.GetByID(ctx, id)
	if err != nil || session.Worktree == nil {
		return err
	}
	_, err = w.GitFiles.UnlockGitFile(*session.Worktree)
	return err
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
