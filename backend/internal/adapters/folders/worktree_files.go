package folders

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"syscall"

	"github.com/cgund98/minke/backend/internal/domain/worktreefiles"
)

// binaryCheckBytes is how much of a file Git looks at to tell whether it is binary.
const binaryCheckBytes = 8000

// WorktreeFiles is the worktreefiles.Disk for this computer. os.Root keeps it inside the
// worktree: it refuses "..", and links that lead outside.
type WorktreeFiles struct{}

var _ worktreefiles.Disk = WorktreeFiles{}

// ReadFile returns what is at a path in a worktree.
func (WorktreeFiles) ReadFile(worktreeFolder, path string) (worktreefiles.File, error) {
	file, err := open(worktreeFolder, path)
	switch {
	case errors.Is(err, worktreefiles.ErrNoWorktree):
		return worktreefiles.File{}, err
	case isMissing(err):
		return worktreefiles.File{Kind: worktreefiles.KindMissing}, nil
	case errors.Is(err, fs.ErrPermission):
		return unreadable("Minke has no permission to read this file."), nil
	case err != nil:
		// What os.Root refuses has no error of its own to compare with.
		return unreadable("This path can't be opened inside the worktree."), nil
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	switch {
	case err != nil:
		return worktreefiles.File{}, err
	case info.IsDir():
		return unreadable("This is a folder."), nil
	case !info.Mode().IsRegular():
		return unreadable("This is not a regular file."), nil
	}
	content, err := io.ReadAll(io.LimitReader(file, worktreefiles.MaxTextBytes+1))
	switch {
	case err != nil:
		return unreadable("This file can't be read."), nil
	case bytes.IndexByte(content[:min(len(content), binaryCheckBytes)], 0) >= 0:
		return worktreefiles.File{Kind: worktreefiles.KindBinary}, nil
	case len(content) > worktreefiles.MaxTextBytes:
		return worktreefiles.File{Kind: worktreefiles.KindTooLarge}, nil
	}
	return worktreefiles.File{Kind: worktreefiles.KindText, Text: strings.ToValidUTF8(string(content), "\uFFFD")}, nil
}

// ReadFolder returns what is in a folder of a worktree, in no order.
func (WorktreeFiles) ReadFolder(worktreeFolder, path string) ([]worktreefiles.Entry, error) {
	if path == "" {
		path = "."
	}
	folder, err := open(worktreeFolder, path)
	if errors.Is(err, worktreefiles.ErrNoWorktree) {
		return nil, err
	}
	if err != nil {
		return nil, nil //nolint:nilerr // It is gone, or not for us to see.
	}
	defer func() { _ = folder.Close() }()
	found, _ := folder.ReadDir(-1) // As much as can be read. A file has nothing.
	entries := make([]worktreefiles.Entry, len(found))
	for i, entry := range found {
		entries[i] = worktreefiles.Entry{Name: entry.Name(), IsFolder: entry.IsDir()}
	}
	return entries, nil
}

func open(worktreeFolder, path string) (*os.File, error) {
	root, err := os.OpenRoot(worktreeFolder)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", worktreefiles.ErrNoWorktree, err)
	}
	defer func() { _ = root.Close() }()
	// Opening a named pipe would otherwise wait until somebody writes to it.
	return root.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
}

// isMissing also knows a path that goes on below a file.
func isMissing(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

func unreadable(reason string) worktreefiles.File {
	return worktreefiles.File{Kind: worktreefiles.KindUnreadable, Reason: reason}
}
