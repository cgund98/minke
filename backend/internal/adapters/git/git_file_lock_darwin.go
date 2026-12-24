package git

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

// immutableFlag is what "chflags uchg" sets, and Finder calls "Locked". Until it is taken
// away, nobody can open the file to write, or rename, replace, or delete it. That goes for the
// programs that share folders with a VM, so also for root inside of one.
const immutableFlag = 0x2

// LockGitFile keeps the .git file of a worktree as it is. It is for sandboxes in which an
// agent can be root, and take a read-only mount away: with another .git file, the next Git
// on this computer would run what the agent wants. It returns a ConditionError when the file
// is missing or not ours.
//
// Nothing may run in the worktree yet. A program that has a file open can still write it when
// it is locked, so a new one takes its place. One that opens the new file before it is locked
// could do the same.
func (g Worktrees) LockGitFile(w worktree.Worktree) error {
	if !pointsTo(w.Folder, w.Registration) {
		return notOurs(w)
	}
	target := readGitFile(w.Folder)
	if _, err := g.UnlockGitFile(w); err != nil { // Or it could not be replaced.
		return err
	}
	file, err := replaceGitFile(w.Folder, target)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	if _, err := setImmutable(file, true); err != nil {
		return err
	}
	// Something else may have taken its place, or changed it, before it was locked.
	locked, err := file.Stat()
	if err != nil {
		return err
	}
	now, err := os.Lstat(filepath.Join(w.Folder, ".git"))
	if err == nil && os.SameFile(locked, now) && pointsTo(w.Folder, w.Registration) {
		return nil
	}
	_, err = setImmutable(file, false)
	return errors.Join(notOurs(w), err)
}

// replaceGitFile puts a new .git file in the place of the old one, and returns it open. It is
// made beside the worktree, where an agent in a sandbox cannot write.
func replaceGitFile(folder, target string) (*os.File, error) {
	// No branch and so no session can have this name.
	passing := filepath.Join(filepath.Dir(folder), "..git-file-"+filepath.Base(folder))
	if err := os.Remove(passing); err != nil && !errors.Is(err, fs.ErrNotExist) { // From a crash.
		return nil, err
	}
	file, err := os.OpenFile(passing, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) //nolint:gosec // As Git does.
	if err != nil {
		return nil, err
	}
	_, err = file.WriteString(gitFilePrefix + target + "\n")
	if err == nil {
		err = os.Rename(passing, filepath.Join(folder, ".git"))
	}
	if err != nil {
		return nil, errors.Join(err, file.Close(), os.Remove(passing))
	}
	return file, nil
}

// UnlockGitFile takes the lock away, which Git needs to remove a worktree. It does nothing
// when there is no lock or no file, and returns whether there was one.
func (Worktrees) UnlockGitFile(w worktree.Worktree) (wasLocked bool, err error) {
	path := filepath.Join(w.Folder, ".git")
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() { // LockGitFile locks no such thing.
		return false, nil
	}
	// It follows no link, and does not wait for a pipe, if one took its place just now.
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0) //nolint:gosec // The worktree's own path.
	if err != nil {
		return false, err
	}
	defer func() { _ = file.Close() }()
	return setImmutable(file, false)
}

func notOurs(w worktree.Worktree) error {
	condition := worktree.ConditionUnrecognized
	if _, err := os.Lstat(filepath.Join(w.Folder, ".git")); errors.Is(err, fs.ErrNotExist) {
		condition = worktree.ConditionDisconnected
	}
	return &worktree.ConditionError{Status: worktree.Status{Condition: condition}}
}

// setImmutable leaves the other flags, and returns whether this one was set before.
func setImmutable(file *os.File, immutable bool) (before bool, err error) {
	var stat syscall.Stat_t
	fd := int(file.Fd()) //nolint:gosec // A descriptor fits.
	if err := syscall.Fstat(fd, &stat); err != nil {
		return false, os.NewSyscallError("fstat", err)
	}
	before = stat.Flags&immutableFlag != 0
	if before == immutable {
		return before, nil
	}
	return before, os.NewSyscallError("fchflags", syscall.Fchflags(fd, int(stat.Flags^immutableFlag)))
}
