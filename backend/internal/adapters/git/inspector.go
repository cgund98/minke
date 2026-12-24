// Package git runs the user's Git.
package git

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/cgund98/minke/backend/internal/domain/project"
)

const timeout = 10 * time.Second

// Inspector is the project.RepositoryInspector for this computer.
type Inspector struct{}

var _ project.RepositoryInspector = Inspector{}

// InspectRepository says which repository a folder is in.
func (Inspector) InspectRepository(ctx context.Context, folder string) (found project.RepositoryInspection, err error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out, err := run(ctx, folder, "rev-parse", "--path-format=absolute", "--show-toplevel", "--git-dir", "--git-common-dir")
	var refused *commandError
	if errors.As(err, &refused) {
		if strings.Contains(refused.message, "not a git repository") {
			return project.RepositoryInspection{}, nil
		}
		// Such as a bare repository, or one that belongs to another user.
		return project.RepositoryInspection{}, &project.UnusableFolderError{Message: "Git can't use this folder: " + refused.message}
	}
	if err != nil {
		return project.RepositoryInspection{}, err
	}
	paths := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(paths) != 3 {
		return project.RepositoryInspection{}, fmt.Errorf("git described %s in %d lines", folder, len(paths))
	}
	found.WorktreeFolder, found.IsLinked = paths[0], paths[1] != paths[2]
	if found.IsWorktreeFolder, err = sameFolder(folder, found.WorktreeFolder); err != nil {
		return found, err
	}
	found.MainFolder = found.WorktreeFolder
	if found.IsLinked {
		list, err := run(ctx, folder, "worktree", "list", "--porcelain")
		if err != nil {
			return found, err
		}
		found.MainFolder = mainWorktree(list)
	}
	_, err = run(ctx, folder, "rev-parse", "--verify", "--quiet", "HEAD^{commit}")
	found.HasCommits = err == nil
	if errors.As(err, &refused) {
		err = nil
	}
	return found, err
}

// mainWorktree reads the first entry of the list, which is the main one. It is
// empty for a bare repository.
func mainWorktree(list string) string {
	first, _, _ := strings.Cut(list, "\n\n")
	var folder string
	for line := range strings.Lines(first) {
		line = strings.TrimSuffix(line, "\n")
		if line == "bare" {
			return ""
		}
		if path, ok := strings.CutPrefix(line, "worktree "); ok {
			folder = path
		}
	}
	return folder
}

// sameFolder also knows paths apart from their spelling: a disk may ignore case, and
// a path may lead through a link.
func sameFolder(a, b string) (bool, error) {
	first, err := os.Stat(a)
	if err != nil {
		return false, err
	}
	second, err := os.Stat(b)
	if err != nil {
		return false, err
	}
	return os.SameFile(first, second), nil
}
