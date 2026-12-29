package claude

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/project"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
	"github.com/cgund98/minke/backend/internal/domain/skill"
)

type someProjects []project.Project

func (p someProjects) List(context.Context) ([]project.Project, error) { return p, nil }

// talking is one conversation, which every session has.
type talking agent.ConversationID

func (c talking) GetBySessionID(context.Context, string) (agent.StoredSession, error) {
	return agent.StoredSession{ConversationID: agent.ConversationID(c)}, nil
}

func attachedIn(folder string) func(string) string {
	return func(sessionID string) string { return filepath.Join(folder, sessionID) }
}

func TestSessionsThatCannotShareHaveTheirOwnSettings(t *testing.T) {
	data := t.TempDir()
	files := NewSandboxFiles(data, attachedIn(data), t.TempDir(), TokenFile{}, someProjects{}, talking(""), slog.New(slog.DiscardHandler))
	needs, err := files.Prepare(t.Context(), "s1", "p1", false, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(data, "sessions/s1/claude"), needs.Mounts[0].Source)
	assert.Equal(t, files.Transcripts("s1"), needs.Mounts[1].Source)
}

func TestSandboxFiles(t *testing.T) {
	data, user := t.TempDir(), t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(user, "skills"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(user, "CLAUDE.md"), []byte("be kind"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(user, "settings.json"), []byte("{}"), 0o600))
	files := NewSandboxFiles(data, attachedIn(data), user, TokenFile{}, someProjects{}, talking(""), slog.New(slog.DiscardHandler))

	needs, err := files.Prepare(t.Context(), "s1", "p1", true, nil, nil)
	require.NoError(t, err)
	settings := filepath.Join(data, "projects/p1/claude")
	assert.Equal(t, []sandbox.Mount{
		{Purpose: "Claude's settings", Source: settings, Target: "/minke/claude"},
		{Purpose: "Conversations", Source: files.Transcripts("s1"), Target: "/minke/claude/projects"},
		{Purpose: "Attached files", Source: filepath.Join(data, "s1"), Target: filepath.Join(data, "s1"), ReadOnly: true},
		{Purpose: "Your skills", Source: filepath.Join(user, "skills"), Target: "/minke/claude/skills", ReadOnly: true},
	}, needs.Mounts)
	copied, err := os.ReadFile(filepath.Join(settings, "CLAUDE.md")) //nolint:gosec // The test's own.
	require.NoError(t, err)
	assert.Equal(t, "be kind", string(copied))
	assert.NoFileExists(t, filepath.Join(settings, "settings.json"))

	// A sandbox has put links there, to have Minke write elsewhere.
	victim := filepath.Join(t.TempDir(), "victim")
	require.NoError(t, os.WriteFile(victim, []byte("mine"), 0o600))
	require.NoError(t, os.Remove(filepath.Join(settings, "CLAUDE.md")))
	require.NoError(t, os.Symlink(victim, filepath.Join(settings, "CLAUDE.md")))
	require.NoError(t, os.Remove(filepath.Join(settings, "skills")))
	require.NoError(t, os.Symlink(filepath.Dir(victim), filepath.Join(settings, "skills")))
	again, err := files.Prepare(t.Context(), "s1", "p1", true, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, needs, again)
	kept, err := os.ReadFile(victim) //nolint:gosec // The test's own.
	require.NoError(t, err)
	assert.Equal(t, "mine", string(kept))
	info, err := os.Lstat(filepath.Join(settings, "skills"))
	require.NoError(t, err)
	assert.True(t, info.IsDir())
}

// All sandboxes of a project write there, so one could keep the others from starting.
func TestADamagedFolderIsRepaired(t *testing.T) {
	data, user := t.TempDir(), t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(user, "CLAUDE.md"), []byte("be kind"), 0o600))
	files := NewSandboxFiles(data, attachedIn(data), user, TokenFile{}, someProjects{}, talking(""), slog.New(slog.DiscardHandler))
	settings := filepath.Join(data, "projects/p1/claude")
	instructions := filepath.Join(settings, "CLAUDE.md")
	require.NoError(t, os.MkdirAll(filepath.Join(instructions, "inside", "deeper"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(settings, "projects"), nil, 0o600))
	require.NoError(t, os.Chmod(filepath.Join(instructions, "inside"), 0))
	require.NoError(t, os.Chmod(settings, 0o500)) //nolint:gosec // As a sandbox may.

	_, err := files.Prepare(t.Context(), "s1", "p1", true, nil, nil)
	require.NoError(t, err)
	copied, err := os.ReadFile(instructions) //nolint:gosec // The test's own.
	require.NoError(t, err)
	assert.Equal(t, "be kind", string(copied))
	assert.DirExists(t, filepath.Join(settings, "projects"))

	require.NoError(t, os.Remove(filepath.Join(user, "CLAUDE.md")))
	require.NoError(t, os.Remove(instructions))
	require.NoError(t, os.MkdirAll(filepath.Join(instructions, "inside"), 0o700))
	_, err = files.Prepare(t.Context(), "s1", "p1", true, nil, nil)
	require.NoError(t, err)
	assert.NoFileExists(t, instructions)
	assert.NoDirExists(t, instructions)
}

func TestAReplacedTokenFileIsNoticed(t *testing.T) {
	folder := t.TempDir()
	token := filepath.Join(folder, "token")
	files := NewSandboxFiles(t.TempDir(), attachedIn(t.TempDir()), t.TempDir(), TokenFile{Path: token}, someProjects{}, talking(""), slog.New(slog.DiscardHandler))
	prepare := func() []sandbox.Mount {
		needs, err := files.Prepare(t.Context(), "s1", "p1", true, nil, nil)
		require.NoError(t, err)
		return needs.Mounts
	}
	require.NoError(t, os.WriteFile(token, []byte("old"), 0o600))
	first := prepare()
	require.NoError(t, os.WriteFile(token, []byte("written into"), 0o600))
	assert.Equal(t, first, prepare(), "a sandbox sees that by itself")
	require.NoError(t, os.WriteFile(token+".new", []byte("replaced"), 0o600))
	require.NoError(t, os.Rename(token+".new", token))
	assert.NotEqual(t, first, prepare())
}

func TestTheUsualTokenFileMayComeLater(t *testing.T) {
	usual := TokenFile{Path: filepath.Join(t.TempDir(), "secrets", "claude-token"), MayBeMissing: true}
	files := NewSandboxFiles(t.TempDir(), attachedIn(t.TempDir()), t.TempDir(), usual, someProjects{}, talking(""), slog.New(slog.DiscardHandler))
	without, err := files.Prepare(t.Context(), "s1", "p1", true, nil, nil)
	require.NoError(t, err)
	require.NoError(t, os.Mkdir(filepath.Dir(usual.Path), 0o700))
	require.NoError(t, os.WriteFile(usual.Path, []byte("secret"), 0o600))
	with, err := files.Prepare(t.Context(), "s1", "p1", true, nil, nil)
	require.NoError(t, err)
	assert.Len(t, with.Mounts, len(without.Mounts)+1)
	assert.Equal(t, "/minke/claude-token", with.Mounts[len(with.Mounts)-1].Target)
}

func TestTokenFile(t *testing.T) {
	outside, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	inside := t.TempDir()
	token := filepath.Join(outside, "token")
	require.NoError(t, os.WriteFile(token, []byte("secret"), 0o600))
	link := filepath.Join(outside, "link")
	require.NoError(t, os.Symlink(token, link))
	committed := filepath.Join(inside, "token")
	require.NoError(t, os.WriteFile(committed, []byte("secret"), 0o600))
	hidden := filepath.Join(outside, "hidden")
	require.NoError(t, os.Symlink(committed, hidden))

	for path, refused := range map[string]bool{
		token: false, link: false, committed: true, hidden: true, outside: true, filepath.Join(outside, "none"): true,
	} {
		files := NewSandboxFiles(t.TempDir(), attachedIn(t.TempDir()), t.TempDir(), TokenFile{Path: path}, someProjects{{ID: "p", Folder: inside}}, talking(""), slog.New(slog.DiscardHandler))
		needs, err := files.Prepare(t.Context(), "s1", "p1", true, nil, nil)
		if refused {
			require.Error(t, err, path)
			assert.NotContains(t, err.Error(), "secret")
			continue
		}
		require.NoError(t, err, path)
		mount := needs.Mounts[len(needs.Mounts)-1]
		assert.NotEmpty(t, mount.File)
		mount.File = ""
		assert.Equal(t, sandbox.Mount{Purpose: "Claude's token", Source: token, Target: "/minke/claude-token", ReadOnly: true}, mount)
	}
}

func TestDeleteSettings(t *testing.T) {
	folder := t.TempDir()
	files := &SandboxFiles{folder: folder}
	require.NoError(t, files.DeleteSettings("none"))
	kept := filepath.Join(files.Transcripts("s1"), "kept")
	locked := filepath.Join(files.ownSettings("s1"), "cache", "locked")
	for _, name := range []string{kept, locked, files.ownSettings("s2")} {
		require.NoError(t, os.MkdirAll(name, 0o700))
	}
	require.NoError(t, os.WriteFile(filepath.Join(locked, "file"), nil, 0o600))
	require.NoError(t, os.Chmod(locked, 0))
	require.NoError(t, files.DeleteSettings("s1"))
	assert.NoDirExists(t, files.ownSettings("s1"))
	assert.DirExists(t, kept)
	assert.DirExists(t, files.ownSettings("s2"))
}

func TestAgentFilesAreMountedOneByOne(t *testing.T) {
	folder := t.TempDir()
	file := filepath.Join(folder, "software-architect.md")
	require.NoError(t, os.WriteFile(file, []byte("---\nname: software-architect\n---\n"), 0o600))
	listed := []skill.ListedAgent{{Name: "software-architect", MountName: "software-architect", Slug: "agents-han-agents", File: file}}

	mounts, agents := AgentMounts(listed)

	require.Len(t, mounts, 1)
	assert.Equal(t, sandbox.Mount{
		Purpose: "Agent software-architect", Source: file, Target: "/minke/listed/agents-han-agents/.claude/agents/software-architect.md",
		ReadOnly: true, Listed: true, File: mounts[0].File,
	}, mounts[0], "the file, and nothing of its folder")
	assert.NotEmpty(t, mounts[0].File, "a replaced file is told from the old one")
	assert.Equal(t, []sandbox.ListedSkill{{
		Name: "software-architect", Agent: true, Slug: "agents-han-agents", Source: file, Target: mounts[0].Target,
	}}, agents)
	assert.Equal(t, []string{"/minke/listed/agents-han-agents"}, SkillDirs(agents), "the CLI reads .claude/agents of this folder")
}

func TestPrepareAddsAgentsAfterSkills(t *testing.T) {
	data, user := t.TempDir(), t.TempDir()
	files := NewSandboxFiles(data, attachedIn(data), user, TokenFile{}, someProjects{}, talking(""), slog.New(slog.DiscardHandler))
	skills := []skill.Listed{{Name: "s", MountName: "s", Slug: "team", Folder: "/x/s"}}
	agentFile := filepath.Join(t.TempDir(), "a.md")
	require.NoError(t, os.WriteFile(agentFile, nil, 0o600))
	agents := []skill.ListedAgent{{Name: "a", MountName: "a", Slug: "agents-team", File: agentFile}}

	needs, err := files.Prepare(t.Context(), "s1", "p1", true, skills, agents)

	require.NoError(t, err)
	require.Len(t, needs.Skills, 2)
	assert.False(t, needs.Skills[0].Agent)
	assert.True(t, needs.Skills[1].Agent)
	assert.Equal(t, []string{"/minke/listed/team", "/minke/listed/agents-team"}, SkillDirs(needs.Skills))
	listed := 0
	for _, m := range needs.Mounts {
		if m.Listed {
			listed++
		}
	}
	assert.Equal(t, 2, listed, "both are held back from a sandbox that exists")
}
