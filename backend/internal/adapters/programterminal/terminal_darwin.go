package programterminal

import "golang.org/x/sys/unix"

const getTerminalSettings = unix.TIOCGETA

// dropInput has nothing to do: macOS drops the input itself with the signal.
func dropInput(int) {}
