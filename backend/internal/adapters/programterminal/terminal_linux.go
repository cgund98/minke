package programterminal

import (
	"fmt"

	"golang.org/x/sys/unix"
)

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
