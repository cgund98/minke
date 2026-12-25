package session

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/project"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
	sandboxconfig "github.com/cgund98/minke/backend/internal/domain/sandbox/config"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
	"github.com/cgund98/minke/backend/internal/domain/worktreefiles"
)

func TestAdd(t *testing.T) {
	w := newWorld()
	s := w.service(t)

	added, err := s.Add(t.Context(), NewSession{ID: "s1", ProjectID: "work", Name: "one", BaseBranch: "main"})
	require.NoError(t, err)
	assert.Equal(t, "work", added.ProjectID)
	assert.Equal(t, "one", added.Name)
	assert.Equal(t, "/work/.minke/worktrees/one", added.Folder())
	assert.Equal(t, []string{"create session", "create sandbox", "create worktree", "add agent"}, w.calls)

	again, err := s.Add(t.Context(), NewSession{ID: "s1", ProjectID: "work", Name: "one", BaseBranch: "main"})
	require.NoError(t, err)
	assert.Equal(t, added, again)

	_, err = s.Add(t.Context(), NewSession{ID: "s1", ProjectID: "other", Name: "one", BaseBranch: "main"})
	require.ErrorIs(t, err, ErrOtherProject)
	_, err = s.Add(t.Context(), NewSession{ID: "s2", ProjectID: "gone", Name: "two", BaseBranch: "main"})
	require.ErrorIs(t, err, project.ErrFolder)
	_, err = s.Add(t.Context(), NewSession{ID: "s2", ProjectID: "unknown", Name: "two", BaseBranch: "main"})
	require.ErrorIs(t, err, project.ErrNotFound)
	_, err = s.Add(t.Context(), NewSession{ID: "s2", ProjectID: "work", Name: "a/b", BaseBranch: "main"})
	require.ErrorAs(t, err, new(*NameError))
	_, err = s.Add(t.Context(), NewSession{ID: "s2", ProjectID: "work", Name: "HEAD", BaseBranch: "main"})
	require.ErrorAs(t, err, new(*NameError))
	_, err = s.Add(t.Context(), NewSession{ID: "s2", ProjectID: "work", Name: "taken", BaseBranch: "main"})
	require.ErrorIs(t, err, worktree.ErrBranchExists)
	_, err = s.Add(t.Context(), NewSession{ID: "s2", ProjectID: "work", Name: "two", BaseBranch: "gone"})
	require.ErrorIs(t, err, worktree.ErrNoBaseBranch)
	for _, id := range []string{"", "a/b", "..", "a b", strings.Repeat("x", 65)} {
		_, err = s.Add(t.Context(), NewSession{ID: id, ProjectID: "work", Name: "one", BaseBranch: "main"})
		require.ErrorIs(t, err, ErrInvalidID, id)
	}
	assert.Len(t, w.sessions, 1)

	// The branch keeps the first name, so nobody else can have that.
	name := "renamed"
	_, err = s.Change(t.Context(), "s1", Changes{Name: &name})
	require.NoError(t, err)
	for _, taken := range []string{"ONE", "Renamed"} {
		_, err = s.Add(t.Context(), NewSession{ID: "s2", ProjectID: "work", Name: taken, BaseBranch: "main"})
		require.ErrorIs(t, err, ErrNameTaken, taken)
	}
}

func TestAddCanBeRepeatedAfterAFailure(t *testing.T) {
	w := newWorld()
	w.failing["create sandbox"] = assert.AnError
	_, err := w.service(t).Add(t.Context(), NewSession{ID: "s1", ProjectID: "work", Name: "one", BaseBranch: "main"})
	require.ErrorIs(t, err, assert.AnError)
	assert.NotContains(t, w.calls, "add agent")
	assert.Empty(t, w.sessions, "a session is never there without a sandbox")

	clear(w.failing)
	_, err = w.service(t).Add(t.Context(), NewSession{ID: "s1", ProjectID: "work", Name: "one", BaseBranch: "main"})
	require.NoError(t, err)
	assert.Contains(t, w.sandboxes, "s1")
	assert.Contains(t, w.calls, "add agent")
}

func TestChange(t *testing.T) {
	w := newWorld()
	w.sessions["s1"] = Session{ID: "s1", Name: "one"}
	name, bad, archived := "Two words", " ", true

	changed, err := w.service(t).Change(t.Context(), "s1", Changes{Name: &name})
	require.NoError(t, err)
	assert.Equal(t, Session{ID: "s1", Name: name}, changed)
	changed, err = w.service(t).Change(t.Context(), "s1", Changes{Archived: &archived})
	require.NoError(t, err)
	assert.Equal(t, Session{ID: "s1", Name: name, Archived: true}, changed)

	_, err = w.service(t).Change(t.Context(), "s1", Changes{Name: &bad})
	require.ErrorAs(t, err, new(*NameError))
	assert.Equal(t, name, w.sessions["s1"].Name)
}

func TestNothingTouchesTheWorktreeDuringAGitStep(t *testing.T) {
	w := newWorld()
	s := w.service(t)
	w.sessions["s1"] = Session{ID: "s1", ProjectID: "work", Name: "one", Worktree: &worktree.Worktree{State: worktree.StateCreated}}
	endStep, ok := w.turns.TakeForGit("s1")
	require.True(t, ok)

	require.ErrorIs(t, s.Delete(t.Context(), "s1", worktree.RemovalDiscard), worktree.ErrInUse)
	_, err := s.RestoreWorktree(t.Context(), "s1")
	require.ErrorIs(t, err, worktree.ErrInUse)
	assert.Empty(t, w.calls)
	stored, _ := w.stored("s1")
	assert.False(t, stored.Deleting())

	endStep()
	require.NoError(t, s.Delete(t.Context(), "s1", worktree.RemovalDiscard))
}

func TestRestoreStopsTheSandboxFirst(t *testing.T) {
	w := newWorld()
	w.sessions["s1"] = Session{ID: "s1", Worktree: &worktree.Worktree{State: worktree.StateCreated}}
	w.sandboxes["s1"] = sandbox.Status{Phase: sandbox.PhaseRunning}
	w.status = worktree.Status{Condition: worktree.ConditionMissing}
	s := w.service(t)

	restored, err := s.RestoreWorktree(t.Context(), "s1")
	require.NoError(t, err)
	assert.Equal(t, worktree.ConditionReady, restored.Overview.Condition)
	assert.Equal(t, []string{"sandbox stop", "restore worktree"}, w.calls)

	// One that is ready is left alone, also when an agent works in it.
	_, err = s.RestoreWorktree(t.Context(), "s1")
	require.NoError(t, err)
	assert.Len(t, w.calls, 2)
}

func TestStoppingTheSandboxHoldsTheMessagesFirst(t *testing.T) {
	w := newWorld()
	s := w.service(t)
	_, err := s.Add(t.Context(), NewSession{ID: "s1", ProjectID: "work", Name: "one", BaseBranch: "main"})
	require.NoError(t, err)
	w.calls = nil

	require.NoError(t, s.ControlSandbox(t.Context(), "s1", sandbox.CommandStop))
	require.NoError(t, s.ControlSandbox(t.Context(), "s1", sandbox.CommandStart))
	require.ErrorIs(t, s.ControlSandbox(t.Context(), "s2", sandbox.CommandStart), ErrNotFound)
	_, err = s.SandboxStatus(t.Context(), "s2")
	require.ErrorIs(t, err, ErrNotFound)

	assert.Equal(t, []string{"hold messages", "sandbox stop", "sandbox start", "sandbox started"}, w.calls)
}

func newWorkspace(w *world) *Workspace {
	w.sessions["s1"] = Session{ID: "s1", ProjectID: "work", Worktree: &worktree.Worktree{
		Folder: "/work/trees/one", Registration: "/work/.git/worktrees/one",
	}}
	return NewWorkspace(WorkspaceOptions{
		Repository: repository{w}, Projects: projects{}, Worktrees: worktrees{w}, Configs: w, AgentFiles: w, Files: w, Git: w, GitFiles: w,
	})
}

func TestWorkspaceOnTheHost(t *testing.T) {
	w := newWorld()
	workspace := newWorkspace(w)
	require.NoError(t, workspace.EnsureFolder(t.Context(), "s1"))
	w.failing["ensure worktree"] = assert.AnError
	require.ErrorIs(t, workspace.EnsureFolder(t.Context(), "s1"), assert.AnError)

	// It keeps its runtime, also when the project gets settings later.
	w.failing["config"] = assert.AnError
	spec, setup, err := workspace.Plan(t.Context(), "s1", sandbox.RuntimeHost)
	require.NoError(t, err)
	assert.Equal(t, sandbox.Spec{
		Dir: "/work/trees/one", Env: []string{"GIT_CEILING_DIRECTORIES=/work/trees"},
	}, spec)
	assert.Empty(t, setup)
}

func TestWorkspaceInAContainer(t *testing.T) {
	w := newWorld()
	workspace := newWorkspace(w)
	w.config = sandboxconfig.Config{Image: "app:1", Runtime: sandbox.RuntimeDocker, Setup: []string{"make"}, Copy: []string{".env"}}
	spec, setup, err := workspace.Plan(t.Context(), "s1", sandbox.RuntimeDocker)
	require.NoError(t, err)
	assert.Equal(t, "app:1", spec.Image)
	assert.Equal(t, []string{"make"}, setup)
	assert.Contains(t, spec.Mounts, sandbox.Mount{Purpose: "Git history", Source: "/work/.git", Target: "/work/.git", ReadOnly: true})
	assert.Contains(t, spec.Env, "FOR=s1/work")
	assert.Contains(t, spec.Env, "SHARED=true")
	assert.Equal(t, []string{"copy [.env] from /work to /work/trees/one"}, w.calls)

	for _, step := range []string{"config", "secrets", "prepare agent"} {
		w.failing[step] = assert.AnError
		_, _, err = workspace.Plan(t.Context(), "s1", sandbox.RuntimeDocker)
		require.ErrorIs(t, err, assert.AnError, step)
		delete(w.failing, step)
	}
	w.config.Runtime = sandbox.RuntimeHost // Chosen since.
	spec, _, err = workspace.Plan(t.Context(), "s1", sandbox.RuntimeDocker)
	require.NoError(t, err)
	assert.Equal(t, "app:1", spec.Image, "the settings never take its isolation away")
}

func TestWorkspaceInAVM(t *testing.T) {
	w := newWorld()
	workspace := newWorkspace(w)
	w.config = sandboxconfig.Config{Image: "app:1", VMImage: "vm:1", Runtime: sandbox.RuntimeDocker}
	spec, _, err := workspace.Plan(t.Context(), "s1", sandbox.RuntimeMicroVM)
	require.NoError(t, err)
	assert.Equal(t, "vm:1", spec.Image)
	assert.Contains(t, spec.Env, "SHARED=false")

	w.calls = nil
	for _, runtime := range []sandbox.RuntimeName{sandbox.RuntimeDocker, sandbox.RuntimeHost, sandbox.RuntimeMicroVM} {
		require.NoError(t, workspace.BeforeStart(t.Context(), "s1", runtime))
		require.NoError(t, workspace.AfterStop(t.Context(), "s1", runtime))
	}
	assert.Equal(t, []string{"lock /work/trees/one", "unlock /work/trees/one"}, w.calls, "only a VM needs it")
}

func TestAddRefusesUnusableSandboxSettings(t *testing.T) {
	w := newWorld()
	s := w.service(t)
	w.failing["config"] = sandboxconfig.ErrNotApproved
	_, err := s.Add(t.Context(), NewSession{ID: "s1", ProjectID: "work", Name: "one", BaseBranch: "main"})
	require.ErrorIs(t, err, sandboxconfig.ErrNotApproved)
	assert.Empty(t, w.sessions)
}

func TestSandboxDetailsCompareTheSettings(t *testing.T) {
	config := sandboxconfig.Config{Image: "app:1", Runtime: sandbox.RuntimeDocker}
	made := sandbox.Spec{Image: "app:1", Dir: "/w"}
	other := config
	other.Image = "app:2"
	for name, test := range map[string]struct {
		spec   sandbox.Spec
		host   bool
		config sandboxconfig.Config
		err    error
		want   SettingsState
	}{
		"same":                   {made, false, config, nil, SettingsCurrent},
		"changed":                {made, false, other, nil, SettingsChanged},
		"never made":             {sandbox.Spec{}, false, other, nil, SettingsCurrent},
		"not approved":           {made, false, config, sandboxconfig.ErrNotApproved, SettingsNotApproved},
		"invalid":                {made, false, config, sandboxconfig.ErrInvalid, SettingsInvalid},
		"host chosen since":      {made, false, sandboxconfig.Config{Image: "app:1", Runtime: sandbox.RuntimeHost}, nil, SettingsCurrent},
		"has no settings at all": {sandbox.Spec{}, true, config, sandboxconfig.ErrInvalid, SettingsCurrent},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld()
			w.sessions["s"] = Session{ID: "s", ProjectID: "work"}
			w.details.Spec, w.config, w.failing["config"] = test.spec, test.config, test.err
			w.details.Runtime = sandbox.RuntimeDocker
			if test.host {
				w.details.Runtime = sandbox.RuntimeHost
			}
			details, err := w.service(t).SandboxDetails(t.Context(), "s")
			require.NoError(t, err)
			assert.Equal(t, test.want, details.Settings)
		})
	}
	_, err := newWorld().service(t).SandboxDetails(t.Context(), "none")
	require.Error(t, err)
}

func TestAddInAChosenSandbox(t *testing.T) {
	w := newWorld()
	w.config.Runtime = sandbox.RuntimeDocker
	s := w.service(t)
	add := func(id string, runtime sandbox.RuntimeName) error {
		_, err := s.Add(t.Context(), NewSession{ID: id, ProjectID: "work", Name: id, BaseBranch: "main", Runtime: runtime})
		return err
	}
	require.NoError(t, add("s1", ""))
	require.NoError(t, add("s2", sandbox.RuntimeMicroVM))
	assert.Equal(t, sandbox.RuntimeDocker, w.sandboxes["s1"].Runtime, "as the project says")
	assert.Equal(t, sandbox.RuntimeMicroVM, w.sandboxes["s2"].Runtime)

	w.failing["config"] = sandboxconfig.ErrNotApproved
	require.ErrorIs(t, add("s3", sandbox.RuntimeMicroVM), sandboxconfig.ErrNotApproved)
	require.NoError(t, add("s3", sandbox.RuntimeHost), "nothing of the settings is used there")
}

func TestSwitchSandbox(t *testing.T) {
	w := newWorld()
	w.config.Runtime = sandbox.RuntimeDocker
	s := w.service(t)
	_, err := s.Add(t.Context(), NewSession{ID: "s1", ProjectID: "work", Name: "one", BaseBranch: "main"})
	require.NoError(t, err)
	w.calls = nil

	require.ErrorIs(t, s.SwitchSandbox(t.Context(), "s2", sandbox.RuntimeHost), ErrNotFound)
	w.failing["config"] = sandboxconfig.ErrInvalid
	require.ErrorIs(t, s.SwitchSandbox(t.Context(), "s1", sandbox.RuntimeMicroVM), sandboxconfig.ErrInvalid)
	assert.Empty(t, w.calls, "what cannot work interrupts nobody")

	clear(w.failing)
	var kept *SwitchError
	w.failing["sandbox switch"] = &sandbox.Failure{Stage: sandbox.StageSandbox, Message: "no such image"}
	err = s.SwitchSandbox(t.Context(), "s1", sandbox.RuntimeMicroVM)
	require.ErrorAs(t, err, &kept)
	assert.Equal(t, "no such image", kept.Error())
	assert.Equal(t, []string{"sandbox switch"}, w.calls)

	// It has moved, and what is wrong is the new one's.
	w.switched = true
	err = s.SwitchSandbox(t.Context(), "s1", sandbox.RuntimeMicroVM)
	require.ErrorAs(t, err, new(*sandbox.Failure))
	require.NotErrorAs(t, err, &kept)

	w.calls = nil
	clear(w.failing)
	require.NoError(t, s.SwitchSandbox(t.Context(), "s1", sandbox.RuntimeHost))
	assert.Equal(t, []string{"sandbox switch", "sandbox started"}, w.calls)
	assert.Equal(t, sandbox.RuntimeHost, w.sandboxes["s1"].Runtime)
}

func TestTheConversationMovesInAndOutOfIsolation(t *testing.T) {
	const host, docker, vm = sandbox.RuntimeHost, sandbox.RuntimeDocker, sandbox.RuntimeMicroVM
	w := newWorld()
	workspace := newWorkspace(w)
	for _, way := range [][2]sandbox.RuntimeName{{docker, vm}, {vm, docker}, {host, vm}, {docker, host}} {
		require.NoError(t, workspace.MoveConversation(t.Context(), "s1", way[0], way[1]))
	}
	assert.Equal(t, []string{"copy conversation, into a sandbox: true", "copy conversation, into a sandbox: false"}, w.calls)
}

func TestASessionInTheProjectFolder(t *testing.T) {
	w := newWorld()
	w.status = worktree.Status{Condition: worktree.ConditionReady}
	// Nothing of the project's settings is used, so nobody has to approve them.
	w.failing["config"] = sandboxconfig.ErrNotApproved
	s := w.service(t)
	wanted := NewSession{ID: "s1", ProjectID: "work", Name: "Tidy up: a/b?", InProject: true}

	for _, runtime := range []sandbox.RuntimeName{sandbox.RuntimeDocker, sandbox.RuntimeMicroVM} {
		isolated := wanted
		isolated.Runtime = runtime
		_, err := s.Add(t.Context(), isolated)
		require.ErrorIs(t, err, ErrNeedsWorktree)
	}
	unnamed := wanted
	unnamed.Name = ""
	_, err := s.Add(t.Context(), unnamed)
	require.ErrorAs(t, err, new(*NameError))
	assert.Empty(t, w.calls)

	added, err := s.Add(t.Context(), wanted)
	require.NoError(t, err)
	assert.Nil(t, added.Worktree)
	assert.Equal(t, "/work", added.Folder())
	assert.Equal(t, sandbox.RuntimeHost, w.sandboxes["s1"].Runtime)
	assert.Equal(t, []string{"create session", "create sandbox", "add agent"}, w.calls)
	assert.Equal(t, worktree.ConditionReady, s.Describe(added).Overview.Condition)
	again := wanted
	again.ID, again.Name = "s2", "TIDY UP: a/b?"
	_, err = s.Add(t.Context(), again)
	require.ErrorIs(t, err, ErrNameTaken)
	again.Name = "another"
	_, err = s.Add(t.Context(), again)
	require.NoError(t, err, "several work in one folder")

	w.calls = nil
	for _, runtime := range []sandbox.RuntimeName{sandbox.RuntimeDocker, sandbox.RuntimeMicroVM} {
		require.ErrorIs(t, s.SwitchSandbox(t.Context(), "s1", runtime), ErrNeedsWorktree)
	}
	_, err = s.RestoreWorktree(t.Context(), "s1")
	require.ErrorIs(t, err, worktree.ErrNoWorktree)
	assert.Empty(t, w.calls, "nothing is stopped")
}

func TestWorkspaceInTheProjectFolder(t *testing.T) {
	w := newWorld()
	workspace := newWorkspace(w)
	w.sessions["s1"] = Session{ID: "s1", ProjectID: "work", ProjectFolder: "/work"}
	w.status = worktree.Status{Condition: worktree.ConditionReady}
	require.NoError(t, workspace.EnsureFolder(t.Context(), "s1"))
	spec, setup, err := workspace.Plan(t.Context(), "s1", sandbox.RuntimeHost)
	require.NoError(t, err)
	assert.Equal(t, sandbox.Spec{Dir: "/work"}, spec)
	assert.Empty(t, setup)
	_, _, err = workspace.Plan(t.Context(), "s1", sandbox.RuntimeDocker)
	require.ErrorIs(t, err, ErrNeedsWorktree)

	places := NewPlaces(repository{w}, worktrees{w})
	place, status, err := places.Check(t.Context(), "s1")
	require.NoError(t, err)
	assert.Equal(t, worktreefiles.Place{Folder: "/work"}, place)
	assert.Equal(t, worktree.ConditionReady, status.Condition)
	place, _, err = places.LastKnown(t.Context(), "s1")
	require.NoError(t, err)
	assert.Equal(t, worktreefiles.Place{Folder: "/work"}, place)

	w.status = worktree.Status{Condition: worktree.ConditionProjectMissing}
	require.ErrorAs(t, workspace.EnsureFolder(t.Context(), "s1"), new(*worktree.ConditionError))
	assert.NotContains(t, w.calls, "ensure worktree")

	w.sessions["s1"] = Session{ID: "s1", ProjectID: "work", ProjectFolder: "/work", DeletionPhase: DeletionRemoving}
	_, _, err = places.Check(t.Context(), "s1")
	require.ErrorIs(t, err, ErrDeleting, "as for a worktree")
}
