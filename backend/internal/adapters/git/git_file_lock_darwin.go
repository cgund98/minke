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
// away, nobody can write, rename, replace, or delete the file. That goes for the programs
// that share folders with a VM, so also for root inside of one.
const immutableFlag = 0x2

// LockGitFile keeps the .git file of a worktree as it is. It is for sandboxes in which an
// agent can be root, and take a read-only mount away: with another .git file, the next Git
// on this computer would run what the agent wants. It returns a ConditionError when the file
// is missing or not ours.
//
// It locks first and then looks, so that nobody can change the file in between.
func (Worktrees) LockGitFile(w worktree.Worktree) error {
	file, err := openGitFile(w.Folder)
	if err != nil {
		return notOurs(w, err)
	}
	defer func() { _ = file.Close() }()
	before, err := setImmutable(file, true)
	if err != nil {
		return err
	}
	opened, err := file.Stat()
	if err != nil {
		return err
	}
	// Another file may have taken its place since it was opened.
	now, err := os.Lstat(file.Name())
	if err == nil && os.SameFile(opened, now) && pointsTo(w.Folder, w.Registration) {
		return nil
	}
	if !before {
		_, err = setImmutable(file, false)
	}
	return errors.Join(notOurs(w, fs.ErrNotExist), err)
}

// UnlockGitFile takes the lock away, which Git needs to remove a worktree. It does nothing
// when there is no lock or no file, and returns whether there was one.
func (Worktrees) UnlockGitFile(w worktree.Worktree) (wasLocked bool, err error) {
	file, err := openGitFile(w.Folder)
	if err != nil {
		return false, nil //nolint:nilerr // LockGitFile locks nothing that cannot be opened.
	}
	defer func() { _ = file.Close() }()
	return setImmutable(file, false)
}

// openGitFile follows no link, and does not wait for a pipe.
func openGitFile(folder string) (*os.File, error) {
	return os.OpenFile(filepath.Join(folder, ".git"), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0) //nolint:gosec // The worktree's own path.
}

func notOurs(w worktree.Worktree, err error) error {
	if errors.Is(err, fs.ErrPermission) {
		return err
	}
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
