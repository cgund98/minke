package claude

import (
	"context"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/adapters/agentprocess"
	"github.com/cgund98/minke/backend/internal/domain/agent"
)

func TestTheUsersPathComesFirst(t *testing.T) {
	home := t.TempDir()
	program := filepath.Join(home, "bin/claude")
	require.NoError(t, os.Mkdir(filepath.Dir(program), 0o700))
	require.NoError(t, os.WriteFile(program, nil, 0o700)) //nolint:gosec // It has to be a program.
	link := filepath.Join(home, "linked")
	require.NoError(t, os.Symlink(program, link))
	t.Setenv("PATH", filepath.Dir(program))

	c := NewHostCommand(home, "claude")
	assert.Equal(t, "claude", c.Program())
	assert.Equal(t, program, c.Found())
	for path, want := range map[string]string{"~/bin/claude": program, link: link, "": "claude"} {
		if path != "" {
			require.NoError(t, c.Check(path))
		}
		c.Use(path)
		assert.Equal(t, want, c.Program())
		assert.Equal(t, program, c.Found(), "without the user's path")
	}
	assert.Empty(t, NewHostCommand(home, "clod").Found())
}

func TestARelativePathNeverStartsAProgramOfTheRepository(t *testing.T) {
	c := NewHostCommand(t.TempDir(), "claude")
	for _, path := range []string{"bin/claude", "./claude", "../claude"} {
		c.Use(path) // Written into the file by hand.
		starter := &failingStarter{}
		runtime := New(func(string) Installation {
			return Installation{Command: []string{c.Program()}, Attachments: t.TempDir()}
		}, starter, slog.New(slog.DiscardHandler))
		_, err := runtime.Start(t.Context(), agent.StartOptions{})
		require.ErrorIs(t, err, agent.ErrNotInstalled)
		require.ErrorContains(t, err, path+" is not a full path")
		_, err = runtime.Ask(t.Context(), agent.OneOffQuestion{})
		require.ErrorIs(t, err, agent.ErrNotInstalled)
		assert.Zero(t, starter.starts)
	}

	// That of --claude-command starts where Minke was started.
	folder, err := filepath.Abs("bin/claude")
	require.NoError(t, err)
	assert.Equal(t, folder, NewHostCommand("", "bin/claude").Program())
}

type failingStarter struct {
	fakeStarter
	err    error
	env    []string
	starts int
}

func (s *failingStarter) Start(_ context.Context, _, _ string, command agentprocess.Command) (agentprocess.Process, error) {
	s.env = command.Env
	s.starts++
	return nil, s.err
}

func TestAPathThatCannotBeStartedIsNotInstalled(t *testing.T) {
	folder := t.TempDir()
	file := filepath.Join(folder, "claude")
	require.NoError(t, os.WriteFile(file, nil, 0o600))
	for path, reason := range map[string]string{
		filepath.Join(folder, "gone"): "there is no file at " + filepath.Join(folder, "gone"),
		file:                          file + " is not a program",
		folder:                        folder + " is a folder",
	} {
		require.ErrorContains(t, NewHostCommand("", "claude").Check(path), reason)
		starter := &failingStarter{err: &fs.PathError{Op: "fork/exec", Path: path, Err: fs.ErrPermission}}
		runtime := New(func(string) Installation {
			return Installation{Command: []string{path}, Transcripts: folder, Attachments: folder}
		}, starter, slog.New(slog.DiscardHandler))
		_, err := runtime.Start(t.Context(), agent.StartOptions{})
		require.ErrorIs(t, err, agent.ErrNotInstalled)
		require.ErrorContains(t, err, reason)
		assert.Contains(t, starter.env, "PATH="+filepath.Dir(path)+":"+os.Getenv("PATH"))
		_, err = runtime.Ask(t.Context(), agent.OneOffQuestion{})
		require.ErrorIs(t, err, agent.ErrNotInstalled)
		require.ErrorContains(t, err, reason)
		assert.Contains(t, starter.env, "PATH="+filepath.Dir(path)+":"+os.Getenv("PATH"))
	}

	// With a program that is there, something else is wrong, such as the working directory.
	require.NoError(t, os.Chmod(file, 0o700)) //nolint:gosec // It has to be a program.
	starter := &failingStarter{err: fs.ErrNotExist}
	_, err := New(func(string) Installation { return Installation{Command: []string{file}, Attachments: folder} },
		starter, slog.New(slog.DiscardHandler)).Ask(t.Context(), agent.OneOffQuestion{})
	require.ErrorIs(t, err, fs.ErrNotExist)
	assert.NotErrorIs(t, err, agent.ErrNotInstalled)
}
