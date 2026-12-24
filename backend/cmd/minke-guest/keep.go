package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"github.com/cgund98/minke/backend/internal/adapters/guest/programoutput"
)

// memoryKillsFile has the kernel's count of processes that it ended for want of memory.
const memoryKillsFile = "/proc/vmstat"

// runReported runs a program for a user, and reports in frames what it writes and how it
// ends. It is for VMs, whose runtime kills what it has started when the API lets go of the
// outputs. So the work is done by another process of this program, in a session of its own.
//
// Both run as root, so that they are not among the user's processes, which kill ends.
func runReported(args []string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	keeper := exec.Command(self, append([]string{"keep"}, args...)...) //nolint:gosec // This program.
	keeper.Stdin, keeper.Stdout, keeper.Stderr = os.Stdin, os.Stdout, os.Stderr
	keeper.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return keeper.Run()
}

// keptProgram is what keep runs.
type keptProgram struct {
	user *syscall.Credential
	mark string
	args []string
	size *terminalSize // Nil without a terminal.
}

// keep starts the program, and stays until its outputs have ended.
func keep(kept keptProgram, out io.Writer) error {
	args := kept.args
	if len(args) == 0 {
		return errors.New("no program to run")
	}
	// Without it, a write after the API has gone would end this process, and the program soon after.
	// Not signal.Ignore: the program would inherit that, and nothing could ask it to end.
	unheard := make(chan os.Signal, 1)
	signal.Notify(unheard, syscall.SIGPIPE, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGINT)
	syscall.Umask(0o022)
	report := programoutput.NewWriter(out)
	killsBefore := memoryKills(memoryKillsFile)

	program := exec.Command(args[0], args[1:]...) //nolint:gosec // What the API asks for.
	program.Env = append(slices.DeleteFunc(os.Environ(), func(variable string) bool {
		return strings.HasPrefix(variable, bootVariable+"=")
	}), markVariable+"="+kept.mark)
	connect := connectPipes
	if kept.size != nil {
		connect = func(program *exec.Cmd, report *programoutput.Writer) (connected, error) {
			return connectTerminal(program, report, kept)
		}
	}
	connected, err := connect(program, report)
	if err != nil {
		return err
	}
	defer connected.close()
	program.SysProcAttr.Credential = kept.user
	err = program.Start()
	connected.letGo() // The program has its own.
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			err = &notInImageError{args[0]}
		}
		return errors.Join(report.Write(programoutput.Started, nil), report.Write(programoutput.Stderr, []byte(err.Error()+connected.lineEnd)), report.WriteEnd(127))
	}
	_ = report.Write(programoutput.Started, nil)

	var copying sync.WaitGroup
	for _, copyOutput := range connected.outputs {
		copying.Go(copyOutput)
	}
	// Not program.Wait, which would close the pipes. What the program started may still write.
	state, err := program.Process.Wait()
	if err != nil {
		return err
	}
	status, _ := state.Sys().(syscall.WaitStatus)
	if status.Signaled() && status.Signal() == syscall.SIGKILL && memoryKills(memoryKillsFile) > killsBefore {
		_ = report.Write(programoutput.Stderr, []byte("The VM ran out of memory, and the system ended a program. "+
			"Raise memory_mb in the project's sandbox settings if this happens again."+connected.lineEnd))
	}
	_ = report.WriteEnd(exitCode(status)) // An error means that nobody listens any more.
	copying.Wait()
	return nil
}

// connected is how keep reaches a program.
type connected struct {
	outputs []func() // Each copies one to its end.
	lineEnd string   // For what keep itself says.
	letGo   func()   // Of what only the program uses, once it was started.
	close   func()
}

func connectPipes(program *exec.Cmd, report *programoutput.Writer) (connected, error) {
	program.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	program.Stdin = os.Stdin
	stdout, stdoutErr := program.StdoutPipe()
	stderr, stderrErr := program.StderrPipe()
	return connected{
		lineEnd: "\n",
		outputs: []func(){
			func() { copyFrames(report, programoutput.Stdout, stdout) },
			func() { copyFrames(report, programoutput.Stderr, stderr) },
		},
		letGo: func() { _ = os.Stdin.Close() },
		close: func() {},
	}, errors.Join(stdoutErr, stderrErr)
}

// exitCode is as a shell gives it.
func exitCode(status syscall.WaitStatus) int {
	if status.Signaled() {
		return 128 + int(status.Signal())
	}
	return status.ExitStatus()
}

// copyFrames goes on reading when nobody listens any more, or the program would block.
func copyFrames(report *programoutput.Writer, kind programoutput.Kind, from io.Reader) {
	buffer := make([]byte, 32<<10)
	var lost error
	for {
		n, err := from.Read(buffer)
		if n > 0 && lost == nil {
			lost = report.Write(kind, buffer[:n])
		}
		if err != nil {
			return
		}
	}
}

func memoryKills(path string) int {
	content, _ := os.ReadFile(path) //nolint:gosec // A fixed path.
	for line := range strings.Lines(string(content)) {
		if count, ok := strings.CutPrefix(line, "oom_kill "); ok {
			n, _ := strconv.Atoi(strings.TrimSpace(count))
			return n
		}
	}
	return 0
}

// parseKeep reads the terminal, if there is one, the user, the group, and the mark, which
// come before the program.
func parseKeep(args []string) (keptProgram, error) {
	var kept keptProgram
	if len(args) > 0 {
		if text, ok := strings.CutPrefix(args[0], "--terminal="); ok {
			size, err := parseTerminalSize(text)
			if err != nil {
				return keptProgram{}, err
			}
			kept.size, args = &size, args[1:]
		}
	}
	if len(args) < 4 {
		return keptProgram{}, errors.New("run-reported needs a user, a group, a process ID, and a program")
	}
	uid, uidErr := strconv.ParseUint(args[0], 10, 32)
	gid, gidErr := strconv.ParseUint(args[1], 10, 32)
	if err := errors.Join(uidErr, gidErr); err != nil {
		return keptProgram{}, err
	}
	if uid == 0 {
		return keptProgram{}, fmt.Errorf("refusing to run %s as root", args[3])
	}
	// The group is what lets the user reach the VM's Docker.
	kept.user = &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid), Groups: []uint32{uint32(gid)}}
	kept.mark, kept.args = args[2], args[3:]
	return kept, nil
}
