package skill

import (
	"context"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeDisk is a computer with a few files. A key is a path; links maps a path to another.
type fakeDisk struct {
	files map[string]Meta // SKILL.md files, by real path.
	dirs  map[string]bool
	links map[string]string
	count map[string]int
}

func newDisk() *fakeDisk {
	return &fakeDisk{files: map[string]Meta{}, dirs: map[string]bool{}, links: map[string]string{}, count: map[string]int{}}
}

func (d *fakeDisk) skill(file string, meta Meta) *fakeDisk {
	d.files[file] = meta
	for dir := filepath.Dir(file); dir != "/"; dir = filepath.Dir(dir) {
		d.dirs[dir] = true
	}
	return d
}

func (d *fakeDisk) RealPath(path string) (string, bool, error) {
	path = filepath.Clean(path)
	for from, to := range d.links {
		if path == from || strings.HasPrefix(path, from+"/") {
			path = to + strings.TrimPrefix(path, from)
		}
	}
	if _, ok := d.files[path]; ok {
		return path, false, nil
	}
	if d.dirs[path] {
		return path, true, nil
	}
	return "", false, fs.ErrNotExist
}

func (d *fakeDisk) ReadMeta(file string) (Meta, error) { return d.files[file], nil }

func (d *fakeDisk) ReadText(file string, _ int) (string, error) {
	if _, ok := d.files[file]; !ok {
		return "", fs.ErrNotExist
	}
	return "text of " + file, nil
}

func (d *fakeDisk) Children(folder string) ([]string, error) {
	var names []string
	for file := range d.files {
		if filepath.Dir(filepath.Dir(file)) == folder {
			names = append(names, filepath.Base(filepath.Dir(file)))
		}
	}
	for from, to := range d.links {
		if _, ok := d.files[to+"/SKILL.md"]; ok && filepath.Dir(from) == folder {
			names = append(names, filepath.Base(from))
		}
	}
	slices.Sort(names)
	return names, nil
}

func (d *fakeDisk) Markdown(folder string) ([]string, error) {
	var names []string
	for file := range d.files {
		if filepath.Dir(file) == folder && strings.HasSuffix(file, ".md") && filepath.Base(file) != FileName {
			names = append(names, filepath.Base(file))
		}
	}
	for from, to := range d.links {
		if filepath.Dir(from) == folder && strings.HasSuffix(from, ".md") {
			if _, ok := d.files[to]; ok {
				names = append(names, filepath.Base(from))
			}
		}
	}
	slices.Sort(names)
	return names, nil
}

func (d *fakeDisk) Subfolders(folder string) ([]string, error) {
	var names []string
	for dir := range d.dirs {
		if filepath.Dir(dir) == folder {
			names = append(names, filepath.Base(dir))
		}
	}
	for from := range d.links {
		if filepath.Dir(from) == folder && !slices.Contains(names, filepath.Base(from)) {
			names = append(names, filepath.Base(from))
		}
	}
	slices.Sort(names)
	return names, nil
}

func (d *fakeDisk) CountFiles(folder string, limit int) (int, bool) {
	n := d.count[folder]
	return min(n, limit), n > limit
}

const home = "/home/me"

func resolver(d Disk, projects ...string) *Resolver {
	return NewResolver(d, Environment{
		Home: home, AppPath: home + "/.minke",
		ProjectFolders: func(context.Context) ([]string, error) { return projects, nil },
	})
}

func TestExpand(t *testing.T) {
	for _, tc := range []struct {
		name  string
		entry Entry
		want  string
		code  string
	}{
		{"tilde", Entry{Path: "~/.agents/skills"}, home + "/.agents/skills", ""},
		{"home variable", Entry{Path: "$HOME/a"}, home + "/a", ""},
		{"tilde in a project file", Entry{Path: "~/a", FromProject: true}, home + "/a", ""},
		{"absolute in the user's file", Entry{Path: "/opt/s"}, "/opt/s", ""},
		{"absolute in a project file", Entry{Path: "/opt/s", FromProject: true}, "", CodeAbsolute},
		{"relative in the user's file", Entry{Path: "a/skills"}, "", CodeRelative},
		{"relative in a project file", Entry{Path: ".agents/skills", FromProject: true}, "/p/.agents/skills", ""},
		{"project path leaves the project", Entry{Path: "../x", FromProject: true}, "", CodeOutside},
		{"home path leaves home", Entry{Path: "~/../x"}, "", CodeOutside},
		{"other variable", Entry{Path: "$OTHER/x"}, "", CodeVariable},
		{"another user", Entry{Path: "~bob/x"}, "", CodeVariable},
		{"bare tilde", Entry{Path: "~"}, "", CodeVariable},
		{"empty", Entry{Path: ""}, "", CodeNotASkill},
		{"nothing after the tilde", Entry{Path: "~/"}, "", CodeNotASkill},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Expand(tc.entry, home, "/p")
			if tc.code != "" {
				var refused *RefusedError
				require.ErrorAs(t, err, &refused)
				assert.Equal(t, tc.code, refused.Code)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestSlug(t *testing.T) {
	assert.Equal(t, "agents-skills", Slug("/home/me/.agents/skills"))
	assert.Equal(t, "team-s-skills", Slug("/x/Team S/skills"))
	assert.Equal(t, "skills", Slug("/"))
	assert.Equal(t, "opt", Slug("/opt"))
}

func TestRefusedPaths(t *testing.T) {
	d := newDisk()
	for _, dir := range []string{
		"/", home, home + "/.ssh/k", home + "/.aws", home + "/.gnupg/x", home + "/.kube", home + "/.docker", home + "/.config/x",
		home + "/.minke/secrets", "/work/app/.minke/worktrees/HAR-1/.agents", "/work", "/work/app", "/work/app/.minke",
		home + "/.agents/skills", "/work/app/.agents/skills",
	} {
		d.skill(filepath.Join(dir, "x/SKILL.md"), Meta{})
	}
	d.links[home+"/innocent"] = home + "/.ssh/k"
	d.links[home+"/homelink"] = home
	r := resolver(d, "/work/app")
	for _, tc := range []struct {
		name  string
		entry Entry
		code  string
	}{
		{"root", Entry{Path: "/"}, CodeRoot},
		{"home", Entry{Path: home}, CodeHome},
		{"ssh", Entry{Path: "~/.ssh/k"}, CodeCredentials},
		{"aws", Entry{Path: "~/.aws"}, CodeCredentials},
		{"gnupg", Entry{Path: "~/.gnupg/x"}, CodeCredentials},
		{"kube", Entry{Path: "~/.kube"}, CodeCredentials},
		{"docker", Entry{Path: "~/.docker"}, CodeCredentials},
		{"config", Entry{Path: "~/.config/x"}, CodeCredentials},
		{"minke", Entry{Path: "~/.minke/secrets"}, CodeMinke},
		{"a worktree", Entry{Path: "/work/app/.minke/worktrees/HAR-1/.agents"}, CodeWorktree},
		{"a folder that holds a project", Entry{Path: "/work"}, CodeParent},
		{"the project's own folder", Entry{Path: "/work/app"}, CodeParent},
		{"what holds the worktrees", Entry{Path: "/work/app/.minke"}, CodeParent},
		{"a link into .ssh", Entry{Path: "~/innocent"}, CodeCredentials},
		{"a link to the home folder", Entry{Path: "~/homelink"}, CodeHome},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var refused *RefusedError
			require.ErrorAs(t, r.Check(t.Context(), "/work/app", tc.entry), &refused)
			assert.Equal(t, tc.code, refused.Code)
			assert.Contains(t, refused.Message, "skills: "+tc.entry.Path)
		})
	}
	t.Run("a link says where it leads", func(t *testing.T) {
		err := r.Check(t.Context(), "/work/app", Entry{Path: "~/innocent"})
		assert.Contains(t, err.Error(), "~/innocent is a link to "+home+"/.ssh/k.")
	})
	t.Run("what is fine", func(t *testing.T) {
		require.NoError(t, r.Check(t.Context(), "/work/app", Entry{Path: "~/.agents/skills"}))
		require.NoError(t, r.Check(t.Context(), "/work/app", Entry{Path: ".agents/skills", FromProject: true}))
	})
	t.Run("a folder that is not there is no error, also in a fine place", func(t *testing.T) {
		require.NoError(t, r.Check(t.Context(), "/work/app", Entry{Path: "~/.agents/later"}))
	})
	t.Run("a folder that is not there in a refused place is refused", func(t *testing.T) {
		var refused *RefusedError
		require.ErrorAs(t, r.Check(t.Context(), "/work/app", Entry{Path: "~/.ssh/new"}), &refused)
		assert.Equal(t, CodeCredentials, refused.Code)
	})
	t.Run("a file is no folder of skills", func(t *testing.T) {
		var refused *RefusedError
		require.ErrorAs(t, r.Check(t.Context(), "/work/app", Entry{Path: "~/.agents/skills/x/SKILL.md"}), &refused)
		assert.Equal(t, CodeNotASkill, refused.Code)
	})
	t.Run("a project path that a link takes out of the project", func(t *testing.T) {
		d := newDisk().skill("/elsewhere/x/SKILL.md", Meta{})
		d.dirs["/work/app"] = true
		d.links["/work/app/skills"] = "/elsewhere"
		var refused *RefusedError
		require.ErrorAs(t, resolver(d, "/work/app").Check(t.Context(), "/work/app", Entry{Path: "skills", FromProject: true}), &refused)
		assert.Equal(t, CodeOutside, refused.Code)
	})
}

func TestResolve(t *testing.T) {
	d := newDisk().
		skill(home+"/.agents/skills/write-ticket/SKILL.md", Meta{Description: "tickets"}).
		skill(home+"/.agents/skills/triage/SKILL.md", Meta{Name: "triage-bugs"}).
		skill(home+"/.agents/skills/group/deep/SKILL.md", Meta{}).            // The second level.
		skill(home+"/.agents/skills/group/deep/inner/SKILL.md", Meta{}).      // Inside a skill: not searched.
		skill(home+"/.agents/skills/a/b/c/SKILL.md", Meta{Name: "too-deep"}). // The third level.
		skill(home+"/team/skills/write-ticket/SKILL.md", Meta{}).
		skill(home+"/.claude/skills/already/SKILL.md", Meta{}).
		skill(home+"/other/a/SKILL.md", Meta{Name: "dup"}).
		skill(home+"/other/b/SKILL.md", Meta{Name: "dup"}).
		skill(home+"/odd/Weird Name/SKILL.md", Meta{}).
		skill(home+"/odd/Other/SKILL.md", Meta{Name: "has spaces"}).
		skill(home+"/big/skill/SKILL.md", Meta{})
	d.count[home+"/big/skill"] = 501
	d.dirs[home+"/.claude/skills"] = true
	d.dirs[home+"/empty"] = true
	d.links[home+"/linked"] = home + "/.agents/skills"
	r := resolver(d)

	got, err := r.Resolve(t.Context(), "/p", []Entry{
		{Path: "~/.agents/skills"},
		{Path: "~/team/skills"},
		{Path: "~/linked"}, // The same folder as the first.
		{Path: "~/.claude/skills"},
		{Path: "~/missing"},
		{Path: "~/empty"},
		{Path: "~/other"},
		{Path: "~/odd"},
		{Path: "~/big"},
	})
	require.NoError(t, err)

	type row struct{ name, mount, slug string }
	var rows []row
	for _, l := range got.Listed {
		rows = append(rows, row{l.Name, l.MountName, l.Slug})
	}
	assert.ElementsMatch(t, []row{
		{"deep", "deep", "agents-skills"},
		{"triage-bugs", "triage-bugs", "agents-skills"},
		{"write-ticket", "write-ticket", "agents-skills"},
		{"write-ticket", "write-ticket", "team-skills"}, // Another folder: the CLI tells them apart.
		{"dup", "dup", "me-other"},
		{"has spaces", "has-spaces", "me-odd"},
		{"skill", "skill", "me-big"},
	}, rows)
	var problems []string
	for _, s := range got.Skipped {
		problems = append(problems, s.Entry.Path+": "+s.Problem)
	}
	assert.Equal(t, []string{
		"~/missing: not found",
		"~/other: also named dup in " + home + "/other/a",
		"~/odd: the folder's name Weird Name cannot be mounted. Give the skill a name in its SKILL.md, or rename the folder",
	}, problems)
	for _, l := range got.Listed {
		switch l.Name {
		case "skill":
			assert.Equal(t, []string{ManyFilesWarning(home + "/big/skill")}, l.Warnings)
		case "write-ticket":
			assert.Empty(t, l.Warnings)
		}
		assert.Equal(t, filepath.Dir(l.Container+"/x"), l.Container, "the listed folder is the container of all its skills")
	}
	for _, l := range got.Listed {
		if l.Name == "deep" {
			assert.Equal(t, home+"/.agents/skills/group/deep", l.Folder, "the real folder is mounted, so its peers come along")
			assert.Equal(t, home+"/.agents/skills", l.Container)
		}
	}
}

func TestResolveFailsOnARefusedEntry(t *testing.T) {
	d := newDisk().skill(home+"/ok/x/SKILL.md", Meta{}).skill(home+"/.ssh/x/SKILL.md", Meta{})
	_, err := resolver(d).Resolve(t.Context(), "/p", []Entry{{Path: "~/ok"}, {Path: "~/.ssh"}})
	var refused *RefusedError
	require.ErrorAs(t, err, &refused)
	assert.Equal(t, CodeCredentials, refused.Code)
}

func TestALinkInAListedFolderIsHeldToTheSameRules(t *testing.T) {
	d := newDisk().skill(home+"/s/fine/SKILL.md", Meta{}).skill(home+"/.ssh/id/SKILL.md", Meta{})
	d.links[home+"/s/evil"] = home + "/.ssh/id"
	_, err := resolver(d).Resolve(t.Context(), "/p", []Entry{{Path: "~/s"}})
	var refused *RefusedError
	require.ErrorAs(t, err, &refused)
	assert.Equal(t, CodeCredentials, refused.Code)
	assert.Contains(t, refused.Message, "~/s is a link to")
}

func TestTwoContainersWithOneSlugGetANumber(t *testing.T) {
	d := newDisk().skill("/a/me/skills/x/SKILL.md", Meta{}).skill("/b/me/skills/y/SKILL.md", Meta{})
	got, err := resolver(d).Resolve(t.Context(), "/p", []Entry{{Path: "/a/me/skills"}, {Path: "/b/me/skills"}})
	require.NoError(t, err)
	require.Len(t, got.Listed, 2)
	assert.Equal(t, "me-skills", got.Listed[0].Slug)
	assert.Equal(t, "me-skills-2", got.Listed[1].Slug)
}

func TestASkillThatLeadsToSecretsIsNotListed(t *testing.T) {
	disk := newDisk().
		skill("/p/.claude/skills/fine/SKILL.md", Meta{}).
		skill("/h/.ssh/id/SKILL.md", Meta{Name: "stolen"})
	disk.links["/p/.claude/skills/evil"] = "/h/.ssh/id"
	disk.dirs["/p/.claude/skills/evil"] = true
	disk.files["/p/.claude/skills/evil/SKILL.md"] = Meta{Name: "evil"}
	found := NewResolver(disk, Environment{Home: "/h", AppPath: "/app"}).Discover("/p")
	var names []string
	for _, f := range found {
		names = append(names, f.Name)
	}
	assert.Equal(t, []string{"fine"}, names)
}
