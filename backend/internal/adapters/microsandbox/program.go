package microsandbox

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"
	"time"

	"github.com/cgund98/minke/backend/internal/adapters/guest"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

// version is the only one that this package knows. scripts/fetch-microsandbox.sh has it too,
// and the checksum of the archive. Read the changes before raising it: from 0.9 on, VMs can
// outlive the program that started them.
const version = "0.8.7"

// checksums are of the files in the archive for Macs with Apple's processors. A VM is only as
// good a fence as these two programs.
var checksums = map[string]string{
	"msb":               "5f2392c9ff838fb6df111d9c178592b5362c57eb29401ebdb0f04c6d58fed1ac",
	"libkrunfw.5.dylib": "ffce321daf9a1d17c4d6fe6d54104ccce45815630ae6daa81e281050d8055da7",
}

// maxHomeLength leaves room for the names of sockets, whose paths the system limits to 104
// bytes.
const maxHomeLength = 64

// programFiles checks the two files, and again when one was changed.
type programFiles struct {
	mu      sync.Mutex
	checked map[string]string // By path: size and time of change of a good one.
}

func (p *programFiles) check(folder string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	for name, want := range checksums {
		path := filepath.Join(folder, name)
		info, err := os.Stat(path)
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("microsandbox %s, which runs the VMs, is not on this computer. "+
				"Run 'make microvm-runtime' in Minke's repository", version)
		}
		if err != nil {
			return err
		}
		state := fmt.Sprint(info.Size(), " ", info.ModTime().UnixNano())
		if p.checked[path] == state {
			continue
		}
		sum, err := checksumOf(path)
		if err != nil {
			return err
		}
		if sum != want {
			return fmt.Errorf("%s is not the file that Minke was tested with. Delete %s, and run 'make microvm-runtime' again", path, folder)
		}
		if p.checked == nil {
			p.checked = make(map[string]string)
		}
		p.checked[path] = state
	}
	return nil
}

func checksumOf(path string) (string, error) {
	file, err := os.Open(path) //nolint:gosec // One of the two files.
	if err != nil {
		return "", err
	}
	defer file.Close() //nolint:errcheck // It was read.
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// checkComputer says whether this computer can run VMs.
func checkComputer(system, architecture, home string) error {
	switch {
	case home == "":
		return errors.New("there is no home folder to keep VMs in")
	case system != "darwin":
		// Without a lock on the worktree's .git file, an agent that is root in its VM could have
		// programs run outside of it. Linux has such a lock for root only.
		return errors.New("VMs only work on Macs for now")
	case architecture != "arm64":
		return errors.New("VMs need a Mac with Apple silicon")
	case len(home) > maxHomeLength:
		return fmt.Errorf("the path %s is too long for VMs. Set MINKE_MICROSANDBOX_HOME to a folder with a path of at most %d characters", home, maxHomeLength)
	}
	return nil
}

// Probe implements sandbox.Runtime. There is no daemon to ask. So it checks what can be
// missing, and names the folder with everything in it: another folder has other VMs.
func (r *Runtime) Probe(ctx context.Context) (sandbox.Info, error) {
	instance, err := r.prepareHome()
	if err == nil {
		err = r.endLeftovers(ctx)
	}
	if err != nil {
		return sandbox.Info{}, fmt.Errorf("%w: %w", sandbox.ErrUnavailable, err)
	}
	return sandbox.Info{Name: "microsandbox", Instance: instance}, nil
}

func (r *Runtime) prepareHome() (instance string, err error) {
	if err := r.checkUsable(); err != nil {
		return "", err
	}
	if err := os.MkdirAll(r.home, 0o700); err != nil {
		return "", err
	}
	return instanceIn(filepath.Join(r.home, "instance"))
}

// usable is Runtime.checkUsable, but for tests with a program that stands in for msb.
func (r *Runtime) usable() error {
	if err := checkComputer(goruntime.GOOS, goruntime.GOARCH, r.home); err != nil {
		return err
	}
	return r.files.check(filepath.Dir(r.program))
}

// instanceIn reads the ID in a file, or makes one. All copies of Minke use the same file, so
// the first one to write it wins.
func instanceIn(path string) (string, error) {
	read := func() (string, error) {
		content, err := os.ReadFile(path) //nolint:gosec // Our own.
		if err == nil && strings.TrimSpace(string(content)) == "" {
			err = fmt.Errorf("%s is empty. Delete it", path)
		}
		return strings.TrimSpace(string(content)), err
	}
	found, err := read()
	if !errors.Is(err, fs.ErrNotExist) {
		return found, err
	}
	passing := path + "." + rand.Text()
	err = os.WriteFile(passing, []byte(rand.Text()+"\n"), 0o600)
	if err == nil {
		err = os.Link(passing, path)
	}
	if err != nil && !errors.Is(err, fs.ErrExist) {
		return "", errors.Join(err, removeIfThere(passing))
	}
	if err := os.Remove(passing); err != nil {
		return "", err
	}
	return read()
}

func removeIfThere(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// endLeftovers ends the VMs that an earlier Minke has left, once. They end with it, so there
// should be none.
func (r *Runtime) endLeftovers(ctx context.Context) error {
	r.sweeping.Lock()
	defer r.sweeping.Unlock()
	if r.swept {
		return nil
	}
	names, err := r.list(ctx, r.owner)
	if err != nil {
		return err
	}
	for _, one := range names {
		if one.Status == statusStopped {
			continue
		}
		r.logger.Warn("ending a VM that an earlier Minke has left", "vm", one.Name)
		if err := r.force(ctx, one.Name); err != nil {
			return err
		}
	}
	r.swept = true
	return nil
}

// helperFolder puts this Minke's minke-guest where the VMs see it, and returns the folder.
func (r *Runtime) helperFolder() (string, error) {
	r.helperOnce.Lock()
	defer r.helperOnce.Unlock()
	if r.helperIsThere {
		return r.helper, nil
	}
	program, err := r.guestProgram(goruntime.GOARCH)
	if err != nil {
		return "", err
	}
	// It is root's in a VM, where the person's user has to enter it.
	if err := os.MkdirAll(r.helper, 0o755); err != nil { //nolint:gosec // It has nothing secret.
		return "", err
	}
	if err := os.Chmod(r.helper, 0o755); err != nil { //nolint:gosec // As above, whatever the umask is.
		return "", err
	}
	if err := errors.Join(
		r.putHelperFile("minke-guest", program, 0o755), // Every user in a VM has to run it.
		r.putHelperFile(guest.ShellSettingsName, guest.ShellSettings, 0o644),
	); err != nil {
		return "", err
	}
	if r.helper, err = filepath.EvalSymlinks(r.helper); err != nil { // As resolved does it.
		return "", err
	}
	r.helperIsThere = true
	return r.helper, nil
}

// putHelperFile works by rename: a VM may still use the old file.
func (r *Runtime) putHelperFile(name string, content []byte, mode os.FileMode) error {
	passing := filepath.Join(r.helper, "."+name+"."+rand.Text())
	if err := os.WriteFile(passing, content, mode); err != nil {
		return errors.Join(err, removeIfThere(passing))
	}
	if err := os.Rename(passing, filepath.Join(r.helper, name)); err != nil {
		return errors.Join(err, removeIfThere(passing))
	}
	return nil
}

// parsedTime is zero for what is no time.
func parsedTime(text string) time.Time {
	at, _ := time.Parse(time.RFC3339Nano, text)
	return at
}
