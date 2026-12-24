package git

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/cgund98/minke/backend/internal/domain/branch"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

// An agent can write anywhere in its worktree, and so also make a repository inside of
// it. The settings of a repository name programs, which Git starts when it looks for
// changes there. So the user's Git must never enter one: it would run them outside of the
// sandbox. Looking first and then calling Git is no way, because the agent may still work.
//
// Git enters a folder for which the index has a gitlink, which is the commit of another
// repository. The index is in the project's .git, where an agent in a container cannot
// write. So what the index says is safe to go by.

// gitlink is the index entry of a submodule, or of a repository that was just added.
type gitlink struct{ path, commit string }

const gitlinkMode = "160000"

// listGitlinks returns the gitlinks in an index, and the paths of all entries. at is a
// call of Git without arguments.
func listGitlinks(ctx context.Context, at call) (links []gitlink, paths map[string]bool, err error) {
	at.args = []string{"ls-files", "--stage", "-z"}
	out, err := at.run(ctx)
	if err != nil {
		return nil, nil, err
	}
	paths = map[string]bool{}
	for entry := range strings.SplitSeq(strings.TrimSuffix(out, "\x00"), "\x00") {
		about, path, _ := strings.Cut(entry, "\t")
		fields := strings.Fields(about)
		if len(fields) == 3 && fields[0] == gitlinkMode && !paths[path] {
			links = append(links, gitlink{path: path, commit: fields[1]})
		}
		paths[path] = true
	}
	return links, paths, nil
}

// stage puts every change into the index, as git add --all does, and enters no other
// repository. Git does not enter one that is new to the index, and only asks which commit
// it is at. So the gitlinks are taken out first, and Git adds them again.
func (i indexCopy) stage(ctx context.Context, w worktree.Worktree, options ...string) error {
	links, _, err := listGitlinks(ctx, i.call(w))
	if err != nil {
		return err
	}
	var out []gitlink
	paths := []string{"."}
	for _, link := range links {
		folder := filepath.Join(w.Folder, link.path)
		if info, err := os.Lstat(folder); err == nil && info.IsDir() && !exists(filepath.Join(folder, ".git")) {
			// A submodule that is not checked out. Git would add what is in the folder.
			paths = append(paths, ":(exclude,literal)"+link.path)
			continue
		}
		out = append(out, link)
	}
	if err := i.setGitlinks(ctx, w, out, false); err != nil {
		return err
	}
	add := i.call(w, append([]string{"add", "--all"}, options...)...)
	if len(paths) > 1 {
		add.args = append(add.args, "--pathspec-from-file=-", "--pathspec-file-nul")
		add.input = strings.Join(paths, "\x00")
	}
	_, addErr := add.run(ctx)
	if len(out) == 0 || addErr != nil && !isRefusal(addErr) {
		return addErr
	}
	// One that Git did not add is still there, such as one that is ignored.
	_, now, err := listGitlinks(ctx, i.call(w))
	if err != nil {
		return err
	}
	return errors.Join(i.setGitlinks(ctx, w, slices.DeleteFunc(out, func(link gitlink) bool {
		info, err := os.Lstat(filepath.Join(w.Folder, link.path))
		return err != nil || !info.IsDir() || inTheWay(now, link.path)
	}), true), addErr)
}

// inTheWay says whether the index has something at a path, inside of it, or above it.
func inTheWay(paths map[string]bool, path string) bool {
	for above := path; above != "."; above = filepath.Dir(above) {
		if paths[above] {
			return true
		}
	}
	for other := range paths {
		if strings.HasPrefix(other, path+"/") {
			return true
		}
	}
	return false
}

// setGitlinks puts gitlinks into the index, or takes them out.
func (i indexCopy) setGitlinks(ctx context.Context, w worktree.Worktree, links []gitlink, present bool) error {
	if len(links) == 0 {
		return nil
	}
	var input strings.Builder
	for _, link := range links {
		if present {
			input.WriteString(gitlinkMode + " " + link.commit + "\t" + link.path + "\x00")
		} else {
			input.WriteString("0 " + strings.Repeat("0", len(link.commit)) + "\t" + link.path + "\x00")
		}
	}
	update := i.call(w, "update-index", "-z", "--index-info")
	update.input = input.String()
	_, err := update.run(ctx)
	return err
}

// stageForCommit stages everything in the worktree's own index.
func stageForCommit(ctx context.Context, w worktree.Worktree) error {
	return changeIndex(w, func(index indexCopy) error { return index.stage(ctx, w) })
}

// changeIndex changes the worktree's own index. It takes the lock that Git itself takes, so
// no other Git writes meanwhile, and nobody sees half of it.
func changeIndex(w worktree.Worktree, change func(indexCopy) error) (err error) {
	index := filepath.Join(w.Registration, "index")
	lock, err := os.OpenFile(index+".lock", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) //nolint:gosec // As Git does.
	if errors.Is(err, fs.ErrExist) {
		return stopped(branch.ProblemCommit, "Git could not commit.",
			"Another Git is at work in this worktree, or has ended without cleaning up: "+index+".lock exists.")
	}
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, lock.Close())
		if err != nil {
			_ = os.Remove(index + ".lock")
			return
		}
		err = os.Rename(index+".lock", index)
	}()
	staged, err := copyIndex(w)
	if err != nil {
		return err
	}
	defer staged.remove()
	if err := change(staged); err != nil {
		return err
	}
	return copyInto(lock, staged.file())
}

// changedSubmodules returns the paths of the submodules that are checked out and have
// changes in them. at is a call in a repository without
// arguments, and modules the folder with the repositories of its submodules.
func changedSubmodules(ctx context.Context, at call, modules string) (changed []string, err error) {
	links, _, err := listGitlinks(ctx, at)
	if err != nil {
		return nil, err
	}
	for _, link := range links {
		folder := filepath.Join(at.folder, link.path)
		if !exists(filepath.Join(folder, ".git")) {
			continue
		}
		repository := submoduleRepository(folder, modules)
		if repository == "" { // It may be an agent's. Nobody can tell what is in it.
			changed = append(changed, link.path)
			continue
		}
		// Named here, so that Git does not read .git again.
		inside := call{folder: folder, env: []string{"GIT_DIR=" + repository, "GIT_WORK_TREE=" + folder}}
		files, err := changedFiles(ctx, inside)
		if err != nil {
			return nil, err
		}
		deeper, err := changedSubmodules(ctx, inside, modules)
		if err != nil {
			return nil, err
		}
		if len(files)+len(deeper) > 0 {
			changed = append(changed, link.path)
		}
	}
	return changed, nil
}

// submoduleRepository returns the repository of a submodule if it is where Git keeps
// them, in the worktree's registration, and else "". An agent in a container cannot write
// there.
func submoduleRepository(folder, modules string) string {
	file := filepath.Join(folder, ".git")
	if info, err := os.Lstat(file); err != nil || !info.Mode().IsRegular() || info.Size() > 4096 {
		return ""
	}
	content, err := os.ReadFile(file) //nolint:gosec // Its size is known, and only a path is taken from it.
	if err != nil {
		return ""
	}
	place, ok := strings.CutPrefix(strings.TrimSpace(string(content)), "gitdir: ")
	if !ok {
		return ""
	}
	if !filepath.IsAbs(place) {
		place = filepath.Join(folder, place)
	}
	place, err = filepath.EvalSymlinks(place)
	if err != nil {
		return ""
	}
	modules, err = filepath.EvalSymlinks(modules)
	if err != nil || !strings.HasPrefix(place, modules+string(filepath.Separator)) {
		return ""
	}
	return place
}

// changedFiles returns what git status says about each file. Of a submodule it only sees
// that another commit is checked out.
func changedFiles(ctx context.Context, at call) (map[string]string, error) {
	at.args = []string{"status", "--porcelain", "-z", "--no-renames", "--untracked-files=all", "--ignore-submodules=dirty"}
	out, err := at.run(ctx)
	if err != nil {
		return nil, err
	}
	files := map[string]string{}
	for entry := range strings.SplitSeq(out, "\x00") {
		if len(entry) > 3 {
			files[entry[3:]] = entry[:2]
		}
	}
	return files, nil
}

// CountLosses reads the worktree, which has to be connected.
func (Worktrees) CountLosses(ctx context.Context, w worktree.Worktree) (losses worktree.Losses, err error) {
	ctx, cancel := context.WithTimeout(ctx, statusTimeout)
	defer cancel()
	modules := filepath.Join(w.Registration, "modules")
	files, err := changedFiles(ctx, call{folder: w.Folder})
	if err != nil {
		return losses, refused(err)
	}
	submodules, err := changedSubmodules(ctx, call{folder: w.Folder}, modules)
	if err != nil {
		return losses, refused(err)
	}
	for _, path := range submodules {
		files[path] = " M"
	}
	losses.Files = len(files)
	losses.OnlyDeletions = len(files) > 0 && !slices.ContainsFunc(slices.Collect(maps.Values(files)), func(state string) bool { return state != " D" })
	// Also when no rebase is paused any more: then they are what could not be put back.
	setAside, err := setAsideIn(ctx, w)
	if err != nil {
		return losses, err
	}
	for _, ref := range setAside {
		changes, err := diffTrees(ctx, w, ref+"^", ref)
		if err != nil {
			return losses, err
		}
		losses.Files += len(changes)
		losses.OnlyDeletions = losses.OnlyDeletions && len(changes) == 0
	}
	tip := "HEAD"
	if len(setAside) > 0 && operationIn(w) {
		tip = headRefs + w.Branch // What the paused rebase has made are copies.
	}
	out, err := run(ctx, w.Folder, "rev-list", "--count", tip, "--not", "--branches", "--tags", "--remotes")
	if err != nil {
		return losses, refused(err)
	}
	if losses.Commits, err = strconv.Atoi(strings.TrimSpace(out)); err != nil {
		return losses, err
	}
	inside, err := countSubmoduleCommits(ctx, modules)
	losses.Commits += inside
	return losses, err
}

// countSubmoduleCommits counts what only the submodules here hold. Their repositories are
// in the registration, so their branches go with the worktree.
func countSubmoduleCommits(ctx context.Context, modules string) (count int, err error) {
	err = filepath.WalkDir(modules, func(path string, entry fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			return nil
		}
		if entry.Name() == "objects" || entry.Name() == "refs" || entry.Name() == "logs" {
			return filepath.SkipDir
		}
		if !exists(filepath.Join(path, "HEAD")) || !exists(filepath.Join(path, "objects")) {
			return nil
		}
		at := call{folder: path, env: []string{"GIT_DIR=" + path}, args: []string{"rev-list", "--count", "--all", "--not", "--remotes", "--tags"}}
		out, err := at.run(ctx)
		if err != nil {
			return refused(err)
		}
		commits, err := strconv.Atoi(strings.TrimSpace(out))
		count += commits
		return err
	})
	return count, err
}

// anyGitlinks looks in the index and in commits.
func anyGitlinks(ctx context.Context, w worktree.Worktree, commits []string) (bool, error) {
	links, _, err := listGitlinks(ctx, call{folder: w.Folder})
	if err != nil || len(links) > 0 {
		return len(links) > 0, err
	}
	for _, commit := range commits {
		out, err := run(ctx, w.Folder, "ls-tree", "-r", "-z", commit)
		if err != nil || strings.HasPrefix(out, gitlinkMode+" ") || strings.Contains(out, "\x00"+gitlinkMode+" ") {
			return err == nil, err
		}
	}
	return false, nil
}
