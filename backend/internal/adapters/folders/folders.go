// Package folders looks at the user's folders.
package folders

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/cgund98/minke/backend/internal/domain/project"
)

// Checker is the project.FolderChecker for this computer.
type Checker struct{}

var _ project.FolderChecker = Checker{}

// CheckFolder returns the clean path of a folder that exists.
func (Checker) CheckFolder(path string) (string, error) {
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path = filepath.Join(home, path[1:])
	}
	if !filepath.IsAbs(path) {
		return "", unusable("Enter a full path, starting with / or ~.")
	}
	path = filepath.Clean(path)
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", unusable("There is no folder at %s.", path)
	case err != nil:
		return "", unusable("The folder can't be read: %v.", err)
	case !info.IsDir():
		return "", unusable("%s is not a folder.", path)
	}
	return path, nil
}

func unusable(format string, args ...any) error {
	return &project.UnusableFolderError{Message: fmt.Sprintf(format, args...)}
}
