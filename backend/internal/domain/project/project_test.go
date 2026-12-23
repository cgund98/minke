package project

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOpen(t *testing.T) {
	disk := fakeDisk{
		folders:      map[string]string{"~/code/App": "/home/me/code/App", "/notes": "/notes"},
		repositories: map[string]RepositoryInspection{"/home/me/code/App": {WorktreeFolder: "/home/me/code/app", IsWorktreeFolder: true, HasCommits: true}},
	}
	repository := &fakeRepository{}
	s := NewService(repository, disk, disk)

	opened, err := s.Open(t.Context(), "~/code/App")
	require.NoError(t, err)
	assert.Equal(t, "/home/me/code/app", opened.Folder, "as Git spells it")
	assert.Equal(t, "app", opened.Name())
	assert.NotEmpty(t, opened.ID)
	assert.False(t, opened.CreatedAt.IsZero())

	for _, path := range []string{"/notes", "/missing"} {
		_, err = s.Open(t.Context(), path)
		require.ErrorIs(t, err, ErrFolder, path)
	}
	assert.Equal(t, []Project{opened}, repository.stored)
}

func TestCheckProjectFolder(t *testing.T) {
	for name, test := range map[string]struct {
		folder  string
		found   RepositoryInspection
		message string
		instead string
	}{
		"a repository": {
			folder: "/code/app", found: RepositoryInspection{WorktreeFolder: "/code/app", IsWorktreeFolder: true, HasCommits: true},
		},
		"no repository": {folder: "/notes", message: "notes isn't a Git repository."},
		"inside a repository": {
			folder: "/code/app/src", found: RepositoryInspection{WorktreeFolder: "/code/app", HasCommits: true},
			message: "src is inside app.", instead: "/code/app",
		},
		"a worktree": {
			folder:  "/trees/one",
			found:   RepositoryInspection{WorktreeFolder: "/trees/one", IsWorktreeFolder: true, IsLinked: true, MainFolder: "/code/app", HasCommits: true},
			message: "one is a worktree of app.", instead: "/code/app",
		},
		"inside a worktree": {
			folder:  "/trees/one/src",
			found:   RepositoryInspection{WorktreeFolder: "/trees/one", IsLinked: true, MainFolder: "/code/app", HasCommits: true},
			message: "one is a worktree of app.", instead: "/code/app",
		},
		"a worktree of a bare repository": {
			folder:  "/trees/one",
			found:   RepositoryInspection{WorktreeFolder: "/trees/one", IsWorktreeFolder: true, IsLinked: true, HasCommits: true},
			message: "one belongs to a bare repository",
		},
		"no commits": {
			folder: "/code/new", found: RepositoryInspection{WorktreeFolder: "/code/new", IsWorktreeFolder: true},
			message: "new has no commits yet.",
		},
	} {
		t.Run(name, func(t *testing.T) {
			err := checkProjectFolder(test.folder, test.found)
			if test.message == "" {
				require.NoError(t, err)
				return
			}
			var unusable *UnusableFolderError
			require.ErrorAs(t, err, &unusable)
			assert.Contains(t, unusable.Message, test.message)
			assert.Equal(t, test.instead, unusable.RepositoryFolder)
		})
	}
}
