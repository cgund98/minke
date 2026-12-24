package hostsandbox

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/cgund98/minke/backend/internal/adapters/programterminal"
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
	terminal, programs, err := programterminal.Open(size.Columns, size.Rows)
	if err != nil {
		return nil, "", err
	}
	defer programs.Close() //nolint:errcheck // The program has its own copy.
	id, err = terminalID(programs)
	if err != nil {
		return nil, "", errors.Join(err, terminal.Close())
	}
	programterminal.Attach(cmd, programs)
	if err := cmd.Start(); err != nil {
		return nil, "", errors.Join(err, terminal.Close())
	}
	return &stream{cmd: cmd, stdin: terminalInput{terminal}, stdout: terminal, stderr: io.NopCloser(strings.NewReader("")), terminal: terminal}, id, nil
}

// terminalInput has no end: that is a key, which a program may take for something else.
type terminalInput struct{ terminal *programterminal.Terminal }

func (terminalInput) Close() error { return nil }

func (i terminalInput) Write(data []byte) (int, error) {
	n, err := i.terminal.Write(data)
	if errors.Is(err, programterminal.ErrNotRead) {
		err = sandbox.ErrInputNotRead
	}
	return n, err
}

// Resize implements sandbox.Stream.
func (s *stream) Resize(_ context.Context, size sandbox.TerminalSize) error {
	if s.terminal == nil {
		return sandbox.ErrNoTerminal
	}
	return s.terminal.Resize(size.Columns, size.Rows)
}

// RunsCommand implements sandbox.Stream.
func (s *stream) RunsCommand(context.Context) (bool, error) {
	if s.terminal == nil {
		return false, sandbox.ErrNoTerminal
	}
	// The shell leads a group of its own, and gives each command another one.
	group, err := s.terminal.GroupInFront()
	return group != s.cmd.Process.Pid, err
}

// Folder implements sandbox.Stream.
func (s *stream) Folder(ctx context.Context) (string, error) {
	// Once it was waited for, its number may mean another process.
	if err := s.cmd.Process.Signal(syscall.Signal(0)); err != nil {
		return "", err
	}
	return folderOf(ctx, s.cmd.Process.Pid)
}
