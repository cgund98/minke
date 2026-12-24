package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"

	"golang.org/x/sys/unix"

	"github.com/cgund98/minke/backend/internal/adapters/guest/programoutput"
	"github.com/cgund98/minke/backend/internal/adapters/programterminal"
)

// maxTyped is how much may wait for a program that does not read.
const maxTyped = 1 << 20

type terminalSize struct{ columns, rows uint16 }

func parseTerminalSize(text string) (terminalSize, error) {
	var size terminalSize
	var rest string
	if n, _ := fmt.Sscanf(text, "%dx%d%s", &size.columns, &size.rows, &rest); n != 2 {
		return terminalSize{}, fmt.Errorf("%q is no size, such as 80x24", text)
	}
	return size, nil
}

// connectTerminal gives the program a terminal, which carries both of its outputs.
func connectTerminal(program *exec.Cmd, report *programoutput.Writer, kept keptProgram) (connected, error) {
	terminal, programs, err := programterminal.Open(kept.size.columns, kept.size.rows)
	if err != nil {
		return connected{}, err
	}
	if kept.user != nil { // Or the program could not open its own terminal by name.
		if err := programs.Chown(int(kept.user.Uid), int(kept.user.Gid)); err != nil {
			return connected{}, errors.Join(err, terminal.Close(), programs.Close())
		}
	}
	programterminal.Attach(program, programs)
	return connected{
		lineEnd: "\r\n",
		outputs: []func(){func() { copyFrames(report, programoutput.Stdout, terminal) }},
		letGo: func() {
			_ = programs.Close()
			go typeInto(terminal, os.Stdin, func() { _ = report.Write(programoutput.InputNotRead, nil) })
		},
		close: func() { _ = terminal.Close() },
	}, nil
}

// typeInto types what comes in until that ends. It goes on reading while the program does
// not, and types all that waits at once: so Ctrl+C gets past the rest.
func typeInto(terminal io.Writer, from io.Reader, notRead func()) {
	var mu sync.Mutex
	var waiting []byte
	more := make(chan struct{}, 1)
	go func() {
		defer close(more)
		buffer := make([]byte, 32<<10)
		for {
			n, err := from.Read(buffer)
			mu.Lock()
			fits := len(waiting)+n <= maxTyped
			if !fits {
				waiting = nil
			}
			waiting = append(waiting, buffer[:n]...)
			mu.Unlock()
			if !fits {
				notRead()
			}
			select {
			case more <- struct{}{}:
			default:
			}
			if err != nil {
				return
			}
		}
	}()
	for range more {
		mu.Lock()
		typed := waiting
		waiting = nil
		mu.Unlock()
		if _, err := terminal.Write(typed); errors.Is(err, programterminal.ErrNotRead) {
			notRead()
		}
	}
}

// resize changes the size of the terminal of the program with this mark.
func resize(mark, text string) error {
	size, err := parseTerminalSize(text)
	if err != nil {
		return err
	}
	program, found := programItself(listProcesses(), mark)
	if !found {
		return errors.New("the program has ended")
	}
	terminal, err := unix.Open(fmt.Sprintf("/proc/%d/fd/0", program.pid), unix.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	return errors.Join(unix.IoctlSetWinsize(terminal, unix.TIOCSWINSZ, &unix.Winsize{Col: size.columns, Row: size.rows}), unix.Close(terminal))
}
