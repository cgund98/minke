package git

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/cgund98/minke/backend/internal/domain/branch"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

// setAsideRefs hold uncommitted changes while a rebase is paused. Each time has a ref of its
// own, as an older one may be the only place of something that could not be put back. Refs
// under refs/worktree/ would not do: git gc deletes what only they hold.
const setAsideRefs = "refs/minke/set-aside/"

// messageRefs keep the commits that only the list of a paused rebase mentions.
const messageRefs = "refs/minke/messages/"

// SetAsideRef returns the name under which SetAside has stored a commit.
func (Branches) SetAsideRef(w worktree.Worktree, setAside string) string {
	return setAsideRefs + w.SessionID + "/" + setAside[:min(12, len(setAside))]
}

// SetAside stores all uncommitted changes in a commit on top of the branch's, also when
// there are none. The files stay for now.
func (b Branches) SetAside(ctx context.Context, w worktree.Worktree) (string, error) {
	index, tree, err := snapshotOf(ctx, w)
	if err != nil {
		return "", err
	}
	defer index.remove()
	head, err := commitOf(ctx, w.Folder, "HEAD")
	if err != nil {
		return "", err
	}
	commit, err := wrap(ctx, w, tree, "Uncommitted changes that Minke has set aside", head)
	if err != nil {
		return "", err
	}
	_, err = step(ctx, w, "", "update-ref", b.SetAsideRef(w, commit), commit)
	return commit, refused(err)
}

// StartRebase takes the uncommitted changes out of the files, and lets Git do a plan that is
// known to conflict. That it stops is no error: PausedAt says where.
func (Branches) StartRebase(ctx context.Context, w worktree.Worktree, setAside, onto string, picks []branch.Pick) error {
	changes, err := diffTrees(ctx, w, "HEAD", onto)
	if err != nil {
		return err
	}
	if err := checkWay(ctx, w, setAside, changes); err != nil {
		return err
	}
	left, err := settle(ctx, w, setAside, "HEAD", false)
	if err != nil {
		return err
	}
	if len(left) > 0 {
		return editedMeanwhile("")
	}
	if _, err := step(ctx, w, "", "reset", "--mixed", "--quiet"); err != nil {
		return refused(err)
	}
	folder, err := os.MkdirTemp("", "minke-rebase-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(folder) }()
	todo, err := todoOf(ctx, w, onto, picks)
	if err != nil {
		return err
	}
	list := filepath.Join(folder, "todo")
	if err := os.WriteFile(list, []byte(todo), 0o600); err != nil {
		return err
	}
	// Git opens the list in an editor. This one puts ours in its place.
	editor := "GIT_SEQUENCE_EDITOR=cp '" + strings.ReplaceAll(list, "'", `'\''`) + "'"
	args := append(quietRebase(), "-i", "--empty=drop", "--no-autosquash", "--no-autostash", "--onto", onto, "HEAD~1")
	_, err = stepWith(ctx, w, "", []string{editor}, args...)
	return pausedOr(w, err)
}

func quietRebase() []string {
	return []string{
		"-c", "core.hooksPath=/dev/null", "-c", "rebase.updateRefs=false", "-c", "rebase.missingCommitsCheck=ignore",
		"-c", "rebase.abbreviateCommands=false", "-c", "commit.status=false", "rebase",
	}
}

// pausedOr is for a rebase that has ended with err. One that Git can go on with is paused.
func pausedOr(w worktree.Worktree, err error) error {
	var command *commandError
	if !errors.As(err, &command) || exists(filepath.Join(w.Registration, "rebase-merge")) {
		if command != nil {
			return nil
		}
		return err
	}
	return stopped(branch.ProblemCommit, "Git could not rebase.", command.output)
}

// todoOf writes a plan as the list of an interactive rebase. A new message comes from an
// empty commit that is folded in.
func todoOf(ctx context.Context, w worktree.Worktree, onto string, picks []branch.Pick) (string, error) {
	var todo strings.Builder
	var messages []string
	tree, err := treeOf(ctx, w, onto)
	if err != nil {
		return "", err
	}
	for _, pick := range picks {
		for i, commit := range pick.Commits {
			command := "pick "
			if i > 0 {
				command = "fixup "
			}
			todo.WriteString(command + commit + "\n")
		}
		message := pick.Message
		if message == (branch.Message{}) {
			if pick.Identity == pick.Commits[0] {
				continue
			}
			old, err := readOldCommit(ctx, w, pick.Identity)
			if err != nil {
				return "", err
			}
			message.Subject, message.Body, _ = strings.Cut(strings.TrimSpace(old.message), "\n")
		}
		empty, err := wrap(ctx, w, tree, strings.TrimSuffix(message.Text(), "\n"), onto)
		if err != nil {
			return "", err
		}
		todo.WriteString("fixup -C " + empty + "\n")
		messages = append(messages, empty)
	}
	if len(messages) == 0 {
		return todo.String(), nil
	}
	holder, err := wrap(ctx, w, tree, "Messages of a paused rebase", messages...)
	if err != nil {
		return "", err
	}
	_, err = step(ctx, w, "", "update-ref", messageRefs+w.SessionID, holder)
	return todo.String(), refused(err)
}

// ContinueRebase takes the files as they are for the result.
func (Branches) ContinueRebase(ctx context.Context, w worktree.Worktree, setAside string) error {
	at, err := commitOf(ctx, w.Folder, "REBASE_HEAD")
	if err != nil {
		return err
	}
	if err := stageResolved(ctx, w, setAside); err != nil {
		return err
	}
	_, err = step(ctx, w, "", append(quietRebase(), "--continue")...)
	var command *commandError
	if !errors.As(err, &command) {
		return err
	}
	now, commitErr := commitOf(ctx, w.Folder, "REBASE_HEAD")
	if commitErr != nil {
		return commitErr
	}
	unmerged, listErr := unmergedIn(ctx, w)
	if listErr != nil {
		return listErr
	}
	if now == at && len(unmerged) == 0 {
		return stopped(branch.ProblemCommit, "Git could not go on with the rebase.", command.output)
	}
	return pausedOr(w, err)
}

// stageResolved stages what git add --all would, except for two things that nobody has
// decided. The rules of the person's .gitignore may not be in force now: they can be in what
// was set aside, or in a commit that comes later. And the folder of a submodule stays at its
// old commit during a rebase, so staging it would take back an update.
func stageResolved(ctx context.Context, w worktree.Worktree, setAside string) error {
	err := changeIndex(w, func(index indexCopy) error {
		unmerged, submodules, err := listUnmerged(ctx, index.call(w))
		if err != nil {
			return err
		}
		out, err := index.call(w, "diff-files", "--name-only", "-z", "--no-renames", "--ignore-submodules=all").run(ctx)
		if err != nil {
			return err
		}
		paths := append(unmerged, splitPaths(out)...)
		if out, err = index.call(w, "ls-files", "--others", "--exclude-standard", "-z").run(ctx); err != nil {
			return err
		}
		added := slices.DeleteFunc(splitPaths(out), func(path string) bool {
			return strings.HasSuffix(path, "/") // That is another repository.
		})
		ignored, err := ignoredBy(ctx, w, setAside, added)
		if err != nil {
			return err
		}
		for _, path := range added {
			if !ignored[path] {
				paths = append(paths, path)
			}
		}
		// Git asks a submodule that it does not know yet only for its commit: see nested.go.
		var checkedOut []gitlink
		for _, link := range submodules {
			if exists(filepath.Join(w.Folder, link.path, ".git")) {
				checkedOut = append(checkedOut, link)
			} else if exists(filepath.Join(w.Folder, link.path)) {
				paths = slices.DeleteFunc(paths, func(path string) bool { return path == link.path }) // Still open.
			}
		}
		if err := index.setGitlinks(ctx, w, checkedOut, false); err != nil || len(paths) == 0 {
			return err
		}
		add := index.call(w, "--literal-pathspecs", "add", "--all", "--pathspec-from-file=-", "--pathspec-file-nul")
		add.input = strings.Join(paths, "\x00") + "\x00"
		_, err = add.run(ctx)
		return err
	})
	return commitProblem(err, true)
}

// splitPaths reads a list that Git has ended with -z.
func splitPaths(out string) []string {
	return strings.FieldsFunc(out, func(r rune) bool { return r == 0 })
}

// listUnmerged returns the paths with a conflict, and which of them are submodules. It looks
// only in the index. at is a call of Git without arguments.
func listUnmerged(ctx context.Context, at call) (paths []string, submodules []gitlink, err error) {
	at.args = []string{"ls-files", "--unmerged", "-z"}
	out, err := at.run(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, entry := range splitPaths(out) {
		about, path, _ := strings.Cut(entry, "\t")
		if !slices.Contains(paths, path) {
			paths = append(paths, path)
		}
		fields := strings.Fields(about)
		if fields[0] == gitlinkMode && !slices.ContainsFunc(submodules, func(link gitlink) bool { return link.path == path }) {
			submodules = append(submodules, gitlink{path: path, commit: fields[1]})
		}
	}
	return paths, submodules, nil
}

// ignoredBy says which paths the .gitignore files of a commit ignore, whatever is checked out.
// They go into an empty folder, which stands in for the worktree.
func ignoredBy(ctx context.Context, w worktree.Worktree, commit string, paths []string) (map[string]bool, error) {
	if len(paths) == 0 {
		return nil, nil //nolint:nilnil // None is an answer.
	}
	out, err := run(ctx, w.Folder, "ls-tree", "-r", "-z", "--full-tree", "--name-only", commit)
	if err != nil {
		return nil, refused(err)
	}
	folder, err := os.MkdirTemp("", "minke-ignore-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(folder) }()
	for path := range strings.SplitSeq(out, "\x00") {
		if filepath.Base(path) != ".gitignore" {
			continue
		}
		rules, err := run(ctx, w.Folder, "cat-file", "blob", commit+":"+path)
		if err != nil {
			return nil, refused(err)
		}
		if err := os.MkdirAll(filepath.Join(folder, filepath.Dir(path)), 0o700); err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(folder, path), []byte(rules), 0o600); err != nil {
			return nil, err
		}
	}
	out, err = call{
		folder: folder, args: []string{"check-ignore", "--no-index", "-z", "--stdin"}, input: strings.Join(paths, "\x00") + "\x00",
		env: []string{"GIT_DIR=" + w.Registration, "GIT_WORK_TREE=" + folder},
	}.run(ctx)
	var command *commandError
	if err != nil && (!errors.As(err, &command) || command.code != 1) { // 1 means none.
		return nil, refused(err)
	}
	ignored := map[string]bool{}
	for path := range strings.SplitSeq(out, "\x00") {
		ignored[path] = true
	}
	return ignored, nil
}

// CancelRebase ends a rebase that began at head, if it still runs, and puts back what was
// set aside. It can be called again after a crash. Files that somebody has written since stay
// and are returned, unless overwrite is set.
func (Branches) CancelRebase(ctx context.Context, w worktree.Worktree, head, setAside string, overwrite bool) (left []string, err error) {
	if rebaseFrom(w, head) {
		if _, err := step(ctx, w, "", append(quietRebase(), "--abort")...); err != nil {
			return nil, refused(err)
		}
	}
	if setAside == "" {
		return nil, nil
	}
	if left, err = settle(ctx, w, setAside+"^", setAside, overwrite); err != nil {
		return nil, err
	}
	_, err = step(ctx, w, "", "reset", "--mixed", "--quiet")
	return left, refused(err)
}

func rebaseFrom(w worktree.Worktree, head string) bool {
	content, err := os.ReadFile(filepath.Join(w.Registration, "rebase-merge", "orig-head")) //nolint:gosec // Git's own file.
	return err == nil && head != "" && strings.TrimSpace(string(content)) == head
}

// PutBack puts what was set aside on top of a rebase that is done.
func (Branches) PutBack(ctx context.Context, w worktree.Worktree, setAside string) (back branch.PutBack, err error) {
	result, conflicts, err := merge(ctx, w, setAside+"^", "HEAD", setAside)
	if err != nil {
		return back, err
	}
	var entries strings.Builder
	for _, path := range conflicts {
		var found [3]treeEntry
		for i, tree := range []string{result, setAside + "^", setAside} {
			if found[i], err = entryAt(ctx, w, tree, path); err != nil {
				return back, err
			}
		}
		merged, before, mine := found[0], found[1], found[2]
		marked := false
		if merged.isFile() {
			content, err := run(ctx, w.Folder, "cat-file", "blob", merged.hash)
			if err != nil {
				return back, refused(err)
			}
			marked = markers.MatchString(content)
		}
		if marked || before.isNothing() && mine.isNothing() { // Git may have made up a name.
			back.Conflicts = append(back.Conflicts, path)
			continue
		}
		// Git has taken one side, such as of a binary file. The other one is in the commit.
		back.Mine = append(back.Mine, path)
		if mine.isNothing() {
			mine = treeEntry{mode: "0", hash: strings.Repeat("0", len(before.hash))}
		}
		entries.WriteString(mine.mode + " " + mine.hash + " 0\t" + path + "\x00")
	}
	if entries.Len() > 0 {
		if result, err = treeWith(ctx, w, result, entries.String()); err != nil {
			return back, err
		}
	}
	back.Left, err = settle(ctx, w, "HEAD", result, false)
	return back, err
}

func entryAt(ctx context.Context, w worktree.Worktree, tree, path string) (treeEntry, error) {
	out, err := run(ctx, w.Folder, "--literal-pathspecs", "ls-tree", "-z", "--full-tree", tree, "--", path)
	fields := strings.Fields(out)
	if err != nil || len(fields) < 3 || fields[1] == "tree" {
		return treeEntry{}, refused(err)
	}
	return treeEntry{mode: fields[0], hash: fields[2]}, nil
}

// treeWith returns a tree in which some entries are others, in the form of update-index.
func treeWith(ctx context.Context, w worktree.Worktree, tree, entries string) (string, error) {
	folder, err := os.MkdirTemp("", "minke-index-")
	if err != nil {
		return "", err
	}
	index := indexCopy{folder: folder}
	defer index.remove()
	if _, err := index.call(w, "read-tree", tree).run(ctx); err != nil {
		return "", refused(err)
	}
	update := index.call(w, "update-index", "-z", "--add", "--replace", "--index-info")
	update.input = entries
	if _, err := update.run(ctx); err != nil {
		return "", refused(err)
	}
	out, err := index.call(w, "write-tree").run(ctx)
	return strings.TrimSpace(out), refused(err)
}

// ForgetSetAside deletes what was set aside, once it is back.
func (b Branches) ForgetSetAside(ctx context.Context, w worktree.Worktree, setAside string) error {
	return errors.Join(dropRef(ctx, w, b.SetAsideRef(w, setAside)), dropRef(ctx, w, messageRefs+w.SessionID))
}

// PausedAt says where a rebase that began at head has stopped, or nil when none is under
// way. Files that had a conflict before are looked at too, as they may be staged by now.
func (Branches) PausedAt(ctx context.Context, w worktree.Worktree, head string, before []branch.ConflictFile) (*branch.PausedAt, error) {
	if !rebaseFrom(w, head) {
		return nil, nil //nolint:nilnil // None is an answer.
	}
	commit, err := commitOf(ctx, w.Folder, "REBASE_HEAD")
	if err != nil {
		return nil, err
	}
	at := &branch.PausedAt{Commit: commit}
	for _, list := range []struct {
		name string
		done bool
	}{{"done", true}, {"git-rebase-todo", false}} {
		content, err := os.ReadFile(filepath.Join(w.Registration, "rebase-merge", list.name)) //nolint:gosec // Git's own file.
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		picks := len(pickLine.FindAllString(string(content), -1))
		at.Total += picks
		if list.done {
			at.Number = picks
		}
	}
	paths, err := unmergedIn(ctx, w)
	if err != nil {
		return nil, err
	}
	at.Unmerged = paths
	for _, file := range before {
		if !slices.Contains(paths, file.Path) {
			paths = append(paths, file.Path)
		}
	}
	for _, path := range paths {
		file, err := readConflictFile(w, path)
		if err != nil {
			return nil, err
		}
		at.Files = append(at.Files, file)
	}
	return at, nil
}

var (
	pickLine = regexp.MustCompile(`(?m)^(pick|p) `)
	markers  = regexp.MustCompile(`(?m)^(<<<<<<<|>>>>>>>)( |\r?$)`)
)

func unmergedIn(ctx context.Context, w worktree.Worktree) ([]string, error) {
	paths, _, err := listUnmerged(ctx, call{folder: w.Folder})
	return paths, refused(err)
}

func readConflictFile(w worktree.Worktree, path string) (branch.ConflictFile, error) {
	file := branch.ConflictFile{Path: path}
	info, err := os.Lstat(filepath.Join(w.Folder, path))
	if errors.Is(err, fs.ErrNotExist) || err == nil && !info.Mode().IsRegular() {
		return file, nil
	}
	if err != nil {
		return file, err
	}
	content, err := os.ReadFile(filepath.Join(w.Folder, path)) //nolint:gosec // A file of the worktree, and no link.
	if err != nil {
		return file, err
	}
	sum := sha256.Sum256(content)
	file.Hash, file.Marked = hex.EncodeToString(sum[:]), markers.Match(content)
	return file, nil
}
