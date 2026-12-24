package worktree

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConditionsAndWhatRestores(t *testing.T) {
	ready := Glance{RepositoryPresent: true, Content: ContentFiles, HasGitFile: true}
	files := Glance{RepositoryPresent: true, Content: ContentFiles}
	nothing := Glance{RepositoryPresent: true, Content: ContentNothing}
	for name, test := range map[string]struct {
		facts       Facts
		condition   Condition
		action      restoreAction
		nothingLeft bool
	}{
		"ready":                      {Facts{Glance: ready, Connected: true, Registered: true}, ConditionReady, restoreNothing, false},
		"project away":               {Facts{Glance: Glance{Content: ContentNothing}}, ConditionProjectMissing, restoreNothing, false},
		"deleted":                    {Facts{Glance: nothing, Registered: true, BranchExists: true}, ConditionMissing, restoreFromIndex, false},
		"deleted on no branch":       {Facts{Glance: nothing, Registered: true}, ConditionMissing, restoreFromIndex, false},
		"registration gone too":      {Facts{Glance: nothing, BranchExists: true}, ConditionMissing, restoreFromBranch, false},
		"all gone":                   {Facts{Glance: nothing}, ConditionMissing, restoreNothing, true},
		"branch is used elsewhere":   {Facts{Glance: nothing, BranchExists: true, BranchUsedAt: "/x"}, ConditionMissing, restoreRefusedUsed, false},
		"moved with Git":             {Facts{Glance: nothing, MovedTo: "/x", BranchExists: true, BranchUsedAt: "/x"}, ConditionMissing, restoreRefusedMoved, false},
		"lost its .git file":         {Facts{Glance: files, Registered: true, BranchExists: true}, ConditionDisconnected, restoreGitFile, false},
		"files without registration": {Facts{Glance: files, BranchExists: true}, ConditionUnrecognized, restoreNothing, false},
		"another repository":         {Facts{Glance: ready, Registered: true}, ConditionUnrecognized, restoreNothing, false},
		"a link":                     {Facts{Glance: Glance{RepositoryPresent: true, Content: ContentNotAFolder}, Registered: true}, ConditionUnrecognized, restoreNothing, false},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, Status{Condition: test.condition, NothingLeft: test.nothingLeft}, statusOf(test.facts))
			assert.Equal(t, test.action, restoreActionOf(test.facts))
		})
	}
}

func TestTurns(t *testing.T) {
	turns := NewTurns()
	var ended []string
	turns.WhenEnded(func(id string) { ended = append(ended, "git "+id) }, func(id string) { ended = append(ended, "agent "+id) })

	assert.True(t, turns.TakeForAgent("s1"))
	assert.True(t, turns.TakeForAgent("s1"), "again changes nothing")
	assert.True(t, turns.AgentWorks("s1"))
	_, ok := turns.TakeForGit("s1")
	assert.False(t, ok)
	other, ok := turns.TakeForGit("s2")
	assert.True(t, ok, "each session has turns of its own")
	other()

	turns.EndForAgent("s1")
	turns.EndForAgent("s1")
	end, ok := turns.TakeForGit("s1")
	assert.True(t, ok)
	_, ok = turns.TakeForGit("s1")
	assert.False(t, ok, "one step at a time")
	assert.False(t, turns.TakeForAgent("s1"))
	turns.EndForAgent("s1") // It has no turn to end.
	assert.False(t, turns.TakeForAgent("s1"))
	end()
	assert.True(t, turns.TakeForAgent("s1"))
	assert.Equal(t, []string{"git s2", "agent s1", "git s1"}, ended)
}

func TestBlockedTurns(t *testing.T) {
	turns := NewTurns()
	var ended []string
	turns.WhenEnded(func(id string) { ended = append(ended, id) }, func(string) {})
	require.True(t, turns.TakeForAgent("s1"))
	unblock, ok := turns.Block("s1")
	require.True(t, ok, "whoever blocks them stops the agent")
	assert.True(t, turns.TakeForAgent("s1"), "it still has its turn")
	turns.EndForAgent("s1")

	assert.False(t, turns.TakeForAgent("s1"))
	_, ok = turns.TakeForGit("s1")
	assert.False(t, ok)
	_, ok = turns.Block("s1")
	assert.False(t, ok)
	unblock()
	assert.Equal(t, []string{"s1"}, ended)

	_, ok = turns.TakeForGit("s1")
	require.True(t, ok)
	_, ok = turns.Block("s1")
	assert.False(t, ok)
}
