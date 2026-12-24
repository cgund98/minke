package git

import (
	"context"
	"regexp"
	"strconv"
	"strings"

	"github.com/cgund98/minke/backend/internal/domain/branch"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

const (
	maxFileDiff = 1 << 20
	maxDiff     = 8 << 20 // Of all files together.
)

var hash = regexp.MustCompile(`^[0-9a-f]{7,64}$`)

// Diff returns what has changed, up to the files as they are now, or in one commit.
func (Branches) Diff(ctx context.Context, w worktree.Worktree, scope branch.Scope) ([]branch.FileDiff, error) {
	ctx, cancel := context.WithTimeout(ctx, statusTimeout)
	defer cancel()
	options := []string{
		"--numstat", "--patch", "-z", "--unified=3", "--no-renames", "--no-color", "--no-ext-diff", "--no-textconv", "--submodule=short",
	}
	from := "HEAD"
	switch scope {
	case branch.ScopeUncommitted:
	case branch.ScopeConflict: // While a rebase is paused, HEAD is what it stands on.
		if !operationIn(w) {
			return nil, branch.ErrNoCommit
		}
	case branch.ScopeAll:
		bases, _, err := basesOf(ctx, w)
		if err != nil {
			return nil, err
		}
		// With several, it is as if they were merged.
		if from, err = optional(run(ctx, w.Folder, append([]string{"merge-base", "HEAD"}, bases...)...)); err != nil {
			return nil, err
		}
		if from == "" {
			from = w.BaseCommit
		}
	case branch.ScopePush:
		origin, err := commitOf(ctx, w.Folder, originRefs+w.Branch)
		if err != nil {
			return nil, err
		}
		if origin == "" {
			return nil, branch.ErrNoCommit
		}
		from = origin
	default:
		if !hash.MatchString(string(scope)) {
			return nil, branch.ErrNoCommit
		}
		commit, err := commitOf(ctx, w.Folder, string(scope))
		if err != nil {
			return nil, err
		}
		if commit == "" {
			return nil, branch.ErrNoCommit
		}
		out, err := run(ctx, w.Folder, append(append([]string{"show", "--format=", "--diff-merges=first-parent", "--no-show-signature"}, options...), commit, "--")...)
		return parseDiff(out), refused(err)
	}
	index, err := stageInCopy(ctx, w)
	if err != nil {
		return nil, err
	}
	defer index.remove()
	out, err := index.call(w, append(append([]string{"diff", "--cached"}, options...), from, "--")...).run(ctx)
	return parseDiff(out), refused(err)
}

// parseDiff reads the counts of all files, an empty entry, and then their patches in the
// same order.
func parseDiff(out string) (files []branch.FileDiff) {
	out = strings.TrimPrefix(out, "\n")
	for {
		entry, rest, found := strings.Cut(out, "\x00")
		counts, ok := parseCounts(entry)
		if !found || !ok {
			if found && entry == "" {
				out = rest
			}
			break
		}
		files = append(files, branch.FileDiff{FileChange: counts})
		out = rest
	}
	// Every line of a hunk begins with something else.
	patches := groupByFile(strings.Split("\n"+out, "\ndiff --git ")[1:])
	total := 0
	for i := range files {
		// A name with a line break in it could look like the start of a file.
		if len(patches) != len(files) {
			files[i].TooLarge = !files[i].Binary
			continue
		}
		size := 0
		for _, patch := range patches[i] {
			size += len(patch)
		}
		if size > maxFileDiff || total+size > maxDiff {
			files[i].TooLarge = !files[i].Binary
			continue
		}
		total += size
		for _, patch := range patches[i] {
			files[i].Hunks = append(files[i].Hunks, parseHunks(patch)...)
		}
	}
	return files
}

// groupByFile keeps together the two patches that Git writes for a file that became a
// link, or the other way around: it is deleted and then added.
func groupByFile(patches []string) (groups [][]string) {
	last := ""
	for _, patch := range patches {
		names, _, _ := strings.Cut(patch, "\n")
		if len(groups) > 0 && names == last {
			groups[len(groups)-1] = append(groups[len(groups)-1], patch)
			continue
		}
		groups, last = append(groups, []string{patch}), names
	}
	return groups
}

var hunkHeader = regexp.MustCompile(`^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@`)

func parseHunks(patch string) (hunks []branch.Hunk) {
	for line := range strings.SplitSeq(strings.TrimSuffix(patch, "\n"), "\n") {
		if header := hunkHeader.FindStringSubmatch(line); header != nil {
			before, _ := strconv.Atoi(header[1])
			after, _ := strconv.Atoi(header[2])
			hunks = append(hunks, branch.Hunk{Before: before, After: after})
			continue
		}
		// "\ No newline at end of file" is about a line, and not one.
		if len(hunks) == 0 || line == "" || line[0] == '\\' {
			continue
		}
		last := &hunks[len(hunks)-1]
		last.Lines = append(last.Lines, line)
	}
	return hunks
}
