package hostsandbox

import (
	"context"
	"fmt"
	"os"
	"strings"
)

const terminalColumn = "tty"

// terminalID names a terminal as ps does in terminalColumn.
func terminalID(terminal *os.File) (string, error) {
	return strings.TrimPrefix(terminal.Name(), "/dev/"), nil
}

// folderOf returns where a process is now.
func folderOf(_ context.Context, pid int) (string, error) {
	folder, err := os.Readlink(fmt.Sprintf("/proc/%d/cwd", pid))
	return strings.TrimSuffix(folder, " (deleted)"), err
}
