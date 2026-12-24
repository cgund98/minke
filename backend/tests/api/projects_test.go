package api

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/api/v1/problems"
	"github.com/cgund98/minke/backend/api/v1/projects"
	"github.com/cgund98/minke/backend/api/v1/sessions"
)

func runGit(t *testing.T, folder string, args ...string) {
	t.Helper()
	command := exec.CommandContext(t.Context(), "git", append([]string{
		"-C", folder, "-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false",
	}, args...)...)
	out, err := command.CombinedOutput()
	require.NoError(t, err, string(out))
}

// newRepository returns the folder of a repository with a commit, as Git spells it.
func newRepository(t *testing.T) string {
	t.Helper()
	folder, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	folder = filepath.Join(folder, "app")
	require.NoError(t, os.Mkdir(folder, 0o700))
	runGit(t, folder, "init", "-q", "-b", "main")
	runGit(t, folder, "commit", "-q", "--allow-empty", "-m", "first")
	return folder
}

func (s *server) openProject(t *testing.T, folder string) projects.Project {
	t.Helper()
	return decode[projects.Project](t, s.do(t, http.MethodPost, "/api/v1/projects", projects.ProjectFolder{Folder: folder}, nil), http.StatusOK)
}

func TestProjects(t *testing.T) {
	t.Parallel()
	appPath := t.TempDir()
	s := startServerIn(t, appPath)
	list := func() []projects.Project {
		return decode[projects.ProjectList](t, s.do(t, http.MethodGet, "/api/v1/projects", nil, nil), http.StatusOK).Projects
	}
	assert.Empty(t, list())

	first, second := newRepository(t), newRepository(t)
	opened := s.openProject(t, first)
	assert.Equal(t, "app", opened.Name)
	assert.Equal(t, first, opened.Folder)
	assert.NotEqual(t, opened.ID, s.openProject(t, second).ID, "the same name, but another folder")
	assert.Equal(t, opened.ID, s.openProject(t, first+"/").ID, "the same folder is the same project")

	s.send(t, `{"event":"shutdown"}`)
	s.waitForCleanExit(t)
	s = startServerIn(t, appPath)
	stored := list()
	require.Len(t, stored, 2)
	assert.Equal(t, opened.ID, stored[0].ID, "the most recently used is first")
}

func TestRefusesFoldersThatAreNoProject(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	app := newRepository(t)
	base := filepath.Dir(app)
	for _, folder := range []string{"plain", "empty", "app/src"} {
		require.NoError(t, os.Mkdir(filepath.Join(base, folder), 0o700))
	}
	runGit(t, filepath.Join(base, "empty"), "init", "-q", "-b", "main")
	runGit(t, app, "worktree", "add", "-q", filepath.Join(base, "tree"))

	for _, test := range []struct{ folder, problem, detail, instead string }{
		{filepath.Join(base, "plain"), problems.TypeFolderUnusable, "plain isn't a Git repository.", ""},
		{filepath.Join(base, "empty"), problems.TypeFolderUnusable, "empty has no commits yet.", ""},
		{filepath.Join(base, "missing"), problems.TypeFolderUnusable, "There is no folder at", ""},
		{"app", problems.TypeFolderUnusable, "Enter a full path", ""},
		{filepath.Join(app, "src"), problems.TypeRepositoryElsewhere, "src is inside app.", app},
		{filepath.Join(base, "tree"), problems.TypeRepositoryElsewhere, "tree is a worktree of app.", app},
	} {
		res := s.do(t, http.MethodPost, "/api/v1/projects", projects.ProjectFolder{Folder: test.folder}, nil)
		problem := requireProblem(t, res, http.StatusUnprocessableEntity, test.problem)
		assert.Contains(t, problem.Detail, test.detail)
		if test.instead != "" {
			assert.Equal(t, test.instead, problem.Errors[0].Value)
		}
	}
	assert.Empty(t, decode[projects.ProjectList](t, s.do(t, http.MethodGet, "/api/v1/projects", nil, nil), http.StatusOK).Projects)
}

func TestRenamesAndArchivesASession(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	s.addSession(t, newRepository(t))

	changed := decode[sessions.Session](t, s.do(t, http.MethodPatch, session, sessions.SessionChanges{Name: new("Two words")}, nil), http.StatusOK)
	assert.Equal(t, "Two words", changed.Name)
	assert.False(t, changed.Archived)
	decode[sessions.Session](t, s.do(t, http.MethodPatch, session, sessions.SessionChanges{Archived: new(true)}, nil), http.StatusOK)

	all := decode[sessions.SessionList](t, s.do(t, http.MethodGet, "/api/v1/sessions", nil, nil), http.StatusOK).Sessions
	require.Len(t, all, 1)
	assert.Equal(t, "Two words", all[0].Name)
	assert.True(t, all[0].Archived)
}
