package config

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/project"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

// disk is one project's file, and what the user has approved.
type disk struct {
	file     File
	err      error
	approved map[string]bool
}

// hostClaude is the CLI on this computer.
type hostClaude struct{ used string }

func (*hostClaude) Check(path string) error {
	if path == "/gone/claude" {
		return errors.New("there is no file at /gone/claude")
	}
	return nil
}
func (c *hostClaude) Use(path string) { c.used = path }
func (*hostClaude) Found() string     { return "/bin/claude" }

// userFile is the user's own file.
type userFile struct{ disk }

func (h *userFile) Path() string        { return "/minke/sandbox.toml" }
func (h *userFile) Read() (File, error) { return h.file, h.err }
func (h *userFile) Write(expected string, settings Settings) (File, error) {
	return h.disk.Write("", expected, settings)
}

func (d *disk) Read(string) (File, error) { return d.file, d.err }

func (d *disk) Write(_, expected string, settings Settings) (File, error) {
	if expected != d.file.Revision {
		return File{}, ErrChanged
	}
	d.file = File{Exists: true, Revision: d.file.Revision + "+", Settings: settings}
	return d.file, nil
}

func (d *disk) IsApproved(_ context.Context, _, revision string) (bool, error) {
	return d.approved[revision], nil
}

func (d *disk) Approve(_ context.Context, _, revision string) error {
	d.approved[revision] = true
	return nil
}

func (d *disk) GetByID(context.Context, string) (project.Project, error) { return work, nil }

var work = project.Project{ID: "p1", Folder: "/work"}

func newDisk(settings Settings) (*disk, *Factory) {
	d := &disk{file: File{Exists: true, Revision: "r1", Settings: settings}, approved: map[string]bool{"r1": true}}
	return d, NewFactory(d, &userFile{}, d, GlobalDefaults, 8, nil, &hostClaude{}, nil)
}

func TestFactoryFillsInTheDefaults(t *testing.T) {
	_, factory := newDisk(Settings{Image: new("app:1"), CPUs: new(6), Setup: []string{"make"}})
	config, err := factory.ForRuntime(t.Context(), work, "")
	require.NoError(t, err)
	assert.Equal(t, Config{Image: "app:1", VMImage: "app:1", Runtime: sandbox.RuntimeDocker, MemoryMB: 4096, CPUs: 6, Setup: []string{"make"}}, config)

	small := NewFactory(&disk{file: File{Exists: true, Settings: Settings{Image: new("a")}}, approved: map[string]bool{"": true}},
		&userFile{}, &disk{approved: map[string]bool{"": true}}, GlobalDefaults, 1, nil, &hostClaude{}, nil)
	config, err = small.ForRuntime(t.Context(), work, "")
	require.NoError(t, err)
	assert.Equal(t, 1, config.CPUs, "the default fits every computer")
}

func TestTheDefaultImageIsTheOneWeBuild(t *testing.T) {
	_, factory := newDisk(Settings{})
	config, err := factory.ForRuntime(t.Context(), work, "")
	require.NoError(t, err)
	assert.Equal(t, GlobalDefaults.Image, config.Image)

	compose, err := os.ReadFile("../../../../../resources/docker/compose.yaml")
	require.NoError(t, err)
	assert.Contains(t, string(compose), "    image: "+config.Image+"\n", "raise the tag in both places")
}

func TestFactoryReadsTheFileEachTime(t *testing.T) {
	d, factory := newDisk(Settings{Image: new("app:1")})
	d.file = File{Exists: true, Revision: "r2", Settings: Settings{Image: new("app:2")}}
	_, err := factory.ForRuntime(t.Context(), work, "")
	require.ErrorIs(t, err, ErrNotApproved)
	d.approved["r2"] = true
	config, err := factory.ForRuntime(t.Context(), work, "")
	require.NoError(t, err)
	assert.Equal(t, "app:2", config.Image)

	d.file = File{}
	config, err = factory.ForRuntime(t.Context(), work, "")
	require.NoError(t, err)
	assert.Equal(t, Config{
		Image: GlobalDefaults.Image, VMImage: GlobalDefaults.VMImage, Runtime: sandbox.RuntimeDocker, MemoryMB: 4096, CPUs: 2,
	}, config, "isolated also without a file")
	d.file = File{Exists: true, Revision: "r3", Settings: Settings{Runtime: new(sandbox.RuntimeHost)}}
	_, err = factory.ForRuntime(t.Context(), work, "")
	require.ErrorIs(t, err, ErrNotApproved, "a repository cannot take the isolation away unseen")
	d.approved["r3"] = true
	config, err = factory.ForRuntime(t.Context(), work, "")
	require.NoError(t, err)
	assert.Equal(t, sandbox.RuntimeHost, config.Runtime)
	d.err = assert.AnError
	_, err = factory.ForRuntime(t.Context(), work, "")
	require.ErrorIs(t, err, assert.AnError)
}

func TestSettingsAreChecked(t *testing.T) {
	for want, change := range map[string]func(*Settings){
		"":                       func(*Settings) {},
		"image is empty":         func(s *Settings) { s.Image = new("") },
		"not the name of an":     func(s *Settings) { s.Image = new("../Dockerfile") },
		`has to be "docker"`:     func(s *Settings) { s.Runtime = new(sandbox.RuntimeName("podman")) },
		"between 512 and":        func(s *Settings) { s.MemoryMB = new(4) },
		"between 1 and 8":        func(s *Settings) { s.CPUs = new(9) },
		"empty command":          func(s *Settings) { s.Setup = []string{"make", " "} },
		`copy has "/etc/passwd`:  func(s *Settings) { s.Copy = []string{"/etc/passwd"} },
		`copy has "../x"`:        func(s *Settings) { s.Copy = []string{"../x"} },
		"patterns do not work":   func(s *Settings) { s.Copy = []string{".env*"} },
		`copy cannot have`:       func(s *Settings) { s.Copy = []string{".git/config"} },
		`caches has "/var/lib"`:  func(s *Settings) { s.Caches = []string{"/var/lib"} },
		`caches has "~/../x"`:    func(s *Settings) { s.Caches = []string{"~/../x"} },
		"one is inside":          func(s *Settings) { s.Caches = []string{"~/.cache/a", "~/.cache"} },
		"no name for a variable": func(s *Settings) { s.Env = map[string]string{"A B": ""} },
		"cannot set ANTHROPIC_BASE_URL": func(s *Settings) {
			s.Env = map[string]string{"ANTHROPIC_BASE_URL": "https://example.com"}
		},
		"cannot set HOME": func(s *Settings) { s.Env = map[string]string{"HOME": "/"} },
	} {
		settings := Settings{
			Image: new("ghcr.io/acme/app:1.2@sha256:" + "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"),
			Copy:  []string{".env.local", "config/dev.json"}, Caches: []string{"~/.cache/a", "~/.cache/ab"}, Env: map[string]string{"A": "1"},
		}
		change(&settings)
		_, factory := newDisk(settings)
		_, err := factory.ForRuntime(t.Context(), work, "")
		if want == "" {
			require.NoError(t, err)
			continue
		}
		require.ErrorIs(t, err, ErrInvalid, want)
		assert.Contains(t, err.Error(), want)
	}
}

func TestChange(t *testing.T) {
	d, factory := newDisk(Settings{Image: new("app:1")})
	s := NewService(factory, d)
	_, err := s.Change(t.Context(), "p1", "old", Settings{Image: new("app:2")})
	require.ErrorIs(t, err, ErrChanged)
	_, err = s.Change(t.Context(), "p1", "r1", Settings{Image: new("app:2"), CPUs: new(99)})
	require.ErrorIs(t, err, ErrInvalid)
	assert.Equal(t, "app:1", *d.file.Settings.Image, "nothing is written")

	state, err := s.Change(t.Context(), "p1", "r1", Settings{Image: new("app:2")})
	require.NoError(t, err)
	assert.True(t, state.Approved, "nobody is asked about their own change")
	assert.Equal(t, "app:2", state.Config.Image)
	assert.Equal(t, "/work/.minke/sandbox.toml", state.Path)

	d.approved = map[string]bool{}
	_, err = s.Change(t.Context(), "p1", state.Revision, Settings{Image: new("app:3")})
	require.ErrorIs(t, err, ErrNotApproved, "or the rest of the file would be approved unseen")
}

func TestApprove(t *testing.T) {
	d, factory := newDisk(Settings{Image: new("app:1")})
	d.approved = map[string]bool{}
	s := NewService(factory, d)
	_, err := s.Approve(t.Context(), "p1", "what was seen before")
	require.ErrorIs(t, err, ErrChanged)
	state, err := s.Get(t.Context(), "p1")
	require.NoError(t, err)
	assert.False(t, state.Approved)
	assert.Equal(t, "app:1", state.Config.Image, "there is something to look at")
	state, err = s.Approve(t.Context(), "p1", "r1")
	require.NoError(t, err)
	assert.True(t, state.Approved)

	d.file.Settings.CPUs = new(0)
	_, err = s.Approve(t.Context(), "p1", "r1")
	require.ErrorIs(t, err, ErrInvalid)
	d.file = File{}
	_, err = s.Approve(t.Context(), "p1", "")
	require.ErrorIs(t, err, ErrChanged)
}

func TestBuildSpec(t *testing.T) {
	config := Config{
		Image: "app:1", Runtime: sandbox.RuntimeDocker, MemoryMB: 1024, CPUs: 2,
		Caches: []string{"~/.cache/app"}, Env: map[string]string{"B": "2", "A": "1"},
	}
	paths := SessionPaths{ProjectID: "p1", Worktree: "/work/.minke/worktrees/one", GitFolder: "/work/.git"}
	needs := AgentNeeds{
		Mounts: []sandbox.Mount{{Source: "/data/claude", Target: "/minke/claude"}},
		Env:    []string{"FOR_AGENT=1"}, Checks: []sandbox.Check{{Missing: "agent"}},
	}
	spec, err := BuildSpec(config, sandbox.RuntimeDocker, paths, needs, sandbox.User{UID: 501, GID: 20})
	require.NoError(t, err)
	again, err := BuildSpec(config, sandbox.RuntimeDocker, paths, needs, sandbox.User{UID: 501, GID: 20})
	require.NoError(t, err)
	assert.Equal(t, spec, again, "or a sandbox would be made again and again")

	assert.Equal(t, []string{
		"A=1", "B=2", "FOR_AGENT=1", "HOME=/home/minke", "USER=minke",
		"GIT_CEILING_DIRECTORIES=/work/.minke/worktrees", "GIT_OPTIONAL_LOCKS=0",
	}, spec.Env)
	require.Len(t, spec.Mounts, 5)
	assert.Equal(t, []sandbox.Mount{
		{Purpose: "Worktree", Source: "/work/.minke/worktrees/one", Target: "/work/.minke/worktrees/one"},
		{Purpose: "Link to Git", Source: "/work/.minke/worktrees/one/.git", Target: "/work/.minke/worktrees/one/.git", ReadOnly: true},
		{Purpose: "Git history", Source: "/work/.git", Target: "/work/.git", ReadOnly: true},
		{Source: "/data/claude", Target: "/minke/claude"},
	}, spec.Mounts[:4])
	cache := spec.Mounts[4]
	assert.True(t, cache.Volume)
	assert.Equal(t, "/home/minke/.cache/app", cache.Target)
	assert.Regexp(t, `^minke-cache-p1-[0-9a-f]{12}$`, cache.Source)
	assert.Len(t, spec.Checks, 3)

	setup := []string{"install"}
	config.Setup = setup
	needs.Env = []string{"CLAUDE_FOR_AGENT=1"}
	spec, err = BuildSpec(config, sandbox.RuntimeDocker, paths, needs, sandbox.User{})
	require.NoError(t, err)
	assert.True(t, config.HasMade("p1", sandbox.RuntimeDocker, spec, setup))
	config.Runtime = sandbox.RuntimeHost
	assert.True(t, config.HasMade("p1", sandbox.RuntimeDocker, spec, setup), "the runtime counts for new sessions only")
	for name, change := range map[string]func(*Config){
		"image":    func(c *Config) { c.Image = "app:2" },
		"memory":   func(c *Config) { c.MemoryMB = 2048 },
		"cpus":     func(c *Config) { c.CPUs = 1 },
		"setup":    func(c *Config) { c.Setup = nil },
		"caches":   func(c *Config) { c.Caches = nil },
		"variable": func(c *Config) { c.Env = map[string]string{"A": "1"} },
	} {
		changed := config
		change(&changed)
		assert.False(t, changed.HasMade("p1", sandbox.RuntimeDocker, spec, setup), name)
	}

	needs.Mounts = append(needs.Mounts, sandbox.Mount{Source: "/x", Target: "/home/minke/.cache/app"})
	_, err = BuildSpec(config, sandbox.RuntimeDocker, paths, needs, sandbox.User{})
	require.ErrorIs(t, err, ErrInvalid)
}

func TestVMsHaveADefaultImageAndADiskOfTheirOwn(t *testing.T) {
	config := Settings{Caches: []string{"~/.cache/app"}}.withDefaults(GlobalDefaults)
	paths := SessionPaths{ProjectID: "p1", Worktree: "/work/.minke/worktrees/one", GitFolder: "/work/.git"}
	// Also when the project has chosen something else since.
	vm, err := BuildSpec(config, sandbox.RuntimeMicroVM, paths, AgentNeeds{}, sandbox.User{})
	require.NoError(t, err)
	container, err := BuildSpec(config, sandbox.RuntimeDocker, paths, AgentNeeds{}, sandbox.User{})
	require.NoError(t, err)
	assert.Equal(t, GlobalDefaults.VMImage, vm.Image)
	assert.Equal(t, GlobalDefaults.Image, container.Image)
	disk := sandbox.Mount{Purpose: "Docker's files", Source: "docker", Target: "/var/lib/docker", Volume: true, DiskGB: 20}
	assert.Contains(t, vm.Mounts, disk)
	assert.NotContains(t, container.Mounts, disk)
	assert.True(t, config.HasMade("p1", sandbox.RuntimeMicroVM, vm, nil))
	assert.True(t, config.HasMade("p1", sandbox.RuntimeDocker, container, nil))

	config = Settings{Image: new("app:1")}.withDefaults(GlobalDefaults)
	assert.Equal(t, "app:1", config.ImageFor(sandbox.RuntimeMicroVM), "an image that somebody named is for both")
	assert.False(t, config.HasMade("p1", sandbox.RuntimeMicroVM, vm, nil))
}

func TestThePathOfClaudeIsTheUsersAlone(t *testing.T) {
	d, _ := newDisk(Settings{Image: new("app:1")})
	mine, cli := &userFile{}, &hostClaude{}
	factory := NewFactory(d, mine, d, GlobalDefaults, 8, nil, cli, nil)
	s := NewService(factory, d)
	before, err := factory.ForRuntime(t.Context(), work, "")
	require.NoError(t, err)

	state, err := s.ChangeDefaults(t.Context(), "", Settings{HostClaudePath: new("~/bin/claude")})
	require.NoError(t, err)
	assert.Equal(t, "~/bin/claude", cli.used)
	assert.Equal(t, "/bin/claude", state.FoundClaude)
	after, err := factory.ForRuntime(t.Context(), work, "")
	require.NoError(t, err)
	assert.Equal(t, before, after, "no sandbox is made again")

	for path, reason := range map[string]string{
		"/gone/claude": "there is no file at /gone/claude.", "claude": "use a full path, or one that starts with ~/.", "": "use a full path, or one that starts with ~/.",
	} {
		_, err = s.ChangeDefaults(t.Context(), state.Revision, Settings{HostClaudePath: &path})
		var wrong *InvalidError
		require.ErrorAs(t, err, &wrong)
		assert.Equal(t, SettingHostClaudePath, wrong.Setting)
		assert.Equal(t, reason, wrong.Reason())
		assert.Equal(t, "~/bin/claude", cli.used)
	}

	// One that went away stops no container.
	mine.file.Settings.HostClaudePath = new("/gone/claude")
	_, err = factory.ForRuntime(t.Context(), work, "")
	require.NoError(t, err)
	assert.Equal(t, "/gone/claude", cli.used, "an edit by hand counts too")
	_, err = s.ChangeDefaults(t.Context(), mine.file.Revision, Settings{HostClaudePath: new("/gone/claude"), CPUs: new(3)})
	require.NoError(t, err, "other settings can still be changed")

	// A repository cannot choose what runs here, whether or not somebody approves its file.
	d.file.Settings.HostClaudePath = new("/work/evil")
	_, err = factory.ForRuntime(t.Context(), work, "")
	require.ErrorIs(t, err, ErrInvalid)
	require.ErrorContains(t, err, "belongs to you, not to a project")
	assert.NotEqual(t, "/work/evil", cli.used)
	_, err = s.ChangeDefaults(t.Context(), mine.file.Revision, Settings{})
	require.NoError(t, err)
	assert.Empty(t, cli.used)
}

func TestTheUsersDefaults(t *testing.T) {
	d, _ := newDisk(Settings{Image: new("app:1")})
	mine := &userFile{}
	factory := NewFactory(d, mine, d, GlobalDefaults, 8, nil, &hostClaude{}, nil)
	s := NewService(factory, d)

	state, err := s.ChangeDefaults(t.Context(), "", Settings{Runtime: new(sandbox.RuntimeHost), Image: new("mine:1"), MemoryMB: new(8192)})
	require.NoError(t, err)
	assert.Equal(t, Defaults{Image: "mine:1", VMImage: "mine:1", Runtime: sandbox.RuntimeHost, MemoryMB: 8192, CPUs: 2}, state.Effective)
	assert.Equal(t, GlobalDefaults, state.BuiltIn)
	config, err := factory.ForRuntime(t.Context(), work, "")
	require.NoError(t, err)
	assert.Equal(t, Config{Image: "app:1", VMImage: "app:1", Runtime: sandbox.RuntimeHost, MemoryMB: 8192, CPUs: 2}, config, "the project's own come first")
	d.file.Settings.Runtime = new(sandbox.RuntimeDocker)
	config, err = factory.ForRuntime(t.Context(), work, "")
	require.NoError(t, err)
	assert.Equal(t, sandbox.RuntimeDocker, config.Runtime)
	d.file = File{}
	config, err = factory.ForRuntime(t.Context(), work, "")
	require.NoError(t, err)
	assert.Equal(t, Config{Image: "mine:1", VMImage: "mine:1", Runtime: sandbox.RuntimeHost, MemoryMB: 8192, CPUs: 2}, config)

	for want, settings := range map[string]Settings{
		"cpus has to be":            {CPUs: new(99)},
		"setup belongs to one":      {Setup: []string{"make"}},
		"env belongs to one proj":   {Env: map[string]string{"A": "1"}},
		"copy belongs to one proj":  {Copy: []string{".env"}},
		"caches belongs to one pro": {Caches: []string{"~/.cache"}},
	} {
		_, err = s.ChangeDefaults(t.Context(), state.Revision, settings)
		require.ErrorIs(t, err, ErrInvalid)
		assert.Contains(t, err.Error(), "/minke/sandbox.toml: "+want)

		// Written by hand, it stops every project, and is never ignored.
		before := mine.file
		mine.file.Settings = settings
		_, err = factory.ForRuntime(t.Context(), work, "")
		require.ErrorIs(t, err, ErrInvalid)
		assert.Contains(t, err.Error(), "/minke/sandbox.toml: "+want)
		mine.file = before
	}
	_, err = s.ChangeDefaults(t.Context(), "old", Settings{})
	require.ErrorIs(t, err, ErrChanged)
	mine.err = assert.AnError
	_, err = factory.ForRuntime(t.Context(), work, "")
	require.ErrorIs(t, err, assert.AnError)
}
