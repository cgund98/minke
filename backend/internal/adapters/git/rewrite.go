package git

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/cgund98/minke/backend/internal/domain/branch"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

// carryRefs keep the new commits of a carry and its two trees from being deleted, should a
// crash cut it off.
const carryRefs = "refs/minke/carry/"

// canRewrite says whether merge-tree takes --merge-base, which it does since Git 2.40.
func canRewrite(ctx context.Context, w worktree.Worktree) (bool, error) {
	out, err := run(ctx, w.Folder, "version")
	if err != nil {
		return false, refused(err)
	}
	major, minor := parseVersion(out)
	return major > 2 || major == 2 && minor >= 40, nil
}

func parseVersion(out string) (major, minor int) {
	parts := strings.SplitN(strings.TrimPrefix(strings.TrimSpace(out), "git version "), ".", 3)
	if len(parts) < 2 {
		return 0, 0
	}
	major, _ = strconv.Atoi(parts[0])
	minor, _ = strconv.Atoi(parts[1])
	return major, minor
}

// stepWith is step with variables.
func stepWith(ctx context.Context, w worktree.Worktree, input string, env []string, args ...string) (string, error) {
	return call{folder: w.Folder, args: append([]string{"-c", stepMark(w)}, args...), input: input, env: env}.run(ctx)
}

// merge puts what theirs did since base on top of ours, without touching a file. All three
// are commits: before Git 2.45 it took no trees. The tree has markers where both changed
// the same lines, in the files of conflicts.
func merge(ctx context.Context, w worktree.Worktree, base, ours, theirs string) (tree string, conflicts []string, err error) {
	out, err := run(ctx, w.Folder, "merge-tree", "--write-tree", "-z", "--name-only", "--no-messages", "--merge-base="+base, ours, theirs)
	var command *commandError
	if errors.As(err, &command) && command.code == 1 {
		out, err = command.stdout, nil
	}
	if err != nil {
		return "", nil, refused(err)
	}
	parts := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	return parts[0], slices.Compact(parts[1:]), nil
}

// wrap makes a commit that only Minke sees.
func wrap(ctx context.Context, w worktree.Worktree, tree, message string, parents ...string) (string, error) {
	args := []string{"commit-tree", tree}
	for _, parent := range parents {
		args = append(args, "-p", parent)
	}
	out, err := stepWith(ctx, w, message+"\n", []string{
		"GIT_AUTHOR_NAME=Minke", "GIT_AUTHOR_EMAIL=minke@localhost", "GIT_COMMITTER_NAME=Minke", "GIT_COMMITTER_EMAIL=minke@localhost",
	}, append(args, "-F", "-")...)
	return strings.TrimSpace(out), refused(err)
}

func treeOf(ctx context.Context, w worktree.Worktree, commit string) (string, error) {
	out, err := run(ctx, w.Folder, "rev-parse", "--verify", "--end-of-options", commit+"^{tree}")
	return strings.TrimSpace(out), refused(err)
}

// oldCommit is what a rewritten commit takes over.
type oldCommit struct {
	sha, parent, tree, message string
	author                     []string // As variables.
}

func readOldCommit(ctx context.Context, w worktree.Worktree, commit string) (c oldCommit, err error) {
	out, err := run(ctx, w.Folder, "log", "-1", "--no-show-signature", "--encoding=UTF-8", "--date=raw",
		"--format=%H%x00%P%x00%T%x00%an%x00%ae%x00%ad%x00%B", commit, "--")
	if err != nil {
		return c, refused(err)
	}
	parts := strings.SplitN(out, "\x00", 7)
	if len(parts) != 7 || strings.Contains(parts[1], " ") || parts[1] == "" {
		return c, fmt.Errorf("commit %s cannot be rewritten", commit)
	}
	return oldCommit{
		sha: parts[0], parent: parts[1], tree: parts[2], message: strings.TrimRight(parts[6], "\n") + "\n",
		author: []string{"GIT_AUTHOR_NAME=" + parts[3], "GIT_AUTHOR_EMAIL=" + parts[4], "GIT_AUTHOR_DATE=@" + parts[5]},
	}, nil
}

// Rewrite makes the commits of a plan on top of onto, and touches no file and no branch. It
// returns the commit that each pick became, or "" for one whose changes are there already.
func (Branches) Rewrite(ctx context.Context, w worktree.Worktree, onto string, picks []branch.Pick) (made []string, err error) {
	signs, err := signsCommits(ctx, w)
	if err != nil {
		return nil, err
	}
	tip := onto
	for _, pick := range picks {
		commit, err := rewriteOne(ctx, w, tip, pick, signs)
		if err != nil {
			return nil, err
		}
		if commit != "" {
			tip = commit
		}
		made = append(made, commit)
	}
	return made, nil
}

func rewriteOne(ctx context.Context, w worktree.Worktree, tip string, pick branch.Pick, signs bool) (string, error) {
	before, err := treeOf(ctx, w, tip)
	if err != nil {
		return "", err
	}
	var identity oldCommit
	at, tree, wasEmpty := tip, before, true
	for _, sha := range pick.Commits {
		old, err := readOldCommit(ctx, w, sha)
		if err != nil {
			return "", err
		}
		if sha == pick.Identity {
			identity = old
		}
		parentTree, err := treeOf(ctx, w, old.parent)
		if err != nil {
			return "", err
		}
		wasEmpty = wasEmpty && parentTree == old.tree
		if old.parent == at {
			at, tree = old.sha, old.tree
			continue
		}
		merged, conflicts, err := merge(ctx, w, old.parent, at, old.sha)
		if err != nil {
			return "", err
		}
		if len(conflicts) > 0 {
			return "", &branch.ConflictError{Commit: sha, Files: conflicts}
		}
		if at, err = wrap(ctx, w, merged, "In between", at); err != nil {
			return "", err
		}
		tree = merged
	}
	isNew := pick.Message != (branch.Message{})
	switch {
	case len(pick.Commits) == 1 && !isNew && identity.parent == tip:
		return identity.sha, nil
	case tree == before && !wasEmpty && len(pick.Commits) > 1:
		return "", stopped(branch.ProblemCommit, "The changes take each other back. Nothing would be left of the commit.", "")
	case tree == before && !wasEmpty:
		return "", nil
	}
	message := identity.message
	if isNew {
		message = pick.Message.Text()
	}
	args := []string{"commit-tree", tree, "-p", tip, "-F", "-"}
	if signs {
		args = append(args, "-S")
	}
	out, err := stepWith(ctx, w, message, identity.author, args...)
	return strings.TrimSpace(out), commitProblem(err, true)
}

// signsCommits reads a setting that only git commit looks at itself.
func signsCommits(ctx context.Context, w worktree.Worktree) (bool, error) {
	out, err := optional(run(ctx, w.Folder, "config", "--type=bool", "--get", "commit.gpgSign"))
	return out == "true", err
}

// MoveBranch leaves every file and the index as they are. Nothing happens if the branch is
// not at from any more.
func (Branches) MoveBranch(ctx context.Context, w worktree.Worktree, from, to string) error {
	_, err := step(ctx, w, "", "update-ref", "-m", "minke: rewrite", headRefs+w.Branch, to, from)
	return commitProblem(err, true)
}

// SameContent says whether two commits have the same files.
func (Branches) SameContent(ctx context.Context, w worktree.Worktree, a, b string) (bool, error) {
	first, err := treeOf(ctx, w, a)
	if err != nil {
		return false, err
	}
	second, err := treeOf(ctx, w, b)
	return first == second, err
}

// BaseTip returns the newest commit of a source branch: the local one's or origin's, if one
// has all of the other. If they have diverged it is the local one's. "" means none.
func (Branches) BaseTip(ctx context.Context, w worktree.Worktree, base string) (string, error) {
	return baseTip(ctx, w, base)
}

func baseTip(ctx context.Context, w worktree.Worktree, base string) (string, error) {
	local, err := commitOf(ctx, w.Folder, headRefs+base)
	if err != nil {
		return "", err
	}
	origin, err := commitOf(ctx, w.Folder, originRefs+base)
	if err != nil || origin == "" || origin == local {
		return local, err
	}
	if local == "" {
		return origin, nil
	}
	if newer, err := isAncestor(ctx, w, local, origin); err != nil || newer {
		return origin, err
	}
	return local, nil
}

func isAncestor(ctx context.Context, w worktree.Worktree, old, young string) (bool, error) {
	_, err := run(ctx, w.Folder, "merge-base", "--is-ancestor", old, young)
	var command *commandError
	if errors.As(err, &command) && command.code == 1 {
		return false, nil
	}
	return err == nil, refused(err)
}

// FetchBase asks origin about a source branch. One that origin does not have is no error.
func (Branches) FetchBase(ctx context.Context, w worktree.Worktree, base string) error {
	return fetchBranch(ctx, w, base)
}

// snapshotOf stages everything in a copy of the index, and returns that with its tree. Every
// file has to be in it, because it is what files are restored from.
func snapshotOf(ctx context.Context, w worktree.Worktree) (index indexCopy, tree string, err error) {
	index, err = stageInCopy(ctx, w)
	if err != nil {
		return index, "", err
	}
	// Again, as stageInCopy does not mind files that cannot be added.
	if err = index.stage(ctx, w); err == nil {
		tree, err = index.call(w, "write-tree").run(ctx)
	}
	if err != nil {
		index.remove()
		var command *commandError
		if errors.As(err, &command) {
			err = stopped(branch.ProblemCarry, "Git cannot read all of your uncommitted changes, so nothing was changed.", command.output)
		}
		return index, "", err
	}
	return index, strings.TrimSpace(tree), nil
}

// PrepareCarry finds out what the files will be when the branch goes from one commit to
// another and uncommitted changes stay on top. It changes no file.
func (Branches) PrepareCarry(ctx context.Context, w worktree.Worktree, from, to string) (c branch.Carry, err error) {
	index, tree, err := snapshotOf(ctx, w)
	if err != nil {
		return c, err
	}
	defer index.remove()
	c = branch.Carry{From: from, To: to}
	if c.Snapshot, err = wrap(ctx, w, tree, "Files before", from); err != nil {
		return c, err
	}
	result, conflicts, err := merge(ctx, w, from, to, c.Snapshot)
	if err != nil {
		return c, err
	}
	if len(conflicts) > 0 {
		return c, stopped(branch.ProblemCarry, "Your uncommitted changes and the new commits change the same lines of "+nameFiles(conflicts)+". Commit them first.", "")
	}
	changes, err := diffTrees(ctx, w, tree, result)
	if err != nil {
		return c, err
	}
	if err := checkWay(ctx, w, tree, changes); err != nil {
		return c, err
	}
	if c.Result, err = wrap(ctx, w, result, "Files after", c.Snapshot, to); err != nil {
		return c, err
	}
	_, err = step(ctx, w, "", "update-ref", carryRefs+w.SessionID, c.Result)
	return c, refused(err)
}

// Carry changes the files and then the branch.
func (Branches) Carry(ctx context.Context, w worktree.Worktree, c branch.Carry) error {
	index, tree, err := snapshotOf(ctx, w)
	if err != nil {
		return err
	}
	defer index.remove()
	before, err := treeOf(ctx, w, c.Snapshot)
	if err != nil {
		return err
	}
	if tree != before {
		return editedMeanwhile("")
	}
	after, err := treeOf(ctx, w, c.Result)
	if err != nil {
		return err
	}
	if err := land(ctx, w, index, tree, after); err != nil {
		return err
	}
	return finishCarry(ctx, w, c, c.From)
}

func editedMeanwhile(output string) error {
	return stopped(branch.ProblemCarry, "A file was edited in the meantime, so nothing was changed. Try again.", output)
}

func finishCarry(ctx context.Context, w worktree.Worktree, c branch.Carry, at string) error {
	if at != c.To {
		if _, err := step(ctx, w, "", "update-ref", "-m", "minke: rewrite", headRefs+w.Branch, c.To, at); err != nil {
			return refused(err)
		}
	}
	if _, err := step(ctx, w, "", "reset", "--mixed", "--quiet"); err != nil {
		return refused(err)
	}
	return dropRef(ctx, w, carryRefs+w.SessionID)
}

func dropRef(ctx context.Context, w worktree.Worktree, ref string) error {
	if commit, err := commitOf(ctx, w.Repository, ref); err != nil || commit == "" {
		return err
	}
	_, err := run(ctx, w.Repository, "update-ref", "-d", ref)
	return refused(err)
}

// FinishCarry goes on with a carry that a crash has cut off, and returns the files that were
// edited since and so stay as they are. It does nothing when the person has gone on
// elsewhere: then landed is false.
func (Branches) FinishCarry(ctx context.Context, w worktree.Worktree, c branch.Carry) (landed bool, left []string, err error) {
	at, on, err := whereIs(ctx, w)
	if err != nil || !on || at != c.From && at != c.To || operationIn(w) {
		return false, nil, err
	}
	if left, err = settle(ctx, w, c.Snapshot, c.Result, false); err != nil {
		return false, nil, err
	}
	return true, left, finishCarry(ctx, w, c, at)
}

// whereIs returns the commit of the branch, and whether it is checked out.
func whereIs(ctx context.Context, w worktree.Worktree) (commit string, on bool, err error) {
	head, err := optional(run(ctx, w.Folder, "symbolic-ref", "--quiet", "HEAD"))
	if err != nil {
		return "", false, err
	}
	commit, err = commitOf(ctx, w.Folder, headRefs+w.Branch)
	return commit, head == headRefs+w.Branch, err
}

// settle lets the files go from one commit's content to another's, wherever each of them is
// on that way: it can be called again after a crash. A file that is neither, because
// somebody has edited it, stays and is returned, unless force is set.
func settle(ctx context.Context, w worktree.Worktree, from, to string, force bool) (left []string, err error) {
	index, current, err := snapshotOf(ctx, w)
	if err != nil {
		return nil, err
	}
	defer index.remove()
	changes, err := diffTrees(ctx, w, from, to)
	if err != nil {
		return nil, err
	}
	edits, err := diffTrees(ctx, w, from, current)
	if err != nil {
		return nil, err
	}
	edited := map[string]treeChange{}
	for _, edit := range edits {
		edited[edit.path] = edit
	}
	var removals, additions strings.Builder
	for _, change := range changes {
		if edit, ok := edited[change.path]; ok && !force {
			if edit.after == change.after {
				continue
			}
			half, err := halfWritten(ctx, w, edit.after, change.after)
			if err != nil {
				return nil, err
			}
			if !half {
				left = append(left, change.path)
				continue
			}
		}
		lines := &additions
		if change.after.isNothing() {
			lines = &removals
		}
		fmt.Fprintf(lines, "%s %s 0\t%s\x00", change.after.mode, change.after.hash, change.path)
	}
	planned := indexCopy{folder: filepath.Join(index.folder, "planned")}
	if err := os.Mkdir(planned.folder, 0o700); err != nil {
		return nil, err
	}
	copied, err := os.OpenFile(planned.file(), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	if err := errors.Join(copyInto(copied, index.file()), copied.Close()); err != nil {
		return nil, err
	}
	update := planned.call(w, "update-index", "-z", "--add", "--replace", "--index-info")
	update.input = removals.String() + additions.String()
	if _, err := update.run(ctx); err != nil {
		return nil, refused(err)
	}
	target, err := planned.call(w, "write-tree").run(ctx)
	if err != nil {
		return nil, refused(err)
	}
	return left, land(ctx, w, index, current, strings.TrimSpace(target))
}

// halfWritten says whether Git was ended while it wrote a file: it deletes the old one, and
// then writes from the start.
func halfWritten(ctx context.Context, w worktree.Worktree, now, after treeEntry) (bool, error) {
	if now.isNothing() {
		return !after.isNothing(), nil
	}
	if after.isNothing() || !now.isFile() || !after.isFile() {
		return false, nil
	}
	var contents [2]string
	for i, entry := range []treeEntry{now, after} {
		out, err := run(ctx, w.Folder, "cat-file", "blob", entry.hash)
		if err != nil {
			return false, refused(err)
		}
		contents[i] = out
	}
	return strings.HasPrefix(contents[1], contents[0]), nil
}

// land changes the files from one tree to another. The index has to hold the first, as the
// files are now.
func land(ctx context.Context, w worktree.Worktree, index indexCopy, from, to string) error {
	if from == to {
		return nil
	}
	changes, err := diffTrees(ctx, w, from, to)
	if err != nil {
		return err
	}
	if err := checkWay(ctx, w, from, changes); err != nil {
		return err
	}
	c := index.call(w, "-c", stepMark(w), "read-tree", "-m", "-u", from, to)
	_, err = c.run(ctx)
	var command *commandError
	if errors.As(err, &command) && (strings.Contains(command.output, "not uptodate") || strings.Contains(command.output, "would be")) {
		return editedMeanwhile(command.output) // Git has looked at all files first.
	}
	return refused(err)
}

// treeEntry is a file in a tree. Without one, everything is zeros.
type treeEntry struct{ mode, hash string }

func (e treeEntry) isNothing() bool { return strings.Trim(e.mode, "0") == "" }
func (e treeEntry) isFile() bool    { return strings.HasPrefix(e.mode, "100") }

type treeChange struct {
	path          string
	before, after treeEntry
}

func diffTrees(ctx context.Context, w worktree.Worktree, from, to string) (changes []treeChange, err error) {
	out, err := run(ctx, w.Folder, "diff-tree", "-r", "-z", "--raw", "--no-renames", "--no-abbrev", from, to)
	if err != nil {
		return nil, refused(err)
	}
	parts := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	for i := 0; i+1 < len(parts); i += 2 {
		fields := strings.Fields(strings.TrimPrefix(parts[i], ":"))
		if len(fields) < 5 {
			return nil, fmt.Errorf("git described a change as %q", parts[i])
		}
		changes = append(changes, treeChange{
			path: parts[i+1], before: treeEntry{fields[0], fields[2]}, after: treeEntry{fields[1], fields[3]},
		})
	}
	return changes, nil
}

// checkWay looks for files that Git ignores where new ones are to go. Git would overwrite
// them without a word. known is the tree of all files that it does not ignore.
func checkWay(ctx context.Context, w worktree.Worktree, known string, changes []treeChange) error {
	var added []string
	for _, change := range changes {
		if change.before.isNothing() {
			added = append(added, change.path)
		}
	}
	if len(added) == 0 {
		return nil
	}
	out, err := run(ctx, w.Folder, "ls-tree", "-r", "-z", "--name-only", known)
	if err != nil {
		return refused(err)
	}
	inTree := map[string]string{} // By the lowercase path: a disk may ignore case.
	for path := range strings.SplitSeq(out, "\x00") {
		inTree[strings.ToLower(path)] = path
	}
	var found []string
	for _, path := range added {
		in, err := ignoredAt(w.Folder, path, inTree)
		if err != nil {
			return err
		}
		if in != "" && !slices.Contains(found, in) {
			found = append(found, in)
		}
	}
	if len(found) == 0 {
		return nil
	}
	return stopped(branch.ProblemCarry, "The new commits have a file at "+nameFiles(found)+", where one is that Git ignores. Move it away first.", "")
}

// ignoredAt returns the file that is in the way of path and that Git does not know.
func ignoredAt(folder, path string, known map[string]string) (string, error) {
	for place := path; place != "."; place = filepath.Dir(place) {
		info, err := os.Lstat(filepath.Join(folder, place))
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
			continue
		}
		if err != nil {
			return "", err
		}
		if !info.IsDir() {
			if _, ok := known[strings.ToLower(filepath.ToSlash(place))]; ok {
				return "", nil
			}
			return place, nil
		}
		if place != path {
			return "", nil // An ordinary folder for it.
		}
		found := ""
		err = filepath.WalkDir(filepath.Join(folder, place), func(at string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			relative, err := filepath.Rel(folder, at)
			if err != nil {
				return err
			}
			if _, ok := known[strings.ToLower(filepath.ToSlash(relative))]; !ok {
				found = relative
				return filepath.SkipAll
			}
			return nil
		})
		return found, err
	}
	return "", nil
}
