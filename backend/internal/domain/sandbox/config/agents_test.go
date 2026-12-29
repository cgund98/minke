package config

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/project"
	"github.com/cgund98/minke/backend/internal/domain/skill"
)

func TestTheProjectsAndTheUsersAgentsAddUp(t *testing.T) {
	s, _, _ := skillFactory(
		Settings{Agents: []string{".agents/agents", "~/shared"}, Skills: []string{"~/skills"}},
		Settings{Agents: []string{"~/mine", "/opt/x"}})
	state, err := s.Get(t.Context(), "p1")
	require.NoError(t, err)
	assert.Equal(t, []skill.Entry{
		{Path: ".agents/agents", FromProject: true, Agents: true},
		{Path: "~/shared", FromProject: true, Agents: true},
		{Path: "~/mine", Agents: true},
		{Path: "/opt/x", Agents: true},
	}, state.Config.Agents, "the project's come first, and neither list replaces the other")
	assert.Equal(t, []skill.Entry{{Path: "~/skills", FromProject: true}}, state.Config.Skills, "skills are not agents")
}

func TestARefusedAgentFolderMakesAProjectFileInvalidAtItsLine(t *testing.T) {
	s, checker, _ := skillFactory(Settings{Agents: []string{"ok", "bad"}}, Settings{})
	state, err := s.Get(t.Context(), "p1")
	require.NoError(t, err)
	var invalid *InvalidError
	require.ErrorAs(t, state.Invalid, &invalid)
	assert.Equal(t, "agents[1]", invalid.Location)
	assert.Contains(t, checker.seen, skill.Entry{Path: "bad", FromProject: true, Agents: true}, "the checker is told which setting")
	assert.Empty(t, state.Config.Agents, "no sandbox starts of it")
}

func TestARefusedAgentFolderIsRefusedBeforeItIsWritten(t *testing.T) {
	s, _, _ := skillFactory(Settings{Image: new("app:1")}, Settings{})
	_, err := s.Change(t.Context(), "p1", "r1", Settings{Agents: []string{"ok", "bad"}})
	var invalid *InvalidError
	require.ErrorAs(t, err, &invalid)
	assert.Equal(t, "agents[1]", invalid.Location)
	assert.ErrorIs(t, err, ErrInvalid)
}

func TestARefusedAgentFolderInTheUsersDefaultsNamesTheirFile(t *testing.T) {
	s, _, mine := skillFactory(Settings{}, Settings{})
	_, err := s.ChangeDefaults(t.Context(), "u1", Settings{Agents: []string{"~/ok", "bad"}})
	var invalid *InvalidError
	require.ErrorAs(t, err, &invalid)
	assert.Equal(t, "agents[1]", invalid.Location)
	assert.Equal(t, "u1", mine.file.Revision, "nothing was written")

	state, err := s.ChangeDefaults(t.Context(), "u1", Settings{Agents: []string{"~/ok"}})
	require.NoError(t, err)
	assert.Equal(t, []string{"~/ok"}, state.Effective.Agents)
}

func TestAFileMayNameOnlySoManyAgentFolders(t *testing.T) {
	var many []string
	for i := range skill.MaxEntries + 1 {
		many = append(many, fmt.Sprintf("~/a%d", i))
	}
	s, _, _ := skillFactory(Settings{}, Settings{})
	_, err := s.ChangeDefaults(t.Context(), "u1", Settings{Agents: many})
	var invalid *InvalidError
	require.ErrorAs(t, err, &invalid)
	assert.Equal(t, "agents", invalid.Location)
	assert.Equal(t, "agents: there are 51 agents, and a file may name 50 at most.", invalid.Message)
}

func TestNotesOnAgentFoldersComeWithTheProjectsSettingsOnceApproved(t *testing.T) {
	s, checker, _ := skillFactory(Settings{Agents: []string{"~/p"}}, Settings{Agents: []string{"~/u"}})
	checker.notes = []skill.Note{{Entry: "~/p", FromProject: true, Message: "This folder was not found."}}

	state, err := s.Get(t.Context(), "p1")

	require.NoError(t, err)
	assert.Equal(t, checker.notes, state.AgentNotes)
	assert.Equal(t, [][]skill.Entry{{{Path: "~/p", FromProject: true, Agents: true}, {Path: "~/u", Agents: true}}}, checker.asked,
		"the project's lines and the user's, in one look")
}

func TestNoFolderIsReadForSettingsThatNobodyApproved(t *testing.T) {
	s, checker, _ := skillFactory(Settings{Agents: []string{"~/p"}}, Settings{})
	s.factory.repository.(*disk).approved = map[string]bool{}

	state, err := s.Get(t.Context(), "p1")

	require.NoError(t, err)
	assert.False(t, state.Approved)
	assert.Empty(t, state.AgentNotes)
	assert.Empty(t, checker.asked, "a file that nobody has looked at names no folder to read")
}

func TestNotesOnTheUsersAgentFoldersAreForTheirLinesAlone(t *testing.T) {
	s, checker, _ := skillFactory(Settings{Agents: []string{"~/p"}}, Settings{Agents: []string{"~/u"}})
	checker.notes = []skill.Note{{Entry: "~/u", Message: "This folder was not found."}}

	state, err := s.Defaults(t.Context())

	require.NoError(t, err)
	assert.Equal(t, checker.notes, state.AgentNotes)
	assert.Equal(t, [][]skill.Entry{{{Path: "~/u", Agents: true}}}, checker.asked)
}

func TestSessionsDoNotPayForTheNotes(t *testing.T) {
	s, checker, _ := skillFactory(Settings{Agents: []string{"~/p"}}, Settings{Agents: []string{"~/u"}})
	_, err := s.factory.look(t.Context(), project.Project{ID: "p1", Folder: "/p"})
	require.NoError(t, err)
	_, err = s.factory.lookAtDefaults(t.Context())
	require.NoError(t, err)
	assert.Empty(t, checker.asked)
}
