// Package project keeps the projects: the Git repositories that sessions work in.
package project

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"path/filepath"
	"time"
)

// Project is a Git repository with at least one commit.
type Project struct {
	ID        string
	Folder    string // The top of the main worktree. Absolute. It belongs to the user.
	CreatedAt time.Time
	// LastUsedAt is when it was opened, or when a session in it was added.
	LastUsedAt time.Time
}

// Name is the name of the folder. Two projects can have the same.
func (p Project) Name() string { return filepath.Base(p.Folder) }

// Errors of the Service.
var (
	ErrNotFound = errors.New("no such project")
	// ErrFolder is matched by every UnusableFolderError.
	ErrFolder = errors.New("the folder cannot be used")
)

// UnusableFolderError says why a folder cannot be used, in a sentence for people.
type UnusableFolderError struct {
	Message string
	// RepositoryFolder is the folder to open instead, if there is one.
	RepositoryFolder string
}

func (e *UnusableFolderError) Error() string { return e.Message }

// Is makes errors.Is(err, ErrFolder) true.
func (e *UnusableFolderError) Is(target error) bool { return target == ErrFolder }

// FolderChecker looks at the user's folders.
type FolderChecker interface {
	// CheckFolder returns the clean, absolute path of a folder that exists, or an
	// *UnusableFolderError. A path may start with ~.
	CheckFolder(path string) (string, error)
}

// RepositoryInspector asks Git about a folder, and changes nothing.
type RepositoryInspector interface {
	InspectRepository(ctx context.Context, folder string) (RepositoryInspection, error)
}

// RepositoryInspection is what Git says about a folder. Without a worktree around
// the folder it is empty.
type RepositoryInspection struct {
	// WorktreeFolder is the top of the worktree that the folder is in.
	WorktreeFolder string
	// IsWorktreeFolder is true when that is the folder itself.
	IsWorktreeFolder bool
	// IsLinked is true for a worktree that belongs to a repository elsewhere.
	IsLinked bool
	// MainFolder is the top of the repository's main worktree. Empty when it has none.
	MainFolder string
	HasCommits bool
}

// Service opens folders as projects.
type Service struct {
	repository Repository
	folders    FolderChecker
	inspector  RepositoryInspector
}

// NewService returns a Service.
func NewService(repository Repository, folders FolderChecker, inspector RepositoryInspector) *Service {
	return &Service{repository: repository, folders: folders, inspector: inspector}
}

// Open makes a project of a folder, or returns the one that the folder already is.
// It returns an *UnusableFolderError when the folder cannot be one.
func (s *Service) Open(ctx context.Context, path string) (Project, error) {
	folder, err := s.folders.CheckFolder(path)
	if err != nil {
		return Project{}, err
	}
	inspection, err := s.inspector.InspectRepository(ctx, folder)
	if err != nil {
		return Project{}, err
	}
	if err := checkProjectFolder(folder, inspection); err != nil {
		return Project{}, err
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	// Git's spelling of the path, so that one repository is one project.
	return s.repository.CreateOrTouch(ctx, Project{
		ID: rand.Text(), Folder: inspection.WorktreeFolder, CreatedAt: now, LastUsedAt: now,
	})
}

// Projects returns all projects, the most recently used first.
func (s *Service) Projects(ctx context.Context) ([]Project, error) {
	return s.repository.List(ctx)
}

// checkProjectFolder says why a folder cannot be a project, or returns nil.
func checkProjectFolder(folder string, found RepositoryInspection) error {
	name := filepath.Base(folder)
	switch {
	case found.WorktreeFolder == "":
		return &UnusableFolderError{Message: name + " isn't a Git repository. Only a Git repository can be a project."}
	case found.IsLinked && found.MainFolder == "":
		return &UnusableFolderError{Message: name + " belongs to a bare repository, which can't be a project."}
	case found.IsLinked:
		return &UnusableFolderError{
			Message: fmt.Sprintf("%s is a worktree of %s. Open the main repository instead.",
				filepath.Base(found.WorktreeFolder), filepath.Base(found.MainFolder)),
			RepositoryFolder: found.MainFolder,
		}
	case !found.IsWorktreeFolder:
		return &UnusableFolderError{
			Message:          fmt.Sprintf("%s is inside %s. A project is a whole repository.", name, filepath.Base(found.WorktreeFolder)),
			RepositoryFolder: found.WorktreeFolder,
		}
	case !found.HasCommits:
		return &UnusableFolderError{
			Message: name + " has no commits yet. A session branches from a commit. Make a first commit, then open it again.",
		}
	}
	return nil
}
