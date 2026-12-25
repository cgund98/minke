package config

import (
	"context"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/cgund98/minke/backend/internal/domain/project"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

// ProposedImageArchive is where the instructions put one. Git ignores it there.
const ProposedImageArchive = ".minke/images/agent.tar"

// ImageArchive is a file with an image that the user has built, for VMs.
type ImageArchive struct {
	Path string // Absolute, and without links.
	// ID is that of the image, "sha256:…". The same image in another file has the same one.
	ID        string
	SizeBytes int64
	BuiltAt   time.Time
}

// ImageArchives finds these files.
type ImageArchives interface {
	// Look returns an *InvalidError for a file that is missing or cannot be used, and for one
	// that may not come from the user: it is in Git, or an agent can write it.
	Look(ctx context.Context, projectFolder, name string) (ImageArchive, error)
	// BuildCommand is what the user can run to make one.
	BuildCommand(name string) string
}

func checkImageArchive(name string) error {
	switch {
	case name == "":
		return nil
	case strings.HasPrefix(name, "~"):
		return invalid("image_archive has %q. Use a path that starts at the project, or a full one: ~ is the home in the sandbox here.", name)
	case strings.ContainsRune(name, 0) || path.Clean(name) != name || !filepath.IsAbs(name) && (!filepath.IsLocal(name) || name == "."):
		return invalid("image_archive has %q. Use the path of a file, starting at the project, or a full one.", name)
	}
	return nil
}

// localImage names the image of an archive. The name changes with the image, so all that
// notices another image name notices a new build too.
func localImage(projectID, id string) string {
	return "minke-local/" + strings.ToLower(projectID) + ":" + strings.TrimPrefix(id, "sha256:")[:16]
}

// ForRuntime returns what counts now for a sandbox of this runtime, or with "" for that of a
// new session. A project without a file gets the defaults. For one with a file, it may return
// an *InvalidError or ErrNotApproved.
func (f *Factory) ForRuntime(ctx context.Context, in project.Project, runtime sandbox.RuntimeName) (Config, error) {
	state, err := f.look(ctx, in)
	if err != nil {
		return Config{}, err
	}
	config, err := state.usable()
	if err != nil {
		return Config{}, err
	}
	if runtime == "" {
		runtime = config.Runtime
	}
	return config, state.imageProblem(runtime)
}

// imageProblem says why a sandbox of this runtime has no image, or returns nil.
func (s State) imageProblem(runtime sandbox.RuntimeName) error {
	switch {
	case s.Config.ImageArchive == "":
		return nil
	case runtime == sandbox.RuntimeMicroVM:
		return s.ArchiveProblem
	case runtime == sandbox.RuntimeDocker && s.Settings.Image == nil:
		// It must not silently work in another image than the project wants.
		return invalid("image_archive is only for VMs. Name an image for Docker too.")
	}
	return nil
}

// InRuntime returns the settings as they are for a new session in this runtime, which a
// person has chosen instead of the project's.
func (s State) InRuntime(runtime sandbox.RuntimeName) State {
	if s.Invalid == nil {
		s.Config.Runtime = runtime
	}
	return s
}

// NewSessionProblem says why new sessions cannot start with these settings, or returns nil.
func (s State) NewSessionProblem() error {
	if s.Invalid != nil {
		return s.Invalid
	}
	if !s.Approved {
		return nil // First, people decide whether they want it at all.
	}
	return s.imageProblem(s.Config.Runtime)
}

// BuildCommand is what the user can run to build the archive that the settings name, or one
// in the proposed place.
func (s *Service) BuildCommand(state State) string {
	name := ProposedImageArchive
	if state.Config.ImageArchive != "" {
		name = state.Config.ImageArchive
	}
	return s.factory.archives.BuildCommand(name)
}
