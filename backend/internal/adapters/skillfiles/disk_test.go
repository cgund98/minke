package skillfiles

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/skill"
)

func put(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

func TestParseMeta(t *testing.T) {
	for name, tc := range map[string]struct {
		content string
		want    skill.Meta
	}{
		"plain": {
			"---\nname: write-ticket\ndescription: Writes a ticket\nargument-hint: what it is about\n---\nBody\n",
			skill.Meta{Name: "write-ticket", Description: "Writes a ticket", ArgumentHint: "what it is about"},
		},
		"a hint in brackets is a YAML list": {
			"---\nname: x\ndescription: d\nargument-hint: [issue-number]\n---\n",
			skill.Meta{Name: "x", Description: "d", ArgumentHint: "[issue-number]"},
		},
		"a folded description": {
			"---\nname: x\ndescription: >-\n  Writes a ticket\n  from a note\n---\n",
			skill.Meta{Name: "x", Description: "Writes a ticket from a note"},
		},
		"hidden and model only": {
			"---\ndescription: d\nuser-invocable: false\ndisable-model-invocation: true\n---\n",
			skill.Meta{Description: "d", Hidden: true, ModelOnly: true},
		},
		"windows line ends and a byte order mark": {
			"\xef\xbb\xbf---\r\nname: x\r\ndescription: d\r\n---\r\nBody\r\n",
			skill.Meta{Name: "x", Description: "d"},
		},
		"no description": {
			"---\nname: x\n---\n", skill.Meta{Name: "x", Problems: []string{"it has no description"}},
		},
		"no frontmatter": {
			"# Just text\n", skill.Meta{Problems: []string{"it has no frontmatter, so no description"}},
		},
		"never closed": {
			"---\nname: x\ndescription: d\n", skill.Meta{Problems: []string{"its frontmatter does not end, or is longer than 8 KiB"}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, ParseMeta([]byte(tc.content)))
		})
	}
	t.Run("a mistake in the YAML is a problem, not an error", func(t *testing.T) {
		got := ParseMeta([]byte("---\nname: [unclosed\n---\n"))
		require.Len(t, got.Problems, 1)
		assert.Contains(t, got.Problems[0], "its frontmatter cannot be read")
	})
}

func TestReadMetaReadsOnlyTheBeginning(t *testing.T) {
	folder := t.TempDir()
	put(t, filepath.Join(folder, "SKILL.md"), "---\nname: big\ndescription: d\n---\n"+string(make([]byte, 5<<20)))
	meta, err := Disk{}.ReadMeta(filepath.Join(folder, "SKILL.md"))
	require.NoError(t, err)
	assert.Equal(t, "big", meta.Name)

	_, err = Disk{}.ReadMeta(folder)
	require.Error(t, err)
}

func TestRealPathFollowsLinks(t *testing.T) {
	folder := t.TempDir()
	put(t, filepath.Join(folder, "real/s/SKILL.md"), "x")
	require.NoError(t, os.Symlink(filepath.Join(folder, "real/s"), filepath.Join(folder, "link")))
	resolved, isDir, err := Disk{}.RealPath(filepath.Join(folder, "link/SKILL.md"))
	require.NoError(t, err)
	want, err := filepath.EvalSymlinks(filepath.Join(folder, "real/s/SKILL.md"))
	require.NoError(t, err)
	assert.Equal(t, want, resolved)
	assert.False(t, isDir)

	_, isDir, err = Disk{}.RealPath(filepath.Join(folder, "link"))
	require.NoError(t, err)
	assert.True(t, isDir)

	_, _, err = Disk{}.RealPath(filepath.Join(folder, "nothing"))
	assert.ErrorIs(t, err, os.ErrNotExist)
}

func TestChildrenAreTheFoldersWithASkill(t *testing.T) {
	folder := t.TempDir()
	put(t, filepath.Join(folder, "b/SKILL.md"), "x")
	put(t, filepath.Join(folder, "a/SKILL.md"), "x")
	put(t, filepath.Join(folder, "no-skill/README.md"), "x")
	put(t, filepath.Join(folder, "file.md"), "x")
	put(t, filepath.Join(t.TempDir(), "elsewhere/SKILL.md"), "x")
	names, err := Disk{}.Children(folder)
	require.NoError(t, err)
	assert.Equal(t, []string{"a", "b"}, names)

	none, err := Disk{}.Children(filepath.Join(folder, "missing"))
	require.NoError(t, err)
	assert.Empty(t, none)
}

func TestCountFilesStopsAtTheLimit(t *testing.T) {
	folder := t.TempDir()
	for i := range 12 {
		put(t, filepath.Join(folder, "sub", string(rune('a'+i))), "x")
	}
	put(t, filepath.Join(folder, "SKILL.md"), "x")
	n, more := Disk{}.CountFiles(folder, 100)
	assert.Equal(t, 13, n)
	assert.False(t, more)
	n, more = Disk{}.CountFiles(folder, 5)
	assert.Equal(t, 5, n)
	assert.True(t, more)
}

func TestASkillNameWithSpacesIsTheFoldersName(t *testing.T) {
	meta := ParseMeta([]byte("---\nname: Write like a human\ndescription: Plain\n---\n"))
	assert.Empty(t, meta.Name, "Claude Code lists it by the name of its folder")
	assert.Contains(t, meta.Problems, "its name has spaces, so Claude calls it by the name of its folder")
	for _, name := range []string{"My.Skill", "Upper", "ünï", "a:b"} {
		assert.Equal(t, name, ParseMeta([]byte("---\nname: "+name+"\ndescription: d\n---\n")).Name, "Claude Code keeps it")
	}
}

func TestMarkdownListsOnlyAgentFiles(t *testing.T) {
	folder := t.TempDir()
	for name, content := range map[string]string{"b.md": "x", "a.md": "x", "SKILL.md": "x", "notes.txt": "x"} {
		require.NoError(t, os.WriteFile(filepath.Join(folder, name), []byte(content), 0o600))
	}
	require.NoError(t, os.Mkdir(filepath.Join(folder, "dir.md"), 0o700))
	require.NoError(t, os.Symlink(filepath.Join(folder, "a.md"), filepath.Join(folder, "link.md")))
	require.NoError(t, os.Symlink(filepath.Join(folder, "gone.md"), filepath.Join(folder, "dangling.md")))

	got, err := Disk{}.Markdown(folder)

	require.NoError(t, err)
	assert.Equal(t, []string{"a.md", "b.md", "link.md"}, got, "sorted; no folder, no SKILL.md, no broken link")
	none, err := Disk{}.Markdown(filepath.Join(folder, "missing"))
	require.NoError(t, err)
	assert.Empty(t, none)
}
