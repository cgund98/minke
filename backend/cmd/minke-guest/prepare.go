package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// prepare runs as root, before anything else in a container that has started. Programs
// run with the person's own number, which the image does not know: some refuse to work
// for a user without a name. A new VM has no home yet, and Docker makes the folders of new
// volumes for root.
func prepare(passwd string, uid, gid int, home string, folders []string) error {
	if err := nameUser(passwd, uid, gid, home); err != nil {
		return err
	}
	if err := os.MkdirAll(home, 0o755); err != nil { //nolint:gosec // As homes are.
		return err
	}
	// Only inside the home, also when an agent has put a link there.
	root, err := os.OpenRoot(home)
	if err != nil {
		return err
	}
	defer root.Close() //nolint:errcheck // Nothing was written.
	if err := root.Lchown(".", uid, gid); err != nil {
		return err
	}
	for _, folder := range folders {
		inside, err := filepath.Rel(home, folder)
		if err != nil || !filepath.IsLocal(inside) {
			return fmt.Errorf("%s is not inside %s", folder, home)
		}
		// From the inside out: root has no right to enter a private folder of the user.
		for ; inside != "."; inside = filepath.Dir(inside) {
			err := root.Lchown(inside, uid, gid)
			if errors.Is(err, fs.ErrPermission) {
				break // Behind such a folder. So it was done at an earlier start.
			}
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func nameUser(passwd string, uid, gid int, home string) error {
	content, err := os.ReadFile(passwd) //nolint:gosec // A fixed path.
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for line := range strings.Lines(string(content)) {
		if fields := strings.Split(line, ":"); len(fields) > 2 && fields[2] == strconv.Itoa(uid) {
			return nil
		}
	}
	line := fmt.Sprintf("minke:x:%d:%d::%s:/bin/sh\n", uid, gid, home)
	if len(content) > 0 && content[len(content)-1] != '\n' {
		line = "\n" + line
	}
	file, err := os.OpenFile(passwd, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644) //nolint:gosec // Everybody has to read it.
	if err != nil {
		return err
	}
	_, err = file.WriteString(line)
	return errors.Join(err, file.Close())
}
