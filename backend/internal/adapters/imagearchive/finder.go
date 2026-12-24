package imagearchive

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	sandboxconfig "github.com/cgund98/minke/backend/internal/domain/sandbox/config"
)

// Finder finds the archives that projects name in their settings.
type Finder struct {
	architecture string
	// isTracked says whether Git has a file of this project.
	isTracked func(ctx context.Context, projectFolder, path string) (bool, error)
}

var _ sandboxconfig.ImageArchives = (*Finder)(nil)

// NewFinder returns a Finder for images of this architecture, in Go's words.
func NewFinder(architecture string, isTracked func(ctx context.Context, projectFolder, path string) (bool, error)) *Finder {
	return &Finder{architecture: architecture, isTracked: isTracked}
}

// BuildCommand implements sandboxconfig.ImageArchives.
func (f *Finder) BuildCommand(name string) string {
	output := "type=docker,dest=" + name
	if strings.ContainsAny(name, " '\"$`\\&;()*?!~#|<>") {
		output = "'" + strings.ReplaceAll(output, "'", `'\''`) + "'"
	}
	return fmt.Sprintf("docker buildx build --platform linux/%s --output %s sandbox", f.architecture, output)
}

// Look implements sandboxconfig.ImageArchives.
func (f *Finder) Look(ctx context.Context, projectFolder, name string) (sandboxconfig.ImageArchive, error) {
	refuse := func(format string, args ...any) (sandboxconfig.ImageArchive, error) {
		return sandboxconfig.ImageArchive{}, &sandboxconfig.InvalidError{Message: fmt.Sprintf(format, args...)}
	}
	named := name
	if !filepath.IsAbs(named) {
		named = filepath.Join(projectFolder, named)
	}
	found, err := filepath.EvalSymlinks(named)
	if errors.Is(err, fs.ErrNotExist) {
		return refuse("there is no image at %s. Build it with: %s", name, f.BuildCommand(name))
	}
	if err != nil {
		return refuse("%s cannot be read: %v.", name, err)
	}
	// An agent writes there. Its own image could take the place of the user's.
	if isInWorktree(found) {
		return refuse("image_archive is in the worktree of a session, where an agent can change it. Keep %s somewhere else.", filepath.Base(name))
	}
	for _, path := range []string{named, found} {
		tracked, err := f.isTracked(ctx, projectFolder, path)
		if err != nil {
			return sandboxconfig.ImageArchive{}, err
		}
		if tracked {
			return refuse("%s is in the project's Git. Take it out: Minke only uses an image that was built on this computer.", name)
		}
	}
	archive, err := Open(found)
	if err != nil {
		return refuse("%s %v.", name, err)
	}
	defer archive.Close() //nolint:errcheck // Nothing was written.
	if archive.Architecture != f.architecture {
		return refuse("the image in %s is for %s, and this computer needs %s. Build it again with --platform linux/%s.",
			name, archive.Architecture, f.architecture, f.architecture)
	}
	return sandboxconfig.ImageArchive{Path: found, ID: archive.ID, SizeBytes: archive.info.Size(), BuiltAt: archive.info.ModTime()}, nil
}

// isInWorktree says whether a file is in a folder that Minke keeps worktrees in. It compares
// folders and not names, since most Macs take .minke/Worktrees for the same one.
func isInWorktree(file string) bool {
	var above []os.FileInfo
	var worktrees []os.FileInfo
	for folder := filepath.Dir(file); ; folder = filepath.Dir(folder) {
		if info, err := os.Stat(folder); err == nil {
			above = append(above, info)
		}
		if info, err := os.Stat(filepath.Join(folder, ".minke", "worktrees")); err == nil {
			worktrees = append(worktrees, info)
		}
		if folder == filepath.Dir(folder) {
			break
		}
	}
	return slices.ContainsFunc(worktrees, func(one os.FileInfo) bool {
		return slices.ContainsFunc(above, func(other os.FileInfo) bool { return os.SameFile(one, other) })
	})
}
