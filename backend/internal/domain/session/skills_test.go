package session

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/sandbox"
	sandboxconfig "github.com/cgund98/minke/backend/internal/domain/sandbox/config"
	"github.com/cgund98/minke/backend/internal/domain/skill"
)

type fakeSkills struct {
	found  []skill.Found
	listed []skill.Listed
	agents []skill.ListedAgent
}

func (f fakeSkills) ResolveAgents(context.Context, string, []skill.Entry) (skill.AgentResult, error) {
	return skill.AgentResult{Listed: f.agents}, nil
}

func (f fakeSkills) Resolve(context.Context, string, []skill.Entry) (skill.Result, error) {
	return skill.Result{Listed: f.listed}, nil
}
func (f fakeSkills) Discover(string) []skill.Found    { return f.found }
func (f fakeSkills) Text(file string) (string, error) { return "text of " + file, nil }

func skillService(t *testing.T, w *world, details sandbox.Details, skills fakeSkills) *Service {
	t.Helper()
	w.details = details
	w.config = sandboxconfig.Config{Skills: []skill.Entry{{Path: "~/a/SKILL.md"}}}
	w.sessions["s1"] = Session{ID: "s1", ProjectID: "work"}
	svc := w.service(t)
	svc.skills = skills
	return svc
}

func TestTheSkillsOfASession(t *testing.T) {
	w := newWorld()
	skills := fakeSkills{
		found: []skill.Found{
			{Name: "write-pr", Group: skill.GroupProject, File: "/p/.claude/skills/write-pr/SKILL.md", Meta: skill.Meta{Description: "d"}},
			{Name: "secret", Group: skill.GroupYours, File: "/h/.claude/skills/secret/SKILL.md", Meta: skill.Meta{Hidden: true}},
		},
		listed: []skill.Listed{
			{Name: "write-pr", Slug: "me-skills", Folder: "/h/a", File: "/h/a/SKILL.md", Entry: skill.Entry{Path: "~/a/SKILL.md"}},
			{Name: "deploy", Slug: "me-skills", Folder: "/h/b", File: "/h/b/SKILL.md", Entry: skill.Entry{Path: "~/b/SKILL.md"}, Warnings: []string{"many"}},
		},
	}
	has := sandbox.Details{Runtime: sandbox.RuntimeDocker, Spec: sandbox.Spec{Dir: "/d", Skills: []sandbox.ListedSkill{{Name: "write-pr", Slug: "me-skills", Source: "/h/a"}}}}
	svc := skillService(t, w, has, skills)
	session := Session{ID: "s1"}

	items, err := svc.SessionSkills(t.Context(), session.ID)
	require.NoError(t, err)
	var names []string
	for _, i := range items {
		names = append(names, i.Name)
	}
	assert.Equal(t, []string{"write-pr", "me-skills:write-pr", "deploy"}, names, "hidden skills are not offered, and a later skill of one name gets its slug")
	assert.True(t, items[0].Available)
	assert.True(t, items[1].Available, "the sandbox has it")
	assert.False(t, items[2].Available, "it waits for a rebuild")
	assert.Equal(t, []string{"many"}, items[2].Warnings)
	assert.Equal(t, skill.GroupYours, items[2].Group)

	text, err := svc.SkillFile(t.Context(), session.ID, "deploy")
	require.NoError(t, err)
	assert.Equal(t, "text of /h/b/SKILL.md", text)
	_, err = svc.SkillFile(t.Context(), session.ID, "secret")
	assert.ErrorIs(t, err, ErrNoSuchSkill)
}

func TestTheHostSandboxHasOnlyWhatTheAgentReadsItself(t *testing.T) {
	w := newWorld()
	skills := fakeSkills{
		found:  []skill.Found{{Name: "a", Group: skill.GroupYours, File: "/h/.claude/skills/a/SKILL.md"}},
		listed: []skill.Listed{{Name: "b", Slug: "x", Folder: "/h/b", File: "/h/b/SKILL.md"}},
	}
	svc := skillService(t, w, sandbox.Details{Runtime: sandbox.RuntimeHost}, skills)
	session := Session{ID: "s1"}
	items, err := svc.SessionSkills(t.Context(), session.ID)
	require.NoError(t, err)
	require.Len(t, items, 2)
	assert.True(t, items[0].Available)
	assert.False(t, items[1].Available)
}

func TestOnlyASkillOfTheSessionCanBeAsked(t *testing.T) {
	w := newWorld()
	skills := fakeSkills{found: []skill.Found{{Name: "write-pr", Group: skill.GroupProject, File: "/p/SKILL.md"}}}
	svc := skillService(t, w, sandbox.Details{Runtime: sandbox.RuntimeDocker}, skills)
	require.NoError(t, svc.CheckSkill(t.Context(), "s1", "write-pr"))
	assert.ErrorIs(t, svc.CheckSkill(t.Context(), "s1", "clear"), ErrNoSuchSkill, "the CLI's own commands are no skills")
}

func TestNothingWaitsForARebuildBeforeASandboxIsMade(t *testing.T) {
	w := newWorld()
	skills := fakeSkills{listed: []skill.Listed{
		{Name: "deploy", Slug: "me-skills", Folder: "/h/b", File: "/h/b/SKILL.md", Entry: skill.Entry{Path: "~/b"}},
	}}
	svc := skillService(t, w, sandbox.Details{Runtime: sandbox.RuntimeDocker}, skills)

	items, err := svc.SessionSkills(t.Context(), "s1")
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.True(t, items[0].Available, "the sandbox will be made with it")
}

func TestAnAgentThatTheSandboxLacksIsAChangeOfSkills(t *testing.T) {
	has := sandbox.ListedSkill{Name: "reviewer", Agent: true, Slug: "agents-han", Source: "/han/reviewer.md", Target: "/minke/listed/agents-han/.claude/agents/reviewer.md"}
	listed := skill.ListedAgent{Name: "reviewer", Slug: "agents-han", File: "/han/reviewer.md"}
	for name, test := range map[string]struct {
		agents []skill.ListedAgent
		spec   []sandbox.ListedSkill
		want   bool
	}{
		"the same":              {[]skill.ListedAgent{listed}, []sandbox.ListedSkill{has}, false},
		"added":                 {[]skill.ListedAgent{listed}, nil, true},
		"taken out":             {nil, []sandbox.ListedSkill{has}, true},
		"a skill of that name":  {nil, []sandbox.ListedSkill{{Name: "reviewer", Slug: "agents-han", Source: "/han/reviewer.md"}}, true},
		"another file, renamed": {[]skill.ListedAgent{{Name: "reviewer", Slug: "agents-han", File: "/other/reviewer.md"}}, []sandbox.ListedSkill{has}, true},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld()
			w.sessions["s"] = Session{ID: "s", ProjectID: "work"}
			w.config = sandboxconfig.Config{Image: "app:1", Runtime: sandbox.RuntimeDocker, Agents: []skill.Entry{{Path: "~/han", Agents: true}}}
			w.details.Runtime = sandbox.RuntimeDocker
			w.details.Spec = sandbox.Spec{Dir: "/w", Skills: test.spec}
			svc := w.service(t)
			svc.skills = fakeSkills{agents: test.agents}

			details, err := svc.SandboxDetails(t.Context(), "s")

			require.NoError(t, err)
			assert.Equal(t, test.want, details.SkillsChanged)
		})
	}
}

// resolvingAgents answers for ResolveAgents like the real resolver, and counts the calls.
type resolvingAgents struct {
	fakeSkills
	calls   *int
	refused error
}

func (r resolvingAgents) ResolveAgents(ctx context.Context, folder string, entries []skill.Entry) (skill.AgentResult, error) {
	*r.calls++
	if r.refused != nil {
		return skill.AgentResult{}, r.refused
	}
	return r.fakeSkills.ResolveAgents(ctx, folder, entries)
}

func TestTheHostSandboxGetsNoAgents(t *testing.T) {
	w := newWorld()
	workspace := newWorkspace(w)
	calls := 0
	workspace.Skills = resolvingAgents{fakeSkills: fakeSkills{agents: []skill.ListedAgent{{Name: "reviewer", Slug: "agents-han", File: "/han/reviewer.md"}}}, calls: &calls}
	w.config = sandboxconfig.Config{Runtime: sandbox.RuntimeDocker, Agents: []skill.Entry{{Path: "~/han", Agents: true}}}

	spec, _, err := workspace.Plan(t.Context(), "s1", sandbox.RuntimeHost)

	require.NoError(t, err)
	assert.Empty(t, spec.Mounts)
	assert.Empty(t, spec.Skills)
	assert.Zero(t, calls, "the agent on this computer reads what it finds by itself, so nothing is resolved")
	assert.Nil(t, w.preparedWithAgents)
}

func TestAContainerIsMadeWithTheAgentsThatTheSettingsName(t *testing.T) {
	w := newWorld()
	workspace := newWorkspace(w)
	calls := 0
	listed := skill.ListedAgent{Name: "reviewer", Slug: "agents-han", File: "/han/reviewer.md"}
	workspace.Skills = resolvingAgents{fakeSkills: fakeSkills{agents: []skill.ListedAgent{listed}}, calls: &calls}
	w.config = sandboxconfig.Config{Image: "app:1", Runtime: sandbox.RuntimeDocker, Agents: []skill.Entry{{Path: "~/han", Agents: true}}}

	_, _, err := workspace.Plan(t.Context(), "s1", sandbox.RuntimeDocker)

	require.NoError(t, err)
	assert.Equal(t, []skill.ListedAgent{listed}, w.preparedWithAgents)

	// A folder that is refused now is a problem of the settings, and no sandbox is made.
	workspace.Skills = resolvingAgents{calls: &calls, refused: &skill.RefusedError{Code: skill.CodeCredentials, Message: "agents: ~/.ssh is in ~/.ssh."}}
	_, _, err = workspace.Plan(t.Context(), "s1", sandbox.RuntimeDocker)
	var invalid *sandboxconfig.InvalidError
	require.ErrorAs(t, err, &invalid)
	assert.Equal(t, "agents: ~/.ssh is in ~/.ssh.", invalid.Message)
}
