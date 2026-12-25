package git

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

// Remove deletes a worktree. It first moves the folder aside, where whatever is left after a
// crash is Minke's to delete. In its own place that could not be told: when Git fails to
// delete one file, it forgets the worktree all the same.
//
// Calling it again goes on with what was cut off.
func (g Worktrees) Remove(ctx context.Context, w worktree.Worktree, force bool) error {
	if samePath(w.Folder, w.Repository) { // These are the user's files, also when Git would let them go.
		return &worktree.RefusedError{Reason: w.Folder + " is the project itself, not a worktree."}
	}
	err := g.moveAside(ctx, w, force)
	if err == nil {
		err = g.unregister(ctx, w)
	}
	if err == nil {
		err = removeTree(ctx, w.AsideFolder())
	}
	// If another folder has taken the old place, that is the one in the way.
	if err != nil && g.Occupied(w.AsideFolder()) && !g.Occupied(w.Folder) {
		return &worktree.LeftoverError{Folder: w.AsideFolder(), Err: err}
	}
	return err
}

// LeaveAside finishes a Remove that has moved the folder aside, but keeps the folder.
func (g Worktrees) LeaveAside(ctx context.Context, w worktree.Worktree) error {
	if !g.Occupied(w.AsideFolder()) {
		return nil // Nothing was touched.
	}
	return g.unregister(ctx, w)
}

func isListed(ctx context.Context, w worktree.Worktree) (folder string, listed bool, err error) {
	all, err := listWorktrees(ctx, w.Repository)
	for _, entry := range all {
		if samePath(entry.folder, w.Folder) {
			return entry.folder, true, nil
		}
	}
	return "", false, err
}

// moveAside does nothing when Git does not know the worktree, or its folder is gone. If it
// refuses, the worktree stays as it was.
func (g Worktrees) moveAside(ctx context.Context, w worktree.Worktree, force bool) error {
	_, listed, err := isListed(ctx, w)
	if err != nil || !listed {
		return err
	}
	g.dropEmpty(w.Folder)
	if g.content(w.Folder) == worktree.ContentNothing {
		return nil
	}
	if target := gitFileTarget(w.Folder); target == "" || !samePath(registeredPlace(target), w.Folder) {
		return &worktree.RefusedError{Reason: "Another folder is at " + w.Folder + ". Move it away first."}
	}
	if !force {
		losses, err := g.CountLosses(ctx, w)
		if err != nil {
			return err
		}
		if losses.Any() {
			return &worktree.LossesError{Losses: losses}
		}
	}
	wasLocked, err := g.UnlockGitFile(w) // Or that file could not be deleted.
	if err != nil {
		return err
	}
	if err := os.Rename(w.Folder, w.AsideFolder()); err != nil {
		if wasLocked {
			err = errors.Join(err, g.LockGitFile(w))
		}
		return err
	}
	return nil
}

// unregister lets Git forget a worktree whose folder is gone, and drops what Minke has kept
// for it in the repository.
func (g Worktrees) unregister(ctx context.Context, w worktree.Worktree) error {
	folder, listed, err := isListed(ctx, w)
	if err != nil {
		return err
	}
	if listed {
		_, _ = run(ctx, w.Repository, "worktree", "unlock", folder) // It may not be locked.
		// It refuses when another folder has taken the place.
		if _, err := run(ctx, w.Repository, "worktree", "remove", "--force", folder); err != nil {
			return refused(err)
		}
	}
	refs, err := setAsideIn(ctx, w)
	if err != nil {
		return err
	}
	for _, ref := range append(refs, carryRefs+w.SessionID, messageRefs+w.SessionID) {
		if err := dropRef(ctx, w, ref); err != nil {
			return err
		}
	}
	return nil
}

// setAsideIn returns the refs of everything that was set aside in a session and is not back.
func setAsideIn(ctx context.Context, w worktree.Worktree) ([]string, error) {
	out, err := run(ctx, w.Repository, "for-each-ref", "--format=%(refname)", setAsideRefs+w.SessionID+"/")
	return strings.Fields(out), refused(err)
}

// CountSetAside counts the changes that only a ref still has. It needs no worktree.
func (Worktrees) CountSetAside(ctx context.Context, w worktree.Worktree) (losses worktree.Losses, err error) {
	ctx, cancel := context.WithTimeout(ctx, statusTimeout)
	defer cancel()
	refs, err := setAsideIn(ctx, w)
	if err != nil {
		return losses, err
	}
	losses.Files, err = countSetAside(ctx, w, refs)
	return losses, err
}

func countSetAside(ctx context.Context, w worktree.Worktree, refs []string) (files int, err error) {
	for _, ref := range refs {
		out, err := run(ctx, w.Repository, "diff-tree", "-r", "-z", "--name-only", "--no-renames", ref+"^", ref)
		if err != nil {
			return files, refused(err)
		}
		files += strings.Count(out, "\x00")
	}
	return files, nil
}

// removeTree is os.RemoveAll that ends soon after ctx does, and that also deletes folders
// without the permission to write. It follows no link.
func removeTree(ctx context.Context, folder string) error {
	root, err := os.OpenRoot(filepath.Dir(folder))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	return removeIn(ctx, root, filepath.Base(folder))
}

func removeIn(ctx context.Context, parent *os.Root, name string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := parent.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var first error
	if info.IsDir() {
		if info.Mode().Perm()&0o700 != 0o700 {
			_ = parent.Chmod(name, 0o700) // What is still in the way, Remove says.
		}
		first = emptyFolder(ctx, parent, name)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err := parent.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) && first == nil {
		first = err
	}
	return first
}

// emptyFolder goes on after a failure, and returns the first.
func emptyFolder(ctx context.Context, parent *os.Root, name string) (first error) {
	folder, err := parent.OpenRoot(name)
	if err != nil {
		return err
	}
	defer func() { _ = folder.Close() }()
	list, err := folder.Open(".")
	if err != nil {
		return err
	}
	names, first := list.Readdirnames(-1)
	_ = list.Close()
	for _, inside := range names {
		if err := removeIn(ctx, folder, inside); err != nil && first == nil {
			first = err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return first
}
