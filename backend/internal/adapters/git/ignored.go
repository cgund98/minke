package git

import (
	"context"
	"strings"

	"github.com/cgund98/minke/backend/internal/domain/worktree"
	"github.com/cgund98/minke/backend/internal/domain/worktreefiles"
)

// IgnoreChecker is the worktreefiles.IgnoreChecker that asks Git.
type IgnoreChecker struct{}

var _ worktreefiles.IgnoreChecker = IgnoreChecker{}

// Ignored returns those of the paths that Git ignores. A tracked file is never one.
func (IgnoreChecker) Ignored(ctx context.Context, w worktree.Worktree, paths []string) (map[string]bool, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var input strings.Builder
	for _, path := range paths {
		input.WriteString("./" + path + "\x00") // A name such as ":a" has a meaning for Git.
	}
	out, err := call{folder: w.Folder, args: []string{"check-ignore", "-z", "--stdin"}, input: input.String()}.run(ctx)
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
