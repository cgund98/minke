package microsandbox

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/cgund98/minke/backend/internal/adapters/imagearchive"
)

// importImage loads the image in a file under our name for it, which ends with the start of
// the image's ID.
func (r *Runtime) importImage(ctx context.Context, image, path string) error {
	archive, err := imagearchive.Open(path)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	defer archive.Close() //nolint:errcheck // Nothing was written.
	replaced := fmt.Errorf("the image in %s was replaced just now. Send the message again", path)
	if !isNamedAfter(image, archive.ID) {
		return replaced
	}
	r.logger.Info("importing an image for VMs", "image", image, "file", path)
	// msb also takes on the names in the file, and one could be that of Minke's default image.
	// So they are taken out on the way.
	input, output := io.Pipe()
	written := make(chan struct{})
	go func() {
		defer close(written)
		output.CloseWithError(archive.WriteWithoutNames(output))
	}()
	_, err = r.callWithInput(ctx, input, "load", "--quiet", "--tag", image)
	_ = input.Close() // It may have ended before it read everything.
	<-written
	if err != nil {
		return fmt.Errorf("the image in %s could not be imported: %w", path, err)
	}
	loaded, err := r.imageID(ctx, image)
	if err == nil && loaded != archive.ID {
		err = replaced
	}
	if err != nil {
		_, removeErr := r.call(ctx, "image", "remove", "--quiet", "--force", image)
		return errors.Join(err, removeErr)
	}
	return nil
}

func isNamedAfter(image, id string) bool {
	_, tag, _ := strings.Cut(image, ":")
	return tag != "" && strings.HasPrefix(strings.TrimPrefix(id, "sha256:"), tag)
}

// imageID returns the digest of an image's configuration.
func (r *Runtime) imageID(ctx context.Context, image string) (string, error) {
	printed, err := r.call(ctx, "image", "inspect", "--format", "json", image)
	if err != nil {
		return "", err
	}
	var found struct {
		Config struct {
			Digest string `json:"digest"`
		} `json:"config"`
	}
	return found.Config.Digest, readJSON(printed, &found)
}

// removeOldImports removes what the project's file held before. msb refuses while a VM uses
// an image, and a later import tries again.
func (r *Runtime) removeOldImports(ctx context.Context, current string) {
	if !r.imagesInUse.TryLock() {
		return
	}
	defer r.imagesInUse.Unlock()
	project, _, _ := strings.Cut(current, ":")
	printed, err := r.call(ctx, "image", "list", "--format", "json")
	var all []struct {
		Reference string `json:"reference"`
	}
	if err == nil {
		err = readJSON(printed, &all)
	}
	if err != nil {
		r.logger.Warn("could not look for old images of VMs", "error", err)
		return
	}
	for _, image := range all {
		if image.Reference == current || !strings.HasPrefix(image.Reference, project+":") {
			continue
		}
		if _, err := r.call(ctx, "image", "remove", "--quiet", image.Reference); err != nil {
			r.logger.Info("an old image stays for now", "image", image.Reference, "reason", err)
		}
	}
}
