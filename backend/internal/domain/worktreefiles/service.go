// Package worktreefiles shows the files of the folder that a session works in, as they are on the disk.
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

// ErrNoFolder means that the folder that the session works in cannot be opened.
var ErrNoFolder = errors.New("the session's folder cannot be opened")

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
// It returns ErrNoFolder when that folder is gone.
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
	Ignored(ctx context.Context, in Place, paths []string) (map[string]bool, error)
}

// Place is where a session works.
type Place struct {
	Folder string
	// Worktree is nil when it is the project's own folder.
	Worktree *worktree.Worktree
}

// Places knows where the sessions work.
type Places interface {
	Check(ctx context.Context, sessionID string) (Place, worktree.Status, error)
	// LastKnown does not start Git. The folder may be gone since a few seconds.
	LastKnown(ctx context.Context, sessionID string) (Place, worktree.Status, error)
}

// Service reads files and folders for people.
type Service struct {
	places Places
	disk   Disk
	git    IgnoreChecker
}

// NewService returns a Service.
func NewService(places Places, disk Disk, git IgnoreChecker) *Service {
	return &Service{places: places, disk: disk, git: git}
}

// ReadFile returns what is at a path. A window asks every few seconds, so this starts Git
// only when the worktree is gone.
func (s *Service) ReadFile(ctx context.Context, sessionID, path string) (filecontent.Content, error) {
	in, err := ready(s.places.LastKnown(ctx, sessionID))
	if err != nil {
		return filecontent.Content{}, err
	}
	file, err := s.disk.ReadFile(in.Folder, path)
	return file, s.explain(ctx, sessionID, err)
}

// ReadPicture returns the bytes of a PNG, JPEG, GIF, or WebP.
func (s *Service) ReadPicture(ctx context.Context, sessionID, path string) ([]byte, error) {
	in, err := ready(s.places.LastKnown(ctx, sessionID))
	if err != nil {
		return nil, err
	}
	content, err := s.disk.ReadPicture(in.Folder, path)
	return content, s.explain(ctx, sessionID, err)
}

// ReadFolder returns what is in one folder, without what Git ignores. An empty path is
// the top of the worktree.
func (s *Service) ReadFolder(ctx context.Context, sessionID, folder string) (Folder, error) {
	in, err := ready(s.places.Check(ctx, sessionID))
	if err != nil {
		return Folder{}, err
	}
	entries, err := s.disk.ReadFolder(in.Folder, folder)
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
	ignored, err := s.git.Ignored(ctx, in, paths)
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
	if !errors.Is(err, ErrNoFolder) {
		return err
	}
	if _, reason := ready(s.places.Check(ctx, sessionID)); reason != nil {
		return reason
	}
	return err
}

func ready(in Place, status worktree.Status, err error) (Place, error) {
	if err == nil && status.Condition != worktree.ConditionReady {
		err = &worktree.ConditionError{Status: status}
	}
	return in, err
}
