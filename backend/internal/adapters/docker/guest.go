package docker

import (
	"archive/tar"
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"

	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

// GuestCommand is Minke's helper, as a container sees it.
const GuestCommand = "/run/minke/minke-guest"

// guests holds minke-guest for each architecture, built by scripts/build-guest.sh. Git
// has only the folder.
//
//go:embed all:guest
var guests embed.FS

// shellSettings are for the shells that people open. minke-guest expects them beside it.
//
//go:embed shell.bashrc
var shellSettings []byte

// guestArchive is what a container gets before each start, so that it has the helper of
// the Minke that runs it: the helper, the settings of shells, and a home for the user.
func guestArchive(architecture string, spec home) (io.Reader, error) {
	program, err := guests.ReadFile("guest/minke-guest-" + architecture)
	if err != nil {
		return nil, fmt.Errorf("this build of Minke has no minke-guest for %s images: run 'make guest' and build it again", architecture)
	}
	var archive bytes.Buffer
	writer := tar.NewWriter(&archive)
	name := strings.TrimPrefix(GuestCommand, "/")
	err = errors.Join(
		writer.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: path.Dir(name) + "/", Mode: 0o755}),
		writer.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: name, Mode: 0o755, Size: int64(len(program))}),
	)
	if err == nil {
		_, err = writer.Write(program)
	}
	if err == nil {
		err = writer.WriteHeader(&tar.Header{
			Typeflag: tar.TypeReg, Name: path.Join(path.Dir(name), "shell.bashrc"), Mode: 0o644, Size: int64(len(shellSettings)),
		})
	}
	if err == nil {
		_, err = writer.Write(shellSettings)
	}
	return &archive, errors.Join(err,
		writer.WriteHeader(&tar.Header{
			Typeflag: tar.TypeDir, Name: strings.TrimPrefix(spec.folder, "/") + "/", Mode: 0o755, Uid: spec.user.UID, Gid: spec.user.GID,
		}),
		writer.Close())
}

type home struct {
	folder string
	user   sandbox.User
}
