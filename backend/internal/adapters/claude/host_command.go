package claude

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/cgund98/minke/backend/internal/domain/agent"
	sandboxconfig "github.com/cgund98/minke/backend/internal/domain/sandbox/config"
)

// HostCommand is the CLI for sessions that run directly on this computer. An app that was
// started from Finder has a short PATH, on which the CLI often is not. So the user can say
// where it is, and that counts from the next start of the CLI on.
type HostCommand struct {
	home, otherwise string
	chosen          atomic.Pointer[string]
}

var _ sandboxconfig.HostClaude = (*HostCommand)(nil)

// NewHostCommand returns a HostCommand. otherwise is the name or path of the CLI while the
// user has chosen none. A relative path starts at Minke's own working directory, and not at that
// of a session, where a repository could put a program.
func NewHostCommand(home, otherwise string) *HostCommand {
	if strings.ContainsRune(otherwise, filepath.Separator) {
		if absolute, err := filepath.Abs(otherwise); err == nil {
			otherwise = absolute
		}
	}
	return &HostCommand{home: home, otherwise: otherwise}
}

// Use implements sandboxconfig.HostClaude.
func (c *HostCommand) Use(path string) { c.chosen.Store(&path) }

// Check implements sandboxconfig.HostClaude.
func (c *HostCommand) Check(path string) error { return checkProgram(c.expand(path)) }

// Found implements sandboxconfig.HostClaude.
func (c *HostCommand) Found() string {
	path, err := exec.LookPath(c.otherwise)
	if err != nil {
		return ""
	}
	if absolute, err := filepath.Abs(path); err == nil {
		return absolute
	}
	return path
}

// Program is the name or path to start.
func (c *HostCommand) Program() string {
	if chosen := c.chosen.Load(); chosen != nil {
		return cmp.Or(c.expand(*chosen), c.otherwise)
	}
	return c.otherwise
}

// expand keeps a link as it is: that of a package manager stays right after an update, and
// what it leads to does not.
func (c *HostCommand) expand(path string) string {
	if inside, ok := strings.CutPrefix(path, "~/"); ok {
		return filepath.Join(c.home, inside)
	}
	return path
}

// checkProgram says why a file cannot be started.
func checkProgram(path string) error {
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("there is no file at %s", path)
	case err != nil:
		return fmt.Errorf("%s cannot be read", path)
	case info.IsDir():
		return fmt.Errorf("%s is a folder, not a program", path)
	case info.Mode()&0o111 == 0:
		return fmt.Errorf("%s is not a program that can be started", path)
	}
	return nil
}

// besidePath is for a CLI that is a script: what runs it, such as node, usually is in the
// same folder, and may not be on the PATH either.
func besidePath(program string) []string {
	if !filepath.IsAbs(program) {
		return nil
	}
	return []string{"PATH=" + filepath.Dir(program) + string(os.PathListSeparator) + os.Getenv("PATH")}
}

// checkPath refuses a relative path, such as one that was written into the user's file by hand. It
// would start at the session's folder, so the repository would say what runs.
func (i Installation) checkPath() error {
	program := i.Command[0]
	if i.Isolated || filepath.IsAbs(program) || !strings.ContainsRune(program, filepath.Separator) {
		return nil
	}
	return fmt.Errorf("%w: %s is not a full path", agent.ErrNotInstalled, program)
}

// startError tells a CLI that is not there from other reasons why it did not start. The error
// itself cannot: a missing working directory gives the same one.
func (i Installation) startError(err error) error {
	program := i.Command[0]
	if errors.Is(err, exec.ErrNotFound) {
		return fmt.Errorf("%w: there is no program %q on the PATH", agent.ErrNotInstalled, program)
	}
	if err != nil && !i.Isolated && filepath.IsAbs(program) {
		if reason := checkProgram(program); reason != nil {
			return fmt.Errorf("%w: %w", agent.ErrNotInstalled, reason)
		}
	}
	return err
}
