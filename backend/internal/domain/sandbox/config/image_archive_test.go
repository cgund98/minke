package config

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

// shelf is the file that the settings name.
type shelf struct {
	id  string
	err error
}

func (s *shelf) Look(_ context.Context, folder, name string) (ImageArchive, error) {
	if s.err != nil {
		return ImageArchive{}, s.err
	}
	return ImageArchive{Path: folder + "/" + name, ID: s.id}, nil
}

func (s *shelf) BuildCommand(name string) string { return "build " + name }

func TestAnImageArchiveIsForVMs(t *testing.T) {
	built := &shelf{id: "sha256:" + strings.Repeat("a1", 32)}
	d := &disk{file: File{Exists: true, Settings: Settings{ImageArchive: new("a.tar")}}, approved: map[string]bool{"": true}}
	factory := NewFactory(d, &userFile{}, d, GlobalDefaults, 8, built, &hostClaude{}, nil)
	vm, err := factory.ForRuntime(t.Context(), work, sandbox.RuntimeMicroVM)
	require.NoError(t, err)
	assert.Equal(t, "minke-local/p1:a1a1a1a1a1a1a1a1", vm.ImageFor(sandbox.RuntimeMicroVM))
	spec, err := BuildSpec(vm, sandbox.RuntimeMicroVM, SessionPaths{ProjectID: "p1", Worktree: "/work/w", GitFolder: "/work/.git"}, AgentNeeds{}, sandbox.User{})
	require.NoError(t, err)
	assert.Equal(t, "/work/a.tar", spec.ImageArchive)
	assert.True(t, vm.HasMade("p1", sandbox.RuntimeMicroVM, spec, nil))

	built.id = "sha256:" + strings.Repeat("b2", 32)
	rebuilt, err := factory.ForRuntime(t.Context(), work, sandbox.RuntimeMicroVM)
	require.NoError(t, err)
	assert.False(t, rebuilt.HasMade("p1", sandbox.RuntimeMicroVM, spec, nil), "another image was built")

	_, err = factory.ForRuntime(t.Context(), work, sandbox.RuntimeDocker)
	require.ErrorContains(t, err, "only for VMs")
	d.file.Settings.Image = new("app:1")
	docker, err := factory.ForRuntime(t.Context(), work, "")
	require.NoError(t, err)
	assert.Equal(t, "app:1", docker.ImageFor(sandbox.RuntimeDocker))
	spec, err = BuildSpec(docker, sandbox.RuntimeDocker, SessionPaths{ProjectID: "p1", Worktree: "/work/w", GitFolder: "/work/.git"}, AgentNeeds{}, sandbox.User{})
	require.NoError(t, err)
	assert.Empty(t, spec.ImageArchive)

	built.err = invalid("there is no image.")
	_, err = factory.ForRuntime(t.Context(), work, "")
	require.NoError(t, err, "Docker does not need it")
	_, err = factory.ForRuntime(t.Context(), work, sandbox.RuntimeMicroVM)
	require.ErrorIs(t, err, ErrInvalid)

	// A colleague can approve the file before they have built the image.
	d.file.Settings.Runtime, d.file.Revision = new(sandbox.RuntimeMicroVM), "r9"
	service := NewService(factory, d)
	state, err := service.Get(t.Context(), "p1")
	require.NoError(t, err)
	require.NoError(t, state.NewSessionProblem())
	state, err = service.Approve(t.Context(), "p1", "r9")
	require.NoError(t, err)
	require.ErrorContains(t, state.NewSessionProblem(), "there is no image")
	require.NoError(t, state.InRuntime(sandbox.RuntimeDocker).NewSessionProblem(), "Docker has an image of its own")
	require.NoError(t, state.InRuntime(sandbox.RuntimeHost).NewSessionProblem())
	assert.Equal(t, "build a.tar", service.BuildCommand(state))
	state.Settings.Image = nil
	require.ErrorContains(t, state.InRuntime(sandbox.RuntimeDocker).NewSessionProblem(), "only for VMs")
}

func TestImageArchivePathsAreChecked(t *testing.T) {
	for _, name := range []string{".minke/images/agent.tar", "/images/agent.tar"} {
		require.NoError(t, checkImageArchive(name))
	}
	for _, name := range []string{"~/agent.tar", "../agent.tar", "a//b.tar", ".", "/a/../b.tar"} {
		require.ErrorIs(t, checkImageArchive(name), ErrInvalid, name)
	}
	_, factory := newDisk(Settings{})
	_, err := factory.checkDefaults(t.Context(), Settings{ImageArchive: new("a.tar")})
	require.ErrorContains(t, err, "belongs to one project")
}
