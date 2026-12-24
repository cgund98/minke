package hostsandbox

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// terminalColumn makes ps print a terminal's device number. Its name would make every
// call much slower, and stopping a sandbox takes many.
const terminalColumn = "tdev"

const getTerminalSettings = unix.TIOCGETA

// dropInput has nothing to do: macOS drops the input itself with the signal.
func dropInput(int) {}

// terminalID names a terminal as ps does in terminalColumn.
func terminalID(terminal *os.File) (string, error) {
	var stat unix.Stat_t
	if err := unix.Stat(terminal.Name(), &stat); err != nil {
		return "", err
	}
	device := uint64(uint32(stat.Rdev)) //nolint:gosec // The bits, not the number.
	return fmt.Sprintf("%d/%d", unix.Major(device), unix.Minor(device)), nil
}

// folderOf returns where a process is now.
func folderOf(ctx context.Context, pid int) (string, error) {
	cmd := exec.CommandContext(ctx, "/usr/sbin/lsof", "-a", "-p", strconv.Itoa(pid), "-d", "cwd", "-Fn")
	cmd.Env = []string{"LC_CTYPE=UTF-8"} // Without it, lsof rewrites every letter that is not ASCII.
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("find the folder of process %d: %w", pid, err)
	}
	// One line each for the process, the kind of file, and the name.
	_, folder, found := strings.Cut(string(out), "\nn")
	if !found {
		return "", fmt.Errorf("process %d has no folder", pid)
	}
	return strings.TrimSuffix(folder, "\n"), nil
}
