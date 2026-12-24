package hostsandbox

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"

	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

// useShell makes cmd the user's own shell. It is a login shell, as in other terminals: an
// app that was not started from a shell has a short PATH, which the login files complete.
func useShell(cmd *exec.Cmd, sandboxDir string) {
	cmd.Path = os.Getenv("SHELL")
	if !filepath.IsAbs(cmd.Path) || !executable(cmd.Path) {
		cmd.Path = "/bin/sh"
		if runtime.GOOS == "darwin" {
			cmd.Path = "/bin/zsh"
		}
	}
	cmd.Args = []string{"-" + filepath.Base(cmd.Path)} // The dash asks for a login shell.
	if info, err := os.Stat(cmd.Dir); err != nil || !info.IsDir() || !executable(cmd.Dir) {
		cmd.Dir = sandboxDir
	}
}

// encoding has programs take text as UTF-8. An app that was not started from a shell has no
// variable that says so, and a shell then takes the bytes of a letter such as é for keys.
func encoding() []string {
	for _, name := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		if os.Getenv(name) != "" {
			return nil
		}
	}
	if runtime.GOOS == "darwin" {
		return []string{"LC_CTYPE=UTF-8"}
	}
	return []string{"LC_CTYPE=C.UTF-8"}
}

// executable says for a folder whether one can enter it.
func executable(path string) bool { return unix.Access(path, unix.X_OK) == nil }

// startInTerminal starts cmd with a terminal of its own, and returns its terminalID.
func startInTerminal(cmd *exec.Cmd, size sandbox.TerminalSize) (started *stream, id string, err error) {
	opened, child, err := pty.Open()
	if err != nil {
		return nil, "", err
	}
	defer child.Close() //nolint:errcheck // The program has its own copy.
	terminal, err := interruptible(opened)
	if err != nil {
		return nil, "", err
	}
	id, err = terminalID(child)
	if err != nil {
		return nil, "", errors.Join(err, terminal.Close())
	}
	started = &stream{cmd: cmd, stdin: terminalInput{terminal}, stdout: terminalOutput{terminal}, stderr: io.NopCloser(strings.NewReader("")), terminal: terminal}
	if err := started.Resize(context.Background(), size); err != nil {
		return nil, "", errors.Join(err, terminal.Close())
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = child, child, child
	// A session of its own, whose leader also leads a group, so what it starts can be
	// found as for other programs.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := cmd.Start(); err != nil {
		return nil, "", errors.Join(err, terminal.Close())
	}
	return started, id, nil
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

// terminalInput has no end: that is a key, which a program may take for something else.
type terminalInput struct{ terminal *os.File }

func (terminalInput) Close() error { return nil }

// Write gives up when nobody reads, or the keys that follow would wait forever. Ctrl+C is
// for just that case, but Linux takes it and lets it wait behind the rest. So it is sent as
// the signal that it stands for, and what came before it is dropped, as a terminal does.
func (i terminalInput) Write(data []byte) (int, error) {
	const piece = 1024 // So that a program that reads slowly is seen to read.
	written := 0
	if at := bytes.LastIndexByte(data, interruptKey); at >= 0 && interrupt(i.terminal) {
		written = at + 1
	}
	for written < len(data) {
		if err := i.terminal.SetWriteDeadline(time.Now().Add(inputTimeout)); err != nil {
			return written, err
		}
		n, err := i.terminal.Write(data[written:min(written+piece, len(data))])
		written += n
		switch {
		case err == nil, errors.Is(err, os.ErrDeadlineExceeded) && n > 0:
		case errors.Is(err, os.ErrDeadlineExceeded):
			return written, sandbox.ErrInputNotRead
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

// terminalOutput ends when no program has the terminal any more. Linux calls that an error.
type terminalOutput struct{ *os.File }

func (o terminalOutput) Read(data []byte) (int, error) {
	n, err := o.File.Read(data)
	if errors.Is(err, syscall.EIO) {
		err = io.EOF
	}
	return n, err
}

// Resize implements sandbox.Stream.
func (s *stream) Resize(_ context.Context, size sandbox.TerminalSize) error {
	if s.terminal == nil {
		return sandbox.ErrNoTerminal
	}
	// Not with Fd, which would make the file wait without an end again.
	raw, err := s.terminal.SyscallConn()
	if err != nil {
		return err
	}
	var sizeErr error
	err = raw.Control(func(fd uintptr) {
		sizeErr = unix.IoctlSetWinsize(int(fd), unix.TIOCSWINSZ, &unix.Winsize{Row: size.Rows, Col: size.Columns})
	})
	return errors.Join(err, sizeErr)
}

// RunsCommand implements sandbox.Stream.
func (s *stream) RunsCommand(context.Context) (bool, error) {
	if s.terminal == nil {
		return false, sandbox.ErrNoTerminal
	}
	raw, err := s.terminal.SyscallConn()
	if err != nil {
		return false, err
	}
	var group int
	var groupErr error
	err = raw.Control(func(fd uintptr) { group, groupErr = unix.IoctlGetInt(int(fd), unix.TIOCGPGRP) })
	// The shell leads a group of its own, and gives each command another one.
	return group != s.cmd.Process.Pid, errors.Join(err, groupErr)
}

// Folder implements sandbox.Stream.
func (s *stream) Folder(ctx context.Context) (string, error) {
	// Once it was waited for, its number may mean another process.
	if err := s.cmd.Process.Signal(syscall.Signal(0)); err != nil {
		return "", err
	}
	return folderOf(ctx, s.cmd.Process.Pid)
}
