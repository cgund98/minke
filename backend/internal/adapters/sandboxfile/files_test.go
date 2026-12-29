package sandboxfile

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sandboxconfig "github.com/cgund98/minke/backend/internal/domain/sandbox/config"
)

var files = New(slog.New(slog.DiscardHandler))

func write(t *testing.T, folder, name, content string) {
	t.Helper()
	path := filepath.Join(folder, name)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

func read(t *testing.T, folder, name string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(folder, name)) //nolint:gosec // The test's own folder.
	require.NoError(t, err)
	return string(content)
}

func TestRead(t *testing.T) {
	folder := t.TempDir()
	missing, err := files.Read(folder)
	require.NoError(t, err)
	assert.Equal(t, sandboxconfig.File{}, missing)

	write(t, folder, sandboxconfig.FilePath, `
image = "acme/app:3"
cpus = 4
setup = ["pnpm install"]
[env]
A = "b"
`)
	found, err := files.Read(folder)
	require.NoError(t, err)
	assert.True(t, found.Exists)
	assert.Len(t, found.Revision, 64)
	assert.Equal(t, sandboxconfig.Settings{
		Image: new("acme/app:3"), CPUs: new(4), Setup: []string{"pnpm install"}, Env: map[string]string{"A": "b"},
	}, found.Settings)
}

func TestReadNamesTheLineThatIsWrong(t *testing.T) {
	for content, want := range map[string]string{
		"image = \"a\"\nmemory = 4\n":        `line 2: there is no setting "memory".`,
		"\n\ncpus = \"two\"\n":               "line 3: ",
		"image = \"a\"\nsetup = [\"x\"\n":    "line ",
		"image = \"a\"\n[env]\nA = 1\n":      "line 3: ",
		"[microvm]\ncpus = 8\n":              `there is no setting "microvm`,
		"image = \"a\"\nimage = \"b\"\n":     "",
		"image = \"a\"\ncpus = 1.5\n":        "line 2: ",
		"image = \"a\"\nmount = \"/\"\n":     `line 2: there is no setting "mount".`,
		"image = \"a\"\nsetup = \"install\"": "line 2: ",
	} {
		folder := t.TempDir()
		write(t, folder, sandboxconfig.FilePath, content)
		found, err := files.Read(folder)
		require.ErrorIs(t, err, sandboxconfig.ErrInvalid, content)
		assert.Contains(t, err.Error(), want, content)
		assert.NotEmpty(t, found.Revision)
	}
}

func TestReadDoesNotFollowALinkOutOfTheProject(t *testing.T) {
	folder, outside := t.TempDir(), t.TempDir()
	write(t, outside, "secret", `image = "a"`)
	require.NoError(t, os.Mkdir(filepath.Join(folder, ".minke"), 0o700))
	require.NoError(t, os.Symlink(filepath.Join(outside, "secret"), filepath.Join(folder, sandboxconfig.FilePath)))
	_, err := files.Read(folder)
	require.Error(t, err)
}

func TestWriteKeepsWhatPeopleHaveWritten(t *testing.T) {
	const original = `# How we run this.
image = "acme/app:3" # pinned

setup = [
  "pnpm install", # slow
  "make [all]",
]
cpus = 2

# Not for secrets.
[env]
# The test database.
URL = "postgres://app@db"
OLD = "x"
`
	folder := t.TempDir()
	write(t, folder, sandboxconfig.FilePath, original)
	before, err := files.Read(folder)
	require.NoError(t, err)

	same, err := files.Write(folder, before.Revision, before.Settings)
	require.NoError(t, err)
	assert.Equal(t, before, same)
	assert.Equal(t, original, read(t, folder, sandboxconfig.FilePath))

	next := before.Settings
	next.CPUs, next.MemoryMB, next.Caches = nil, new(8192), []string{"~/.cache/pnpm"}
	next.ImageArchive = new("images/agent.tar")
	next.Env = map[string]string{"URL": "postgres://app@db", "NEW": `with "quotes" and \`}
	after, err := files.Write(folder, before.Revision, next)
	require.NoError(t, err)
	assert.Equal(t, next, after.Settings)
	assert.Equal(t, `# How we run this.
image = "acme/app:3" # pinned

setup = [
  "pnpm install", # slow
  "make [all]",
]
image_archive = 'images/agent.tar'
memory_mb = 8192
caches = ['~/.cache/pnpm']

# Not for secrets.
[env]
# The test database.
URL = "postgres://app@db"
NEW = 'with "quotes" and \'
`, read(t, folder, sandboxconfig.FilePath))

	_, err = files.Write(folder, before.Revision, before.Settings)
	require.ErrorIs(t, err, sandboxconfig.ErrChanged, "somebody else was faster")
	left, err := os.ReadDir(filepath.Join(folder, ".minke"))
	require.NoError(t, err)
	assert.Len(t, left, 1, "no other file is left")
}

func TestWriteHandlesEveryForm(t *testing.T) {
	want := sandboxconfig.Settings{
		Image: new("b:1"), Setup: []string{"it's", "two\nlines"}, Env: map[string]string{"A": "1", "C": "3"},
	}
	for name, content := range map[string]string{
		"no file":        "",
		"inline":         `image = "a"` + "\n" + `env = { A = "1", B = "2" }`,
		"dotted":         "env.A = \"1\"\nenv.B = \"2\"\nimage = \"a\"\n",
		"quoted keys":    "\"image\" = \"a\"\n[ \"env\" ]\n\"B\" = \"2\"\n",
		"only a table":   "# hello\n[env]\nB = \"2\"\n",
		"long strings":   "setup = [\"\"\"\n[env]\nimage = 'no'\n\"\"\"]\nimage = 'a'\n",
		"no line at end": `image = "a"`,
		"carriage":       "image = \"a\"\r\ncpus = 1\r\n",
	} {
		t.Run(name, func(t *testing.T) {
			folder := t.TempDir()
			if content != "" {
				write(t, folder, sandboxconfig.FilePath, content)
			}
			before, err := files.Read(folder)
			require.NoError(t, err)
			after, err := files.Write(folder, before.Revision, want)
			require.NoError(t, err)
			assert.Equal(t, want, after.Settings)
			again, err := files.Read(folder)
			require.NoError(t, err)
			assert.Equal(t, after, again)
		})
	}
}

func TestCopyMissing(t *testing.T) {
	project, worktree, outside := t.TempDir(), t.TempDir(), t.TempDir()
	write(t, project, ".env.local", "KEY=1")
	write(t, project, "config/dev.json", "{}")
	write(t, project, "kept", "the project's")
	write(t, worktree, "kept", "the agent's")
	require.NoError(t, files.CopyMissing(project, worktree, []string{".env.local", "config/dev.json", "kept", "absent"}))
	assert.Equal(t, "KEY=1", read(t, worktree, ".env.local"))
	assert.Equal(t, "{}", read(t, worktree, "config/dev.json"))
	assert.Equal(t, "the agent's", read(t, worktree, "kept"))

	// Neither side may lead elsewhere.
	write(t, outside, "secret", "s")
	require.NoError(t, os.Symlink(filepath.Join(outside, "secret"), filepath.Join(project, "link")))
	require.Error(t, files.CopyMissing(project, worktree, []string{"link"}))
	write(t, project, "out/file", "x")
	require.NoError(t, os.Symlink(outside, filepath.Join(worktree, "out")))
	require.Error(t, files.CopyMissing(project, worktree, []string{"out/file"}))
	assert.NoFileExists(t, filepath.Join(outside, "file"))
	write(t, project, "folder/file", "x")
	require.Error(t, files.CopyMissing(project, worktree, []string{"folder"}))
}

func TestDefaults(t *testing.T) {
	folder := t.TempDir()
	defaults := NewDefaults(filepath.Join(folder, "minke/sandbox.toml"))
	found, err := defaults.Read()
	require.NoError(t, err)
	assert.Equal(t, sandboxconfig.File{}, found)
	made, err := defaults.Write("", sandboxconfig.Settings{CPUs: new(4)})
	require.NoError(t, err)
	assert.Equal(t, "cpus = 4\n", read(t, folder, "minke/sandbox.toml"))
	_, err = defaults.Write("", sandboxconfig.Settings{})
	require.ErrorIs(t, err, sandboxconfig.ErrChanged)
	_, err = defaults.Write(made.Revision, sandboxconfig.Settings{CPUs: new(2)})
	require.NoError(t, err)

	// Some people keep their settings in a repository, and link to them.
	write(t, folder, "dotfiles/minke.toml", "# Mine\ncpus = 1\n")
	link := filepath.Join(folder, "linked.toml")
	require.NoError(t, os.Symlink(filepath.Join(folder, "dotfiles/minke.toml"), link))
	defaults = NewDefaults(link)
	found, err = defaults.Read()
	require.NoError(t, err)
	_, err = defaults.Write(found.Revision, sandboxconfig.Settings{CPUs: new(1), MemoryMB: new(1024), HostClaudePath: new("~/bin/claude")})
	require.NoError(t, err)
	assert.Equal(t, "# Mine\ncpus = 1\nmemory_mb = 1024\nhost_claude_path = '~/bin/claude'\n", read(t, folder, "dotfiles/minke.toml"))
	info, err := os.Lstat(link)
	require.NoError(t, err)
	assert.NotZero(t, info.Mode()&os.ModeSymlink, "still a link")

	require.NoError(t, os.Remove(filepath.Join(folder, "dotfiles/minke.toml")))
	_, err = defaults.Read()
	require.ErrorContains(t, err, "leads nowhere")
}

func TestAMistakeElsewhereKeepsThePathOfClaude(t *testing.T) {
	for _, wrong := range []string{"memory_mb = '4g'", "memroy_mb = 4", "memory_mb =", "setup = ['a'"} {
		for _, content := range []string{wrong + "\nhost_claude_path = '/bin/claude' # Mine\n", "host_claude_path = '/bin/claude'\n" + wrong + "\n"} {
			got, err := decode([]byte(content))
			require.ErrorIs(t, err, sandboxconfig.ErrInvalid, content)
			assert.Equal(t, sandboxconfig.Settings{HostClaudePath: new("/bin/claude")}, got, content)
		}
	}
	got, err := decode([]byte("cpus =\n[env]\nhost_claude_path = '/bin/claude'\n"))
	require.ErrorIs(t, err, sandboxconfig.ErrInvalid)
	assert.Nil(t, got.HostClaudePath, "a variable")
}

func TestSkillsAreReadAndWrittenWithTheComments(t *testing.T) {
	folder := t.TempDir()
	write(t, folder, sandboxconfig.FilePath, "# Mine\nimage = \"a:1\" # Pinned\nskills = [\".agents/a\"]\n")
	found, err := files.Read(folder)
	require.NoError(t, err)
	assert.Equal(t, []string{".agents/a"}, found.Settings.Skills)

	_, err = files.Write(folder, found.Revision, sandboxconfig.Settings{
		Image: new("a:1"), Skills: []string{".agents/a", "~/team/b"},
	})
	require.NoError(t, err)
	assert.Equal(t, "# Mine\nimage = \"a:1\" # Pinned\nskills = ['.agents/a', '~/team/b']\n", read(t, folder, sandboxconfig.FilePath))

	again, err := files.Read(folder)
	require.NoError(t, err)
	_, err = files.Write(folder, again.Revision, sandboxconfig.Settings{Image: new("a:1")})
	require.NoError(t, err)
	assert.Equal(t, "# Mine\nimage = \"a:1\" # Pinned\n", read(t, folder, sandboxconfig.FilePath), "a missing list is taken out")
}

func TestTheUsersDefaultsHaveSkillsToo(t *testing.T) {
	folder := t.TempDir()
	defaults := NewDefaults(filepath.Join(folder, "sandbox.toml"))
	made, err := defaults.Write("", sandboxconfig.Settings{Skills: []string{"~/.agents/skills", "$HOME/x"}})
	require.NoError(t, err)
	assert.Equal(t, []string{"~/.agents/skills", "$HOME/x"}, made.Settings.Skills)
}

func TestAgentsAreReadAndWrittenWithTheComments(t *testing.T) {
	folder := t.TempDir()
	write(t, folder, sandboxconfig.FilePath, "# Mine\nimage = \"a:1\" # Pinned\nagents = [\".agents/agents\"]\n")
	found, err := files.Read(folder)
	require.NoError(t, err)
	assert.Equal(t, []string{".agents/agents"}, found.Settings.Agents)

	_, err = files.Write(folder, found.Revision, sandboxconfig.Settings{
		Image: new("a:1"), Agents: []string{".agents/agents", "~/team/b"},
	})
	require.NoError(t, err)
	assert.Equal(t, "# Mine\nimage = \"a:1\" # Pinned\nagents = ['.agents/agents', '~/team/b']\n", read(t, folder, sandboxconfig.FilePath))

	again, err := files.Read(folder)
	require.NoError(t, err)
	_, err = files.Write(folder, again.Revision, sandboxconfig.Settings{Image: new("a:1")})
	require.NoError(t, err)
	assert.Equal(t, "# Mine\nimage = \"a:1\" # Pinned\n", read(t, folder, sandboxconfig.FilePath), "a missing list is taken out")
}

func TestTheUsersDefaultsHaveAgentsToo(t *testing.T) {
	folder := t.TempDir()
	defaults := NewDefaults(filepath.Join(folder, "sandbox.toml"))
	made, err := defaults.Write("", sandboxconfig.Settings{Agents: []string{"~/code/han/agents"}})
	require.NoError(t, err)
	assert.Equal(t, []string{"~/code/han/agents"}, made.Settings.Agents)
}
