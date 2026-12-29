package skill

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func agent(name string) Meta { return Meta{Name: name, Description: "does " + name} }

func TestResolveAgentsFindsFilesInOneFolder(t *testing.T) {
	d := newDisk().
		skill("/opt/han/agents/software-architect.md", agent("software-architect")).
		skill("/opt/han/agents/reviewer.md", agent("reviewer")).
		skill("/opt/han/agents/nodescription.md", Meta{Name: "x"}).
		skill("/opt/han/agents/deeper/hidden.md", agent("hidden")).
		skill("/opt/han/agents/some-skill/SKILL.md", Meta{Name: "a skill"})
	out, err := resolver(d).ResolveAgents(t.Context(), "", []Entry{{Path: "/opt/han/agents"}})
	require.NoError(t, err)
	require.Len(t, out.Listed, 2)
	assert.Equal(t, "reviewer", out.Listed[0].Name)
	assert.Equal(t, "/opt/han/agents/software-architect.md", out.Listed[1].File)
	assert.Equal(t, "agents-han-agents", out.Listed[1].Slug)
	require.Len(t, out.Skipped, 1)
	assert.Contains(t, out.Skipped[0].Problem, "nodescription.md needs a name and a description")
}

func TestResolveAgentsCapsAtTwoHundred(t *testing.T) {
	d := newDisk()
	for i := range MaxAgentFiles + 1 {
		d.skill(fmt.Sprintf("/opt/a/agent-%03d.md", i), agent(fmt.Sprintf("a%03d", i)))
	}
	out, err := resolver(d).ResolveAgents(t.Context(), "", []Entry{{Path: "/opt/a"}})
	require.NoError(t, err)
	assert.Len(t, out.Listed, MaxAgentFiles)
	require.Len(t, out.Skipped, 1)
	assert.Contains(t, out.Skipped[0].Problem, "only the first 200")
}

func TestResolveAgentsRefusesWithAgentsInTheMessage(t *testing.T) {
	d := newDisk().skill(home+"/.ssh/k/x.md", agent("x")).skill(home+"/real/leak.md", agent("leak"))
	d.links[home+"/innocent"] = home + "/.ssh/k"
	r := resolver(d)
	for _, tc := range []struct{ name, path, code string }{
		{"credentials", "~/.ssh/k", CodeCredentials},
		{"through a link", "~/innocent", CodeCredentials},
		{"home", home, CodeHome},
		{"relative in the user's file", "x", CodeRelative},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := r.ResolveAgents(t.Context(), "", []Entry{{Path: tc.path}})
			var refused *RefusedError
			require.ErrorAs(t, err, &refused)
			assert.Equal(t, tc.code, refused.Code)
			assert.Contains(t, refused.Message, "agents: ")
			assert.NotContains(t, refused.Message, "skill")
		})
	}
}

func TestResolveAgentsRefusesAFileThatIsLinkedToSecrets(t *testing.T) {
	d := newDisk().skill(home+"/.ssh/id.md", agent("id")).skill("/opt/a/ok.md", agent("ok"))
	d.links["/opt/a/innocent.md"] = home + "/.ssh/id.md"
	_, err := resolver(d).ResolveAgents(t.Context(), "", []Entry{{Path: "/opt/a"}})
	var refused *RefusedError
	require.ErrorAs(t, err, &refused)
	assert.Equal(t, CodeCredentials, refused.Code)
	assert.Contains(t, refused.Message, "is a link to")
}

func TestResolveAgentsRefusesAFile(t *testing.T) {
	d := newDisk().skill("/opt/a/one.md", agent("one"))
	_, err := resolver(d).ResolveAgents(t.Context(), "", []Entry{{Path: "/opt/a/one.md"}})
	var refused *RefusedError
	require.ErrorAs(t, err, &refused)
	assert.Equal(t, CodeNotASkill, refused.Code)
	assert.Equal(t, "agents: /opt/a/one.md has to be a folder of agents.", refused.Message)
}

func TestResolveAgentsLeavesOutWhatClaudeLoads(t *testing.T) {
	d := newDisk().skill(home+"/.claude/agents/mine.md", agent("mine")).skill("/opt/a/other.md", agent("other"))
	out, err := resolver(d).ResolveAgents(t.Context(), "", []Entry{{Path: "~/.claude/agents"}, {Path: "/opt/a"}})
	require.NoError(t, err)
	require.Len(t, out.Listed, 1)
	assert.Equal(t, "other", out.Listed[0].Name)
}

func TestResolveAgentsSlugsAndNames(t *testing.T) {
	d := newDisk().skill("/a/x/agents/dup.md", agent("dup")).skill("/b/x/agents/dup.md", agent("dup")).
		skill("/a/x/agents/odd.md", agent("my agent")).skill("/a/x/agents/two.md", agent("dup"))
	out, err := resolver(d).ResolveAgents(t.Context(), "", []Entry{{Path: "/a/x/agents"}, {Path: "/b/x/agents"}})
	require.NoError(t, err)
	require.Len(t, out.Listed, 3)
	assert.Equal(t, "agents-x-agents", out.Listed[0].Slug)
	assert.Equal(t, "my-agent", out.Listed[1].MountName)
	assert.Equal(t, "agents-x-agents-2", out.Listed[2].Slug)
	require.Len(t, out.Skipped, 1)
	assert.Contains(t, out.Skipped[0].Problem, "also named dup")
}

func TestMessagesNameTheSetting(t *testing.T) {
	assert.Equal(t, "agents: there are 51 agents, and a file may name 50 at most.", TooManyOf(Entry{Agents: true}, 51).Error())
	assert.Equal(t, "skills: there are 51 skills, and a file may name 50 at most.", TooMany(51).Error())
}

func TestAgentNotesSayWhatIsWrongInSentences(t *testing.T) {
	d := newDisk().skill("/opt/a/nodescription.md", Meta{Name: "x"}).skill("/opt/a/ok.md", agent("ok"))
	for i := range MaxAgentFiles {
		d.skill(fmt.Sprintf("/opt/big/a%03d.md", i), agent(fmt.Sprintf("a%03d", i)))
	}
	d.skill("/opt/big/z.md", agent("z"))
	notes, err := resolver(d).AgentNotes(t.Context(), "", []Entry{{Path: "/opt/a"}, {Path: "/opt/missing"}, {Path: "/opt/big", FromProject: false}})

	require.NoError(t, err)
	assert.Equal(t, []Note{
		{Entry: "/opt/a", Message: "Nodescription.md needs a name and a description in its frontmatter."},
		{Entry: "/opt/missing", Message: "This folder was not found."},
		{Entry: "/opt/big", Message: "This folder has more than 200 agent files, and only the first 200 are used."},
	}, notes)
}

func TestAgentNotesLeaveARefusedLineToTheSettings(t *testing.T) {
	notes, err := resolver(newDisk()).AgentNotes(t.Context(), "", []Entry{{Path: "~/.ssh"}})
	require.NoError(t, err)
	assert.Empty(t, notes)
}
