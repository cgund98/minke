package git

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/cgund98/minke/backend/internal/domain/worktreefiles"
)

// IgnoreChecker is the worktreefiles.IgnoreChecker that asks Git.
type IgnoreChecker struct{}

var _ worktreefiles.IgnoreChecker = IgnoreChecker{}

// IsTracked says whether Git has the file, in the project's repository. The path is a full
// one, and can be anywhere.
func IsTracked(ctx context.Context, projectFolder, path string) (bool, error) {
	folder, err := filepath.EvalSymlinks(projectFolder)
	if err != nil {
		return false, err
	}
	// Not of the file itself: a link counts as well.
	inside, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return false, err
	}
	name, err := filepath.Rel(folder, filepath.Join(inside, filepath.Base(path)))
	if err != nil || !filepath.IsLocal(name) {
		return false, nil //nolint:nilerr // It is not in the project.
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out, err := run(ctx, folder, "ls-files", "-z", "--", ":(literal,icase)"+name)
	return out != "", err
}

// Ignored returns those of the paths that Git ignores. A tracked file is never one.
func (IgnoreChecker) Ignored(ctx context.Context, in worktreefiles.Place, paths []string) (map[string]bool, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var input strings.Builder
	for _, path := range paths {
		input.WriteString("./" + path + "\x00") // A name such as ":a" has a meaning for Git.
	}
	check := call{folder: in.Folder}
	if in.Worktree != nil {
		check = callIn(*in.Worktree)
	}
	check.args = []string{"check-ignore", "-z", "--stdin"}
	out, err := check.reading(input.String()).run(ctx)
	if isRefusal(err) {
		return nil, nil //nolint:nilerr // It ignores none of them, or they are in a submodule.
	}
	if err != nil {
		return nil, err
	}
	ignored := map[string]bool{}
	for path := range strings.SplitSeq(strings.TrimSuffix(out, "\x00"), "\x00") {
		ignored[strings.TrimPrefix(path, "./")] = true
	}
	return ignored, nil
}
