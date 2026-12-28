package api

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/api/v1/chat"
	"github.com/cgund98/minke/backend/api/v1/problems"
	"github.com/cgund98/minke/backend/api/v1/projects"
	"github.com/cgund98/minke/backend/api/v1/skills"
)

func writeSkill(t *testing.T, folder, name, text string) string {
	t.Helper()
	dir := filepath.Join(folder, name)
	require.NoError(t, os.MkdirAll(dir, 0o700))
	file := filepath.Join(dir, "SKILL.md")
	require.NoError(t, os.WriteFile(file, []byte(text), 0o600))
	return file
}

func skillNames(list skills.SkillList) []string {
	names := make([]string, len(list.Skills))
	for i, s := range list.Skills {
		names[i] = s.Name
	}
	return names
}

func TestSkills(t *testing.T) {
	t.Parallel()
	home, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	appPath := t.TempDir()
	writeSkill(t, filepath.Join(home, ".claude/skills"), "tidy", "---\ndescription: Tidy up\nargument-hint: '[what]'\n---\nTidy.\n")
	writeSkill(t, filepath.Join(home, ".claude/skills"), "internal", "---\nuser-invocable: false\n---\nNo.\n")
	deploy := writeSkill(t, filepath.Join(home, "team"), "deploy", "---\nname: ship\ndescription: Ship it\n---\nShip.\n")
	folder := newRepository(t)
	writeSkill(t, filepath.Join(folder, ".claude/skills"), "write-pr", "---\ndescription: Write a PR\n---\nWrite.\n")
	// A session works in a worktree, which has what is committed.
	runGit(t, folder, "add", ".claude")
	runGit(t, folder, "commit", "-q", "-m", "skills")

	s := startServerIn(t, appPath, "HOME="+home)
	project := s.openProject(t, folder)
	path := "/api/v1/projects/" + project.ID + "/skills"
	list := decode[skills.SkillList](t, s.do(t, http.MethodGet, path, nil, nil), http.StatusOK)
	assert.Equal(t, []string{"write-pr", "tidy"}, skillNames(list), "the project's first; a skill that people cannot use is not offered")
	assert.Equal(t, "project", list.Skills[0].Group)
	assert.Equal(t, "yours", list.Skills[1].Group)
	assert.Equal(t, "[what]", list.Skills[1].ArgumentHint)
	assert.Equal(t, "Tidy up", list.Skills[1].Description)

	// The user's own list and the project's list combine. A refused path is a problem of the
	// setting that has it, and nothing is written.
	configPath := "/api/v1/projects/" + project.ID + "/sandbox-config"
	config := decode[projects.SandboxConfig](t, s.do(t, http.MethodGet, configPath, nil, nil), http.StatusOK)
	change := func(entries ...string) response {
		return s.do(t, http.MethodPut, configPath, projects.SandboxConfigChange{
			ExpectedRevision: config.Revision, Settings: projects.SandboxSettings{Skills: entries},
		}, nil)
	}
	refused := requireProblem(t, change("/etc/passwd"), http.StatusUnprocessableEntity, problems.TypeSandboxConfigInvalid)
	require.Len(t, refused.Errors, 1)
	assert.Equal(t, "body.settings.skills[0]", refused.Errors[0].Location)
	assert.Contains(t, refused.Errors[0].Message, "/etc/passwd")
	config = decode[projects.SandboxConfig](t, s.do(t, http.MethodGet, configPath, nil, nil), http.StatusOK)
	assert.False(t, config.Exists, "a refused list writes no file")
	_, statErr := os.Stat(filepath.Join(folder, ".minke/sandbox.toml"))
	assert.ErrorIs(t, statErr, os.ErrNotExist)

	require.NoError(t, os.WriteFile(filepath.Join(appPath, "sandbox.toml"), []byte("runtime = 'host'\nskills = ['"+filepath.Dir(filepath.Dir(deploy))+"']\n"), 0o600))
	list = decode[skills.SkillList](t, s.do(t, http.MethodGet, path, nil, nil), http.StatusOK)
	assert.Equal(t, []string{"write-pr", "tidy", "ship"}, skillNames(list))
	assert.Equal(t, filepath.Dir(filepath.Dir(deploy)), list.Skills[2].Source)
	assert.True(t, list.Skills[2].HasFile)

	// A host session has only what the agent reads by itself.
	s.addSession(t, folder)
	var inSession skills.SkillList
	// The worktree is made in the background.
	require.Eventually(t, func() bool {
		inSession = decode[skills.SkillList](t, s.do(t, http.MethodGet, session+"/skills", nil, nil), http.StatusOK)
		return len(inSession.Skills) == 3
	}, 10*time.Second, 50*time.Millisecond)
	require.Len(t, inSession.Skills, 3)
	assert.True(t, inSession.Skills[1].Available)
	assert.False(t, inSession.Skills[2].Available, "a listed skill needs a sandbox")

	file := decode[skills.SkillText](t, s.do(t, http.MethodGet, session+"/skills/ship/file", nil, nil), http.StatusOK)
	assert.Contains(t, file.Text, "Ship it")
	requireProblem(t, s.do(t, http.MethodGet, session+"/skills/internal/file", nil, nil), http.StatusNotFound, problems.TypeSkillNotFound)
	requireProblem(t, s.do(t, http.MethodGet, session+"/skills/nothing/file", nil, nil), http.StatusNotFound, problems.TypeSkillNotFound)
}

func TestAMessageCanAskForASkill(t *testing.T) {
	t.Parallel()
	folder := newRepository(t)
	writeSkill(t, filepath.Join(folder, ".claude/skills"), "write-pr", "---\ndescription: Write a PR\n---\nWrite.\n")
	runGit(t, folder, "add", ".claude")
	runGit(t, folder, "commit", "-q", "-m", "skills")
	s := startServer(t)
	s.addSession(t, folder)
	require.Eventually(t, func() bool { // The worktree is made in the background.
		return s.do(t, http.MethodGet, session+"/skills/write-pr/file", nil, nil).status == http.StatusOK
	}, 10*time.Second, 50*time.Millisecond)
	send := func(draft chat.MessageDraft) response {
		return s.do(t, http.MethodPut, session+"/messages/"+uuid.NewString(), draft, nil)
	}
	assert.Equal(t, http.StatusAccepted, send(chat.MessageDraft{Skill: "write-pr"}).status, "a skill alone is a message")
	assert.Equal(t, http.StatusAccepted, send(chat.MessageDraft{Skill: "write-pr", Text: "for the fix"}).status)
	assert.Equal(t, http.StatusUnprocessableEntity, send(chat.MessageDraft{}).status, "nothing is no message")
	assert.Equal(t, http.StatusUnprocessableEntity, send(chat.MessageDraft{Skill: "Write PR"}).status, "a name has no spaces")
	requireProblem(t, send(chat.MessageDraft{Skill: "clear"}), http.StatusNotFound, problems.TypeSkillNotFound)
}
