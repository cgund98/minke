package docker

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
	"path"
	"strings"

	"github.com/cgund98/minke/backend/internal/adapters/guest"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

// guestArchive is what a container gets before each start, so that it has the helper of
// the Minke that runs it: the helper, the settings of shells, and a home for the user.
func guestArchive(architecture string, spec home) (io.Reader, error) {
	program, err := guest.Program(architecture)
	if err != nil {
		return nil, err
	}
	var archive bytes.Buffer
	writer := tar.NewWriter(&archive)
	name := strings.TrimPrefix(guest.Command, "/")
	err = errors.Join(
		writer.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: path.Dir(name) + "/", Mode: 0o755}),
		writer.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: name, Mode: 0o755, Size: int64(len(program))}),
	)
	if err == nil {
		_, err = writer.Write(program)
	}
	if err == nil {
		err = writer.WriteHeader(&tar.Header{
			Typeflag: tar.TypeReg, Name: path.Join(path.Dir(name), guest.ShellSettingsName), Mode: 0o644, Size: int64(len(guest.ShellSettings)),
		})
	}
	if err == nil {
		_, err = writer.Write(guest.ShellSettings)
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
