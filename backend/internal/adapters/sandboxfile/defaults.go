package sandboxfile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	sandboxconfig "github.com/cgund98/minke/backend/internal/domain/sandbox/config"
)

// Defaults is the user's own file. It is not from a repository, so it may be a link, as
// to a folder in which somebody keeps their settings. The link stays when it is written.
type Defaults struct{ path string }

var _ sandboxconfig.DefaultsFile = Defaults{}

// NewDefaults returns the Defaults in the file with this absolute path.
func NewDefaults(path string) Defaults { return Defaults{path: path} }

// Path implements sandboxconfig.DefaultsFile.
func (d Defaults) Path() string { return d.path }

// Read implements sandboxconfig.DefaultsFile.
func (d Defaults) Read() (sandboxconfig.File, error) {
	root, name, err := d.open()
	if errors.Is(err, fs.ErrNotExist) {
		return sandboxconfig.File{}, nil
	}
	if err != nil {
		return sandboxconfig.File{}, err
	}
	defer root.Close() //nolint:errcheck // Nothing was written.
	return readNamed(root, name)
}

// Write implements sandboxconfig.DefaultsFile.
func (d Defaults) Write(expectedRevision string, settings sandboxconfig.Settings) (_ sandboxconfig.File, err error) {
	if err := os.MkdirAll(filepath.Dir(d.path), 0o755); err != nil { //nolint:gosec // It holds no secrets.
		return sandboxconfig.File{}, err
	}
	root, name, err := d.open()
	if err != nil {
		return sandboxconfig.File{}, err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	return writeNamed(root, name, expectedRevision, settings)
}

// open returns the folder of the file, and its name there.
func (d Defaults) open() (*os.Root, string, error) {
	path, err := filepath.EvalSymlinks(d.path)
	if errors.Is(err, fs.ErrNotExist) {
		if _, linkErr := os.Lstat(d.path); linkErr == nil {
			return nil, "", errors.New(d.path + " is a link that leads nowhere")
		}
		path = d.path // There is no file yet.
	} else if err != nil {
		return nil, "", err
	}
	root, err := os.OpenRoot(filepath.Dir(path))
	return root, filepath.Base(path), err
}
