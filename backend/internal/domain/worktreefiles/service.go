// Package worktreefiles shows the files of a session's worktree as they are on the disk.
// It changes nothing, so it does not wait for the agent or for Git steps.
package worktreefiles

import (
	"cmp"
	"context"
	"errors"
	"path"
	"slices"
	"strings"

	"github.com/cgund98/minke/backend/internal/domain/filecontent"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

const maxEntries = 5000

// ErrNoWorktree means that the folder of the worktree cannot be opened.
var ErrNoWorktree = errors.New("the worktree's folder cannot be opened")

// ErrNoPicture means that a path has no picture that Minke can show.
var ErrNoPicture = errors.New("there is no picture at this path")

// Entry is a file or a folder in a folder.
type Entry struct {
	Name     string
	IsFolder bool // A link to a folder is not one, so that a tree cannot run in circles.
}

// Folder is what is in a folder.
type Folder struct {
	Entries   []Entry
	Truncated bool // There are more.
}

// Disk reads below a worktree's folder, and never outside of it, also not through a link.
// It returns ErrNoWorktree when that folder is gone.
type Disk interface {
	ReadFile(worktreeFolder, path string) (filecontent.Content, error)
	// ReadPicture returns ErrNoPicture for everything else.
	ReadPicture(worktreeFolder, path string) ([]byte, error)
	// ReadFolder returns nothing for a folder that is gone or cannot be read.
	ReadFolder(worktreeFolder, path string) ([]Entry, error)
}

// IgnoreChecker knows Git's ignore rules.
type IgnoreChecker interface {
	// Ignored returns those of the paths that Git ignores.
	Ignored(ctx context.Context, w worktree.Worktree, paths []string) (map[string]bool, error)
}

// Worktrees is the worktree.Service.
type Worktrees interface {
	Check(ctx context.Context, sessionID string) (worktree.Worktree, worktree.Status, error)
	LastKnown(ctx context.Context, sessionID string) (worktree.Worktree, worktree.Status, error)
}

// Service reads files and folders for people.
type Service struct {
	worktrees Worktrees
	disk      Disk
	git       IgnoreChecker
}

// NewService returns a Service.
func NewService(worktrees Worktrees, disk Disk, git IgnoreChecker) *Service {
	return &Service{worktrees: worktrees, disk: disk, git: git}
}

// ReadFile returns what is at a path. A window asks every few seconds, so this starts Git
// only when the worktree is gone.
func (s *Service) ReadFile(ctx context.Context, sessionID, path string) (filecontent.Content, error) {
	w, err := ready(s.worktrees.LastKnown(ctx, sessionID))
	if err != nil {
		return filecontent.Content{}, err
	}
	file, err := s.disk.ReadFile(w.Folder, path)
	return file, s.explain(ctx, sessionID, err)
}

// ReadPicture returns the bytes of a PNG, JPEG, GIF, or WebP.
func (s *Service) ReadPicture(ctx context.Context, sessionID, path string) ([]byte, error) {
	w, err := ready(s.worktrees.LastKnown(ctx, sessionID))
	if err != nil {
		return nil, err
	}
	content, err := s.disk.ReadPicture(w.Folder, path)
	return content, s.explain(ctx, sessionID, err)
}

// ReadFolder returns what is in one folder, without what Git ignores. An empty path is
// the top of the worktree.
func (s *Service) ReadFolder(ctx context.Context, sessionID, folder string) (Folder, error) {
	w, err := ready(s.worktrees.Check(ctx, sessionID))
	if err != nil {
		return Folder{}, err
	}
	entries, err := s.disk.ReadFolder(w.Folder, folder)
	if err != nil {
		return Folder{}, s.explain(ctx, sessionID, err)
	}
	entries = slices.DeleteFunc(entries, func(e Entry) bool { return e.Name == ".git" })
	if len(entries) == 0 {
		return Folder{}, nil
	}
	paths := make([]string, len(entries))
	for i, entry := range entries {
		paths[i] = path.Join(folder, entry.Name)
	}
	ignored, err := s.git.Ignored(ctx, w, paths)
	if err != nil {
		return Folder{}, err
	}
	entries = slices.DeleteFunc(entries, func(e Entry) bool { return ignored[path.Join(folder, e.Name)] })
	slices.SortFunc(entries, compare)
	shown := min(len(entries), maxEntries)
	return Folder{Entries: entries[:shown], Truncated: shown < len(entries)}, nil
}

// compare puts folders first, and capitals beside small letters.
func compare(a, b Entry) int {
	if a.IsFolder != b.IsFolder {
		if a.IsFolder {
			return -1
		}
		return 1
	}
	return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.Name, b.Name))
}

// explain finds out why a worktree is gone, which also tells every window.
func (s *Service) explain(ctx context.Context, sessionID string, err error) error {
	if !errors.Is(err, ErrNoWorktree) {
		return err
	}
	if _, reason := ready(s.worktrees.Check(ctx, sessionID)); reason != nil {
		return reason
	}
	return err
}

func ready(w worktree.Worktree, status worktree.Status, err error) (worktree.Worktree, error) {
	if err == nil && status.Condition != worktree.ConditionReady {
		err = &worktree.ConditionError{Status: status}
	}
	return w, err
}
