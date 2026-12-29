package api

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/api/v1/problems"
	"github.com/cgund98/minke/backend/api/v1/projects"
)

func TestAgentFoldersAreSettingsLikeSkills(t *testing.T) {
	t.Parallel()
	home, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	appPath := t.TempDir()
	agents := filepath.Join(home, "team", "agents")
	require.NoError(t, os.MkdirAll(agents, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(agents, "reviewer.md"), []byte("---\nname: reviewer\ndescription: Reviews\n---\nReview.\n"), 0o600))
	folder := newRepository(t)

	s := startServerIn(t, appPath, "HOME="+home)
	project := s.openProject(t, folder)
	configPath := "/api/v1/projects/" + project.ID + "/sandbox-config"
	config := decode[projects.SandboxConfig](t, s.do(t, http.MethodGet, configPath, nil, nil), http.StatusOK)
	change := func(entries ...string) response {
		return s.do(t, http.MethodPut, configPath, projects.SandboxConfigChange{
			ExpectedRevision: config.Revision, Settings: projects.SandboxSettings{Agents: entries},
		}, nil)
	}

	// A refused folder is a problem of the setting that names it, and nothing is written.
	refused := requireProblem(t, change("~/ok", "/etc"), http.StatusUnprocessableEntity, problems.TypeSandboxConfigInvalid)
	require.Len(t, refused.Errors, 1)
	assert.Equal(t, "body.settings.agents[1]", refused.Errors[0].Location)
	assert.Contains(t, refused.Errors[0].Message, "agents: /etc")
	_, statErr := os.Stat(filepath.Join(folder, ".minke/sandbox.toml"))
	assert.ErrorIs(t, statErr, os.ErrNotExist)

	written := decode[projects.SandboxConfig](t, change(".agents/agents"), http.StatusOK)
	assert.Equal(t, []string{".agents/agents"}, written.Settings.Agents)
	toml, err := os.ReadFile(filepath.Join(folder, ".minke/sandbox.toml"))
	require.NoError(t, err)
	assert.Contains(t, string(toml), "agents = ['.agents/agents']")

	// The user's own file has the setting too, and a file that is not a folder is refused.
	defaultsPath := "/api/v1/sandbox-defaults"
	require.NoError(t, os.WriteFile(filepath.Join(appPath, "sandbox.toml"), []byte("agents = ['"+agents+"']\n"), 0o600))
	defaults := decode[projects.SandboxDefaultsFile](t, s.do(t, http.MethodGet, defaultsPath, nil, nil), http.StatusOK)
	assert.Equal(t, []string{agents}, defaults.Settings.Agents)
	invalid := s.do(t, http.MethodPut, defaultsPath, projects.SandboxDefaultsChange{
		ExpectedRevision: defaults.Revision, Settings: projects.SandboxDefaultSettings{Agents: []string{filepath.Join(agents, "reviewer.md")}},
	}, nil)
	refusedFile := requireProblem(t, invalid, http.StatusUnprocessableEntity, problems.TypeSandboxConfigInvalid)
	assert.Equal(t, "body.settings.agents[0]", refusedFile.Errors[0].Location)
	assert.Contains(t, refusedFile.Errors[0].Message, "has to be a folder of agents")
}

func TestAgentFoldersNeedApprovalAndSayWhatWasSkipped(t *testing.T) {
	t.Parallel()
	home, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	appPath := t.TempDir()
	user := filepath.Join(home, "team", "agents")
	require.NoError(t, os.MkdirAll(user, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(user, "good.md"), []byte("---\nname: good\ndescription: Good\n---\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(user, "bad.md"), []byte("---\nname: bad\n---\n"), 0o600))
	folder := newRepository(t)
	projectAgents := filepath.Join(folder, ".agents")
	require.NoError(t, os.MkdirAll(projectAgents, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(projectAgents, "nodesc.md"), []byte("---\nname: nodesc\n---\n"), 0o600))

	s := startServerIn(t, appPath, "HOME="+home)
	require.NoError(t, os.WriteFile(filepath.Join(appPath, "sandbox.toml"), []byte("runtime = 'host'\nagents = ['"+user+"', '~/gone']\n"), 0o600))

	// The user's file has notes for its own lines.
	defaults := decode[projects.SandboxDefaultsFile](t, s.do(t, http.MethodGet, "/api/v1/sandbox-defaults", nil, nil), http.StatusOK)
	assert.ElementsMatch(t, []projects.AgentNote{
		{Entry: user, Message: "Bad.md needs a name and a description in its frontmatter."},
		{Entry: "~/gone", Message: "This folder was not found."},
	}, defaults.AgentNotes)

	// A repository's file names a folder, and nobody has approved it: nothing of the folder is read.
	writeSandboxFile(t, folder, "agents = ['.agents']\n")
	project := s.openProject(t, folder)
	path := "/api/v1/projects/" + project.ID + "/sandbox-config"
	waiting := decode[projects.SandboxConfig](t, s.do(t, http.MethodGet, path, nil, nil), http.StatusOK)
	assert.False(t, waiting.Approved)
	assert.Empty(t, waiting.AgentNotes)
	requireProblem(t, s.do(t, http.MethodPut, path, projects.SandboxConfigChange{
		ExpectedRevision: waiting.Revision, Settings: projects.SandboxSettings{Agents: []string{".agents", "other"}},
	}, nil), http.StatusConflict, problems.TypeSandboxConfigUnapproved)

	// Once approved, the project's lines and the user's both have their notes.
	approved := decode[projects.SandboxConfig](t,
		s.do(t, http.MethodPost, path+"/approve", projects.SandboxConfigApproval{Revision: waiting.Revision}, nil), http.StatusOK)
	assert.True(t, approved.Approved)
	assert.Contains(t, approved.AgentNotes, projects.AgentNote{Entry: ".agents", FromProject: true, Message: "Nodesc.md needs a name and a description in its frontmatter."})
	assert.Contains(t, approved.AgentNotes, projects.AgentNote{Entry: "~/gone", Message: "This folder was not found."})

	// Another line in the file is a new revision, which needs approval again.
	writeSandboxFile(t, folder, "agents = ['.agents', 'more']\n")
	changed := decode[projects.SandboxConfig](t, s.do(t, http.MethodGet, path, nil, nil), http.StatusOK)
	assert.False(t, changed.Approved, "a changed agents line is not approved by the earlier approval")
	assert.NotEqual(t, approved.Revision, changed.Revision)
}
