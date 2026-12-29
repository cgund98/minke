package config

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/skill"
)

// refusing refuses a line that has "bad" in it, as the real checker does for a folder that
// never holds a skill.
type refusing struct {
	seen  []skill.Entry
	notes []skill.Note
	asked [][]skill.Entry
}

func (r *refusing) AgentNotes(_ context.Context, _ string, entries []skill.Entry) ([]skill.Note, error) {
	r.asked = append(r.asked, entries)
	return r.notes, nil
}

func (r *refusing) Check(_ context.Context, _ string, e skill.Entry) error {
	r.seen = append(r.seen, e)
	if e.Path == "bad" || e.Path == "~/bad/SKILL.md" {
		return &skill.RefusedError{Code: skill.CodeCredentials, Entry: e.Path, Message: "skills: " + e.Path + " is in ~/.ssh, where credentials are kept. Skills cannot come from there."}
	}
	if e.Path == "broken" {
		return errors.New("the disk is gone")
	}
	return nil
}

func skillFactory(project, user Settings) (*Service, *refusing, *userFile) {
	d := &disk{file: File{Exists: true, Revision: "r1", Settings: project}, approved: map[string]bool{"r1": true}}
	mine := &userFile{disk: disk{file: File{Exists: true, Revision: "u1", Settings: user}}}
	checker := &refusing{}
	return NewService(NewFactory(d, mine, d, GlobalDefaults, 8, nil, &hostClaude{}, checker), d), checker, mine
}

func TestTheProjectsAndTheUsersSkillsAddUp(t *testing.T) {
	s, _, _ := skillFactory(
		Settings{Skills: []string{".agents/a/SKILL.md", "~/shared/SKILL.md"}},
		Settings{Skills: []string{"~/mine/SKILL.md", "/opt/x/SKILL.md"}})
	state, err := s.Get(t.Context(), "p1")
	require.NoError(t, err)
	assert.Equal(t, []skill.Entry{
		{Path: ".agents/a/SKILL.md", FromProject: true},
		{Path: "~/shared/SKILL.md", FromProject: true},
		{Path: "~/mine/SKILL.md"},
		{Path: "/opt/x/SKILL.md"},
	}, state.Config.Skills, "the project's come first, and neither list replaces the other")
}

func TestAProjectWithoutSkillsKeepsTheUsers(t *testing.T) {
	s, _, _ := skillFactory(Settings{Image: new("app:1")}, Settings{Skills: []string{"~/mine/SKILL.md"}})
	state, err := s.Get(t.Context(), "p1")
	require.NoError(t, err)
	assert.Equal(t, []skill.Entry{{Path: "~/mine/SKILL.md"}}, state.Config.Skills)
}

func TestARefusedSkillInAProjectFileMakesItInvalidAtItsLine(t *testing.T) {
	s, _, _ := skillFactory(Settings{Skills: []string{"ok", "bad"}}, Settings{})
	state, err := s.Get(t.Context(), "p1")
	require.NoError(t, err)
	var invalid *InvalidError
	require.ErrorAs(t, state.Invalid, &invalid)
	assert.Equal(t, "skills[1]", invalid.Location)
	assert.Contains(t, invalid.Message, "skills: bad is in ~/.ssh, where credentials are kept.")
	assert.Empty(t, state.Config.Skills, "no sandbox starts of it")
}

func TestARefusedSkillIsRefusedBeforeItIsWritten(t *testing.T) {
	s, _, _ := skillFactory(Settings{Image: new("app:1")}, Settings{})
	_, err := s.Change(t.Context(), "p1", "r1", Settings{Skills: []string{"ok", "bad"}})
	var invalid *InvalidError
	require.ErrorAs(t, err, &invalid)
	assert.Equal(t, "skills[1]", invalid.Location)
	assert.ErrorIs(t, err, ErrInvalid)
}

func TestARefusedSkillInTheUsersDefaultsNamesTheirFile(t *testing.T) {
	s, _, mine := skillFactory(Settings{}, Settings{})
	_, err := s.ChangeDefaults(t.Context(), "u1", Settings{Skills: []string{"~/ok/SKILL.md", "~/bad/SKILL.md"}})
	var invalid *InvalidError
	require.ErrorAs(t, err, &invalid)
	assert.Equal(t, "skills[1]", invalid.Location)
	assert.Equal(t, "/minke/sandbox.toml", invalid.File)
	assert.Equal(t, "u1", mine.file.Revision, "nothing was written")

	state, err := s.ChangeDefaults(t.Context(), "u1", Settings{Skills: []string{"~/ok/SKILL.md"}})
	require.NoError(t, err)
	assert.Equal(t, []string{"~/ok/SKILL.md"}, state.Effective.Skills)
}

func TestSkillsInTheUsersFileAreHandedToTheCheckerAsTheirs(t *testing.T) {
	s, checker, _ := skillFactory(Settings{Skills: []string{"p"}}, Settings{Skills: []string{"u"}})
	_, err := s.Get(t.Context(), "p1")
	require.NoError(t, err)
	assert.Contains(t, checker.seen, skill.Entry{Path: "p", FromProject: true})
	assert.Contains(t, checker.seen, skill.Entry{Path: "u"})
}

func TestAFileMayNameOnlySoManySkills(t *testing.T) {
	var many []string
	for i := range skill.MaxEntries + 1 {
		many = append(many, fmt.Sprintf("~/s%d/SKILL.md", i))
	}
	s, _, _ := skillFactory(Settings{}, Settings{})
	_, err := s.ChangeDefaults(t.Context(), "u1", Settings{Skills: many})
	var invalid *InvalidError
	require.ErrorAs(t, err, &invalid)
	assert.Contains(t, invalid.Message, "a file may name 50 at most")
}

func TestAProblemWithTheDiskIsNoRefusal(t *testing.T) {
	s, _, _ := skillFactory(Settings{Skills: []string{"broken"}}, Settings{})
	_, err := s.Get(t.Context(), "p1")
	require.ErrorContains(t, err, "the disk is gone")
	assert.NotErrorIs(t, err, ErrInvalid)
}
