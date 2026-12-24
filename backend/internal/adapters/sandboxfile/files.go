// Package sandboxfile reads and writes the file in which a project says how its
// sandboxes are made, and copies the files that it names.
package sandboxfile

import (
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"syscall"

	sandboxconfig "github.com/cgund98/minke/backend/internal/domain/sandbox/config"
)

// maxFile is far more than any such file needs.
const maxFile = 256 << 10

// Files works on the projects' folders. Everything is opened inside the project only, so
// a link that the repository contains cannot lead to the user's other files.
type Files struct{ logger *slog.Logger }

var _ sandboxconfig.Files = Files{}

// New returns Files.
func New(logger *slog.Logger) Files { return Files{logger: logger} }

// Read implements sandboxconfig.Files.
func (Files) Read(projectFolder string) (sandboxconfig.File, error) {
	root, err := os.OpenRoot(projectFolder)
	if err != nil {
		return sandboxconfig.File{}, err
	}
	defer root.Close() //nolint:errcheck // Nothing was written.
	return readNamed(root, sandboxconfig.FilePath)
}

func readNamed(root *os.Root, name string) (sandboxconfig.File, error) {
	content, err := readFile(root, name)
	if errors.Is(err, fs.ErrNotExist) {
		return sandboxconfig.File{}, nil
	}
	if err != nil {
		return sandboxconfig.File{}, err
	}
	return parse(content)
}

func readFile(root *os.Root, name string) ([]byte, error) {
	file, err := openRegular(root, name)
	if err != nil {
		return nil, err
	}
	defer file.Close() //nolint:errcheck // Nothing was written.
	content, err := io.ReadAll(io.LimitReader(file, maxFile+1))
	if err == nil && len(content) > maxFile {
		err = fmt.Errorf("%s is too large", name)
	}
	return content, err
}

func openRegular(root *os.Root, name string) (*os.File, error) {
	// Without O_NONBLOCK, opening a named pipe would wait for a writer.
	file, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = fmt.Errorf("%s is not a file", name)
	}
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}

func parse(content []byte) (sandboxconfig.File, error) {
	settings, err := decode(content)
	return sandboxconfig.File{
		Exists: true, Revision: fmt.Sprintf("%x", sha256.Sum256(content)), Settings: settings,
	}, err
}

// Write implements sandboxconfig.Files.
func (Files) Write(projectFolder, expectedRevision string, settings sandboxconfig.Settings) (_ sandboxconfig.File, err error) {
	root, err := os.OpenRoot(projectFolder)
	if err != nil {
		return sandboxconfig.File{}, err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	return writeNamed(root, sandboxconfig.FilePath, expectedRevision, settings)
}

func writeNamed(root *os.Root, name, expectedRevision string, settings sandboxconfig.Settings) (sandboxconfig.File, error) {
	content, err := readFile(root, name)
	var before sandboxconfig.File
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return sandboxconfig.File{}, err
	default:
		if before, err = parse(content); err != nil {
			return sandboxconfig.File{}, err
		}
	}
	if before.Revision != expectedRevision {
		return sandboxconfig.File{}, sandboxconfig.ErrChanged
	}
	edited, err := edit(content, before.Settings, settings)
	if err != nil {
		return sandboxconfig.File{}, err
	}
	if len(edited) > maxFile {
		return sandboxconfig.File{}, invalid("these are too many settings.")
	}
	if err := root.MkdirAll(path.Dir(name), 0o755); err != nil {
		return sandboxconfig.File{}, err
	}
	if err := replaceFile(root, name, edited); err != nil {
		return sandboxconfig.File{}, err
	}
	return parse(edited)
}

// replaceFile leaves the old file or the new one after a crash, and never half of one.
func replaceFile(root *os.Root, name string, content []byte) error {
	temporary := name + "." + rand.Text() + ".new"
	file, err := root.OpenFile(temporary, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = file.Write(content)
	if err == nil {
		err = file.Sync()
	}
	if err = errors.Join(err, file.Close()); err == nil {
		err = root.Rename(temporary, name)
	}
	if err != nil {
		return errors.Join(err, root.Remove(temporary))
	}
	return nil
}

// CopyMissing copies files of the project that the worktree does not have. It never
// overwrites one, and leaves out what the project does not have either: not everybody
// who works on it needs an .env.local.
func (f Files) CopyMissing(projectFolder, worktreeFolder string, names []string) (err error) {
	if len(names) == 0 {
		return nil
	}
	from, err := os.OpenRoot(projectFolder)
	if err != nil {
		return err
	}
	defer from.Close() //nolint:errcheck // Nothing was written.
	// The agent can write here, so a link must not lead out of it either.
	to, err := os.OpenRoot(worktreeFolder)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, to.Close()) }()
	for _, name := range names {
		err := copyMissing(from, to, name)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			f.logger.Warn("a file to copy into the worktree is not in the project", "project", projectFolder, "file", name)
		case err != nil:
			return fmt.Errorf("copy %s into the worktree: %w", name, err)
		}
	}
	return nil
}

func copyMissing(from, to *os.Root, name string) error {
	if _, err := to.Lstat(name); err == nil {
		return nil
	}
	source, err := openRegular(from, name)
	if err != nil {
		return err
	}
	defer source.Close() //nolint:errcheck // Nothing was written.
	info, err := source.Stat()
	if err != nil {
		return err
	}
	if err := to.MkdirAll(path.Dir(name), 0o755); err != nil {
		return err
	}
	// Under another name first, or a crash would leave half of it, which then counts as
	// there.
	temporary := name + "." + rand.Text() + ".new"
	target, err := to.OpenFile(temporary, os.O_CREATE|os.O_EXCL|os.O_WRONLY, info.Mode().Perm())
	if err != nil {
		return err
	}
	_, err = io.Copy(target, source)
	if err = errors.Join(err, target.Close()); err == nil {
		err = to.Rename(temporary, name)
	}
	if err != nil {
		return errors.Join(err, to.Remove(temporary))
	}
	return nil
}
