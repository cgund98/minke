// Package programterminal gives a program a terminal of its own. It is for programs on this
// computer, and for minke-guest, which does the same in a VM.
package programterminal

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

// ErrNotRead means that a program does not read what is typed. The rest is dropped.
var ErrNotRead = errors.New("the program does not read what is typed")

// Terminal is Minke's end of a terminal: it types with Write, and Read returns what
// programs print.
type Terminal struct{ file *os.File }

// Open makes a terminal of this size. The other end is for Attach. Close it once the program
// has started, which has its own copy.
func Open(columns, rows uint16) (terminal *Terminal, programs *os.File, err error) {
	opened, programs, err := pty.Open()
	if err != nil {
		return nil, nil, err
	}
	file, err := interruptible(opened)
	if err != nil {
		return nil, nil, errors.Join(err, programs.Close())
	}
	terminal = &Terminal{file}
	if err := terminal.Resize(columns, rows); err != nil {
		return nil, nil, errors.Join(err, terminal.Close(), programs.Close())
	}
	return terminal, programs, nil
}

// Attach has cmd run on the terminal, in a session of its own. Its leader also leads a group,
// so what it starts can be found as for other programs.
func Attach(cmd *exec.Cmd, programs *os.File) {
	cmd.Stdin, cmd.Stdout, cmd.Stderr = programs, programs, programs
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
}

// interruptible replaces a file by one whose Close ends a Read that waits.
func interruptible(file *os.File) (*os.File, error) {
	defer file.Close() //nolint:errcheck // The copy goes on.
	fd, err := unix.FcntlInt(file.Fd(), unix.F_DUPFD_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	if err := unix.SetNonblock(fd, true); err != nil {
		return nil, errors.Join(err, unix.Close(fd))
	}
	return os.NewFile(uintptr(fd), file.Name()), nil
}

const (
	// inputTimeout is how long a program may read nothing while more input waits than
	// its terminal holds: about 1 KB on macOS, and 20 KB on Linux.
	inputTimeout = 2 * time.Second

	interruptKey = 3 // Ctrl+C.
)

// Write gives up when nobody reads, or the keys that follow would wait forever. Ctrl+C is
// for just that case, but Linux takes it and lets it wait behind the rest. So it is sent as
// the signal that it stands for, and what came before it is dropped, as a terminal does.
func (t *Terminal) Write(data []byte) (int, error) {
	const piece = 1024 // So that a program that reads slowly is seen to read.
	written := 0
	if at := bytes.LastIndexByte(data, interruptKey); at >= 0 && interrupt(t.file) {
		written = at + 1
	}
	for written < len(data) {
		if err := t.file.SetWriteDeadline(time.Now().Add(inputTimeout)); err != nil {
			return written, err
		}
		n, err := t.file.Write(data[written:min(written+piece, len(data))])
		written += n
		switch {
		case err == nil, errors.Is(err, os.ErrDeadlineExceeded) && n > 0:
		case errors.Is(err, os.ErrDeadlineExceeded):
			return written, ErrNotRead
		default:
			return written, err
		}
	}
	return written, nil
}

// interrupt does what a terminal does when it gets Ctrl+C, and says whether it could. A
// program may have switched that off, such as vim, for which it is a key like others.
func interrupt(terminal *os.File) (done bool) {
	raw, err := terminal.SyscallConn()
	if err != nil {
		return false
	}
	err = raw.Control(func(fd uintptr) {
		settings, err := unix.IoctlGetTermios(int(fd), getTerminalSettings)
		if err != nil || settings.Lflag&unix.ISIG == 0 || settings.Cc[unix.VINTR] != interruptKey {
			return
		}
		if settings.Lflag&unix.NOFLSH == 0 {
			dropInput(int(fd)) // First, or the shell could read it once the program has ended.
		}
		done = unix.IoctlSetInt(int(fd), unix.TIOCSIG, int(unix.SIGINT)) == nil
	})
	return done && err == nil
}

// Read ends when no program has the terminal any more. Linux calls that an error.
func (t *Terminal) Read(data []byte) (int, error) {
	n, err := t.file.Read(data)
	if errors.Is(err, syscall.EIO) {
		err = io.EOF
	}
	return n, err
}

// Close ends a Read that waits. It does not end the program.
func (t *Terminal) Close() error { return t.file.Close() }

// Resize changes the size, in characters.
func (t *Terminal) Resize(columns, rows uint16) error {
	return t.control(func(fd int) error {
		return unix.IoctlSetWinsize(fd, unix.TIOCSWINSZ, &unix.Winsize{Row: rows, Col: columns})
	})
}

// GroupInFront is the group of processes that has the terminal.
func (t *Terminal) GroupInFront() (group int, err error) {
	err = t.control(func(fd int) (err error) { group, err = unix.IoctlGetInt(fd, unix.TIOCGPGRP); return err })
	return group, err
}

// control does not use Fd, which would make the file wait without an end again.
func (t *Terminal) control(do func(fd int) error) error {
	raw, err := t.file.SyscallConn()
	if err != nil {
		return err
	}
	var doErr error
	err = raw.Control(func(fd uintptr) { doErr = do(int(fd)) })
	return errors.Join(err, doErr)
}
