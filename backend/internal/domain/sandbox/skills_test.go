package sandbox

import (
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	oneSkill = ListedSkill{Name: "write-ticket", Slug: "agents-skills", Source: "/home/me/.agents/skills/write-ticket", Target: "/minke/listed/agents-skills/.claude/skills/write-ticket"}
	twoSkill = ListedSkill{Name: "triage", Slug: "team", Source: "/home/me/team/triage", Target: "/minke/listed/team/.claude/skills/triage"}
)

func withSkills(spec Spec, skills ...ListedSkill) Spec {
	spec.Skills = skills
	for _, s := range skills {
		spec.Mounts = append(spec.Mounts, Mount{Purpose: "Skill " + s.Name, Source: s.Source, Target: s.Target, ReadOnly: true, Skill: true})
	}
	return spec
}

func TestKeepingTheSkillsOfASandboxThatExists(t *testing.T) {
	base := Spec{Dir: "/w", Mounts: []Mount{{Target: "/w"}, {Target: "/g", File: "f2"}}}
	made := withSkills(Spec{Dir: "/w", Mounts: []Mount{{Target: "/w"}, {Target: "/g", File: "f1"}}}, oneSkill)
	fresh := withSkills(base, twoSkill)

	kept := fresh.keepingSkillsOf(made)
	assert.Equal(t, []ListedSkill{oneSkill}, kept.Skills)
	assert.Equal(t, []Mount{{Target: "/w"}, {Target: "/g", File: "f2"}, {Purpose: "Skill write-ticket", Source: oneSkill.Source, Target: oneSkill.Target, ReadOnly: true, Skill: true}}, kept.Mounts)
	assert.Equal(t, fresh.withoutSkills(), kept.withoutSkills(), "nothing else is taken from the old one")
	assert.True(t, SkillsDiffer(fresh, made))
	assert.False(t, SkillsDiffer(kept, made))
	assert.True(t, SkillsDiffer(withSkills(base, oneSkill, twoSkill), withSkills(base, twoSkill, oneSkill)), "the order decides which skill keeps a name")
}

func TestAStartDoesNotMakeASandboxAgainForSkills(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld("install")
		service := w.start(t)
		w.add(t, service)
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))

		w.configure(func(w *world) { w.spec = withSkills(w.spec, oneSkill) })
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		assert.Equal(t, 1, w.ref().Generation, "the sandbox stays, and the user decides when to rebuild")
		assert.Equal(t, []string{"install"}, w.runtime.ran())

		// Another change comes along: the skills are not taken in with it either.
		w.configure(func(w *world) { w.spec.MemoryMB = 8192 })
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		second := Ref{Owner: "me", ID: w.ref().ID, Generation: 2}
		require.Equal(t, []Ref{second}, w.runtime.refs())
		assert.Equal(t, []ListedSkill{oneSkill}, w.runtime.specs[second].Skills, "a sandbox that is made again takes the skills of now")

		w.configure(func(w *world) { w.spec = withSkills(Spec{Dir: "/work", MemoryMB: 8192}, oneSkill, twoSkill) })
		require.NoError(t, service.Do(t.Context(), "s", CommandStart))
		assert.Equal(t, second, w.runtime.refs()[0])
		require.NoError(t, service.Do(t.Context(), "s", CommandRebuild))
		third := Ref{Owner: "me", ID: w.ref().ID, Generation: 3}
		assert.Equal(t, []ListedSkill{oneSkill, twoSkill}, w.runtime.specs[third].Skills, "a rebuild takes them")
		service.Close(t.Context())
	})
}
