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

	"github.com/cgund98/minke/backend/internal/domain/filecontent"
	"github.com/cgund98/minke/backend/internal/domain/picture"
	"github.com/cgund98/minke/backend/internal/domain/worktreefiles"
)

// binaryCheckBytes is how much of a file Git looks at to tell whether it is binary.
const binaryCheckBytes = 8000

// WorktreeFiles is the worktreefiles.Disk for this computer. os.Root keeps it inside the
// worktree: it refuses "..", and links that lead outside.
type WorktreeFiles struct{}

var _ worktreefiles.Disk = WorktreeFiles{}

// ReadFile returns what is at a path in a worktree.
func (WorktreeFiles) ReadFile(worktreeFolder, path string) (filecontent.Content, error) {
	file, err := open(worktreeFolder, path)
	switch {
	case errors.Is(err, worktreefiles.ErrNoWorktree):
		return filecontent.Content{}, err
	case isMissing(err):
		return filecontent.Content{Kind: filecontent.KindMissing}, nil
	case errors.Is(err, fs.ErrPermission):
		return unreadable("Minke has no permission to read this file."), nil
	case err != nil:
		// What os.Root refuses has no error of its own to compare with.
		return unreadable("This path can't be opened inside the worktree."), nil
	}
	defer func() { _ = file.Close() }()
	return contentOf(file)
}

// ReadPicture returns the bytes of a picture in a worktree.
func (WorktreeFiles) ReadPicture(worktreeFolder, path string) ([]byte, error) {
	file, err := open(worktreeFolder, path)
	if errors.Is(err, worktreefiles.ErrNoWorktree) {
		return nil, err
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", worktreefiles.ErrNoPicture, err)
	}
	defer func() { _ = file.Close() }()
	content, ok, err := pictureIn(file)
	if err == nil && !ok {
		err = worktreefiles.ErrNoPicture
	}
	return content, err
}

// pictureIn returns all of a file if it is a picture that can be shown. It judges what it
// has read, because an agent could change the file meanwhile.
func pictureIn(file *os.File) (_ []byte, ok bool, _ error) {
	if info, err := file.Stat(); err != nil || !info.Mode().IsRegular() || info.Size() > picture.MaxBytes {
		return nil, false, err
	}
	content, err := io.ReadAll(io.LimitReader(file, picture.MaxBytes+1))
	if err != nil || len(content) > picture.MaxBytes {
		return nil, false, err
	}
	_, ok = picture.ReadSize(bytes.NewReader(content))
	if !ok {
		return nil, false, nil
	}
	return content, true, nil
}

// contentOf says what a file holds. The caller closes it.
func contentOf(file *os.File) (filecontent.Content, error) {
	info, err := file.Stat()
	switch {
	case err != nil:
		return filecontent.Content{}, err
	case info.IsDir():
		return unreadable("This is a folder."), nil
	case !info.Mode().IsRegular():
		return unreadable("This is not a regular file."), nil
	}
	if info.Size() <= picture.MaxBytes {
		if size, ok := picture.ReadSize(file); ok {
			stamp := fmt.Sprint(info.Size(), info.ModTime().UnixNano())
			return filecontent.Content{Kind: filecontent.KindImage, Size: size, Stamp: stamp}, nil
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return unreadable("This file can't be read."), nil
		}
	}
	content, err := io.ReadAll(io.LimitReader(file, filecontent.MaxTextBytes+1))
	switch {
	case err != nil:
		return unreadable("This file can't be read."), nil
	case bytes.IndexByte(content[:min(len(content), binaryCheckBytes)], 0) >= 0:
		return filecontent.Content{Kind: filecontent.KindBinary}, nil
	case len(content) > filecontent.MaxTextBytes:
		return filecontent.Content{Kind: filecontent.KindTooLarge}, nil
	}
	return filecontent.Content{Kind: filecontent.KindText, Text: strings.ToValidUTF8(string(content), "\uFFFD")}, nil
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

func unreadable(reason string) filecontent.Content {
	return filecontent.Content{Kind: filecontent.KindUnreadable, Reason: reason}
}
