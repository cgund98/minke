package folders

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"syscall"
	"time"

	"github.com/cgund98/minke/backend/internal/domain/attachment"
	"github.com/cgund98/minke/backend/internal/domain/filecontent"
	"github.com/cgund98/minke/backend/internal/domain/picture"
)

const (
	unsentFolder = "uploads"
	sentFolder   = "attachments"
)

// Attachments is the attachment.Disk for this computer. Each attachment is a folder with
// one file, so that the file can keep its name:
//
//	<app path>/sessions/<session>/uploads/<attachment>/<name>
//	<app path>/sessions/<session>/attachments/<attachment>/<name>
type Attachments struct{ appPath string }

var _ attachment.Disk = Attachments{}

// NewAttachments returns Attachments in Minke's own folder.
func NewAttachments(appPath string) Attachments { return Attachments{appPath: appPath} }

// SentFolder is where the attachments are that the agent of a session can see.
func (a Attachments) SentFolder(sessionID string) string {
	return filepath.Join(a.sessionFolder(sessionID), sentFolder)
}

func (a Attachments) sessionFolder(sessionID string) string {
	return filepath.Join(a.appPath, "sessions", sessionID)
}

// open returns a session's folder. An agent may be able to write there, so nothing leads
// out of it.
func (a Attachments) open(sessionID string) (*os.Root, error) {
	return os.OpenRoot(a.sessionFolder(sessionID))
}

// Find returns the attachment, wherever it is.
func (a Attachments) Find(sessionID, id string) (attachment.Attachment, error) {
	root, err := a.open(sessionID)
	if errors.Is(err, fs.ErrNotExist) {
		return attachment.Attachment{}, attachment.ErrNotFound
	}
	if err != nil {
		return attachment.Attachment{}, err
	}
	defer func() { _ = root.Close() }()
	return a.find(root, sessionID, id)
}

func (a Attachments) find(root *os.Root, sessionID, id string) (attachment.Attachment, error) {
	for _, folder := range []string{sentFolder, unsentFolder} {
		entries, err := fs.ReadDir(root.FS(), path.Join(folder, id))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return attachment.Attachment{}, err
		}
		for _, entry := range entries {
			if entry.Type().IsRegular() {
				found := attachment.Attachment{
					ID: id, Name: entry.Name(), Kind: attachment.KindFile,
					Path: filepath.Join(a.SentFolder(sessionID), id, entry.Name()),
				}
				if size, ok := pictureSize(root, path.Join(folder, id, entry.Name())); ok {
					found = found.WithSize(size)
				}
				return found, nil
			}
		}
	}
	return attachment.Attachment{}, attachment.ErrNotFound
}

func pictureSize(root *os.Root, name string) (picture.Size, bool) {
	file, err := openFile(root, name)
	if err != nil {
		return picture.Size{}, false
	}
	defer func() { _ = file.Close() }()
	if info, err := file.Stat(); err != nil || !info.Mode().IsRegular() || info.Size() > picture.MaxBytes {
		return picture.Size{}, false
	}
	return picture.ReadSize(file)
}

// openFound opens the file of an attachment, sent or not.
func (a Attachments) openFound(sessionID, id string) (attachment.Attachment, *os.File, error) {
	root, err := a.open(sessionID)
	if errors.Is(err, fs.ErrNotExist) {
		return attachment.Attachment{}, nil, attachment.ErrNotFound
	}
	if err != nil {
		return attachment.Attachment{}, nil, err
	}
	defer func() { _ = root.Close() }()
	found, err := a.find(root, sessionID, id)
	if err != nil {
		return attachment.Attachment{}, nil, err
	}
	for _, folder := range []string{sentFolder, unsentFolder} {
		file, err := openFile(root, path.Join(folder, id, found.Name))
		if !errors.Is(err, fs.ErrNotExist) {
			return found, file, err
		}
	}
	return attachment.Attachment{}, nil, attachment.ErrNotFound
}

// openFile does not wait at a named pipe, as for files of a worktree.
func openFile(root *os.Root, name string) (*os.File, error) {
	return root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
}

// Read returns the attachment and what it holds.
func (a Attachments) Read(sessionID, id string) (attachment.Attachment, filecontent.Content, error) {
	found, file, err := a.openFound(sessionID, id)
	if err != nil {
		return attachment.Attachment{}, filecontent.Content{}, err
	}
	defer func() { _ = file.Close() }()
	content, err := contentOf(file)
	return found, content, err
}

// ReadPicture reads an image.
func (a Attachments) ReadPicture(sessionID, id string) ([]byte, error) {
	_, file, err := a.openFound(sessionID, id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	content, ok, err := pictureIn(file)
	if err == nil && !ok {
		err = attachment.ErrNotFound
	}
	return content, err
}

// Copy writes into a folder with another name first, so that a copy which was cut off
// never looks complete.
func (a Attachments) Copy(sessionID, id, name string, content io.Reader) (_ attachment.Attachment, err error) {
	if err := os.MkdirAll(a.sessionFolder(sessionID), 0o700); err != nil {
		return attachment.Attachment{}, err
	}
	root, err := a.open(sessionID)
	if err != nil {
		return attachment.Attachment{}, err
	}
	defer func() { _ = root.Close() }()
	partial := path.Join(unsentFolder, id+"."+rand.Text()+".partial")
	if err := root.MkdirAll(partial, 0o700); err != nil {
		return attachment.Attachment{}, err
	}
	defer func() { err = errors.Join(err, root.RemoveAll(partial)) }() // Nothing is there after the rename.
	if err := write(root, path.Join(partial, name), content); err != nil {
		return attachment.Attachment{}, err
	}
	renameErr := root.Rename(partial, path.Join(unsentFolder, id))
	found, err := a.find(root, sessionID, id)
	if errors.Is(err, attachment.ErrNotFound) && renameErr != nil {
		return attachment.Attachment{}, renameErr
	}
	return found, err // Also when another copy with the same ID was faster.
}

func write(root *os.Root, name string, content io.Reader) error {
	file, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o444)
	if err != nil {
		return err
	}
	_, err = io.Copy(file, content)
	if err == nil {
		err = file.Sync() // The message that names it is stored safely too.
	}
	return errors.Join(err, file.Close())
}

// MarkSent moves the attachment to where the agent can see it.
func (a Attachments) MarkSent(sessionID, id string) error {
	root, err := a.open(sessionID)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if err := root.MkdirAll(sentFolder, 0o700); err != nil {
		return err
	}
	unsent, sent := path.Join(unsentFolder, id), path.Join(sentFolder, id)
	if _, err := root.Stat(sent); err == nil {
		return root.RemoveAll(unsent) // A second copy can end after the first was sent.
	}
	err = root.Rename(unsent, sent)
	if errors.Is(err, fs.ErrNotExist) {
		return attachment.ErrNotFound
	}
	return err
}

// DeleteUnsent deletes one that no message names.
func (a Attachments) DeleteUnsent(sessionID, id string) error {
	return a.delete(sessionID, path.Join(unsentFolder, id))
}

// DeleteAll deletes the attachments of a session, and leaves the rest of its folder.
func (a Attachments) DeleteAll(sessionID string) error {
	return a.delete(sessionID, unsentFolder, sentFolder)
}

func (a Attachments) delete(sessionID string, names ...string) error {
	root, err := a.open(sessionID)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	for _, name := range names {
		err = errors.Join(err, root.RemoveAll(name))
	}
	return err
}

// DeleteOldUnsent goes by when a copy was finished, or begun if it never was.
func (a Attachments) DeleteOldUnsent(before time.Time) error {
	sessions, err := os.ReadDir(filepath.Join(a.appPath, "sessions"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var problems error
	for _, session := range sessions {
		if session.IsDir() {
			if err := a.deleteOldUnsentOf(session.Name(), before); err != nil {
				problems = errors.Join(problems, fmt.Errorf("session %s: %w", session.Name(), err))
			}
		}
	}
	return problems
}

func (a Attachments) deleteOldUnsentOf(sessionID string, before time.Time) error {
	root, err := a.open(sessionID)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	entries, err := fs.ReadDir(root.FS(), unsentFolder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	for _, entry := range entries {
		info, infoErr := entry.Info()
		if infoErr != nil {
			err = errors.Join(err, infoErr)
		} else if info.ModTime().Before(before) {
			err = errors.Join(err, root.RemoveAll(path.Join(unsentFolder, entry.Name())))
		}
	}
	return err
}
