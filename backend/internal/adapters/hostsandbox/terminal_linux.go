package hostsandbox

import (
	"context"
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

const terminalColumn = "tty"

const getTerminalSettings = unix.TCGETS

// dropInput removes what was typed and not read. Linux keeps it in two places: on the way to
// the terminal, and in the terminal itself, which only its other end can empty.
func dropInput(fd int) {
	_ = unix.IoctlSetInt(fd, unix.TCFLSH, unix.TCOFLUSH)
	number, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err != nil {
		return
	}
	child, err := unix.Open(fmt.Sprintf("/dev/pts/%d", number), unix.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return
	}
	_ = unix.IoctlSetInt(child, unix.TCFLSH, unix.TCIFLUSH)
	_ = unix.Close(child)
}

// terminalID names a terminal as ps does in terminalColumn.
func terminalID(terminal *os.File) (string, error) {
	return strings.TrimPrefix(terminal.Name(), "/dev/"), nil
}

// folderOf returns where a process is now.
func folderOf(_ context.Context, pid int) (string, error) {
	folder, err := os.Readlink(fmt.Sprintf("/proc/%d/cwd", pid))
	return strings.TrimSuffix(folder, " (deleted)"), err
}
