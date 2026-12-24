package hostsandbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// markVariable is in the environment of every program and is inherited by what it
// starts.
const markVariable = "MINKE_PROCESS"

const (
	killPollInterval = 25 * time.Millisecond
	// killTimeout is how long processes may take to disappear after SIGKILL.
	killTimeout = 5 * time.Second
)

// processTable finds the processes that belong to a mark. No single trace is
// enough: macOS hides the environment of its own programs, such as /bin/sh; a CLI
// puts its commands in groups of their own; and a child whose parent has died no
// longer says who that was. So it combines a file per started program, the mark,
// the process group, and the parent.
type processTable struct {
	dir    string
	boot   string // Of the computer. After another one, every PID means another process.
	signal func(pid int, signal syscall.Signal) error
	logger *slog.Logger
}

// startedProgram is the content of a program's file, which is named after its PID.
type startedProgram struct {
	Mark      string
	Boot      string
	StartedAt string // As ps prints it. A PID alone may have been reused.
	Terminal  string // Its terminalID. Empty without one of its own.
}

type process struct {
	pid, parent, group int
	terminal           string
	startedAt          string
	// command holds the environment too. Never log it.
	command string
}

func (t *processTable) add(ctx context.Context, pid int, mark, terminal string) error {
	running, err := listProcesses(ctx)
	if err != nil {
		return err
	}
	// It may have ended already; then only its group can still be found.
	return writeFile(filepath.Join(t.dir, strconv.Itoa(pid)+".json"),
		startedProgram{Mark: mark, Boot: t.boot, StartedAt: running[pid].startedAt, Terminal: terminal})
}

// kill ends every process whose mark is mark, or starts with it when mark ends in
// a slash. It returns when they are gone. One that the user may not end, such as
// what sudo started, does not spare the others: it is reported once they are gone.
func (t *processTable) kill(ctx context.Context, mark string, grace time.Duration) error {
	started := time.Now()
	victims := map[int]string{} // PID to start time, also once the parent is gone.
	signaled := map[int]syscall.Signal{}
	refused := map[int]error{}
	for {
		running, err := listProcesses(ctx)
		if err != nil {
			return err
		}
		files, err := t.collect(running, mark, victims)
		if err != nil {
			return err
		}
		var failures []error
		for pid := range victims {
			if refused[pid] != nil {
				failures = append(failures, refused[pid])
			}
		}
		if len(failures) == len(victims) {
			if len(failures) > 0 {
				return errors.Join(failures...)
			}
			for _, file := range files {
				_ = os.Remove(file.path)
			}
			return nil
		}
		signal := syscall.SIGTERM
		switch waited := time.Since(started); {
		case waited >= grace+killTimeout:
			return fmt.Errorf("host sandbox: %d processes did not end", len(victims))
		case waited >= grace:
			signal = syscall.SIGKILL
		}
		for pid := range victims {
			if signaled[pid] != signal && refused[pid] == nil {
				signaled[pid] = signal
				if err := t.signal(pid, signal); err != nil && !errors.Is(err, syscall.ESRCH) {
					refused[pid] = fmt.Errorf("host sandbox: end process %d: %w", pid, err)
				}
				// An interactive shell ignores SIGTERM. Not for every terminal: a program
				// may have the one that Minke was started from.
				if signal == syscall.SIGTERM && slices.ContainsFunc(files, func(f programFile) bool {
					return f.terminal != "" && f.terminal == running[pid].terminal
				}) {
					_ = t.signal(pid, syscall.SIGHUP)
				}
			}
		}
		select {
		case <-time.After(killPollInterval):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// programFile is one started program's file, and the terminal that Minke gave it.
type programFile struct{ path, terminal string }

// collect drops the victims that are gone, adds those that belong to the mark, and
// returns the files of the programs with that mark.
func (t *processTable) collect(running map[int]process, mark string, victims map[int]string) ([]programFile, error) {
	for pid, startedAt := range victims {
		if running[pid].startedAt != startedAt {
			delete(victims, pid)
		}
	}
	add := func(p process) bool {
		if _, known := victims[p.pid]; known || p.pid <= 1 || p.pid == os.Getpid() {
			return false
		}
		victims[p.pid] = p.startedAt
		return true
	}

	paths, err := filepath.Glob(filepath.Join(t.dir, "*.json"))
	if err != nil {
		return nil, err
	}
	var files []programFile
	groups := map[int]bool{}
	for _, path := range paths {
		var program startedProgram
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue // Another sandbox's, which has just ended.
		}
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", path, err)
		}
		if err := json.Unmarshal(data, &program); err != nil {
			// It says nothing about any sandbox, and must not keep all from stopping.
			t.logger.Warn("removing the damaged file of a program", "file", path, "error", err)
			_ = os.Remove(path)
			continue
		}
		if !matches(program.Mark, mark) {
			continue
		}
		if program.Boot != t.boot {
			files = append(files, programFile{path: path})
			continue // It ended with the computer.
		}
		files = append(files, programFile{path, program.Terminal})
		pid, err := strconv.Atoi(strings.TrimSuffix(filepath.Base(path), ".json"))
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", path, err)
		}
		// A PID stays taken while its group has members, so the group is ours unless
		// somebody else has the PID now.
		if leader, alive := running[pid]; !alive || leader.startedAt == program.StartedAt {
			groups[pid] = true
		}
	}
	for _, p := range running {
		if groups[p.group] || carriesMark(p.command, mark) {
			add(p)
		}
	}
	for again := true; again; {
		again = false
		for _, p := range running {
			if _, childOfVictim := victims[p.parent]; childOfVictim && add(p) {
				again = true
			}
		}
	}
	return files, nil
}

func matches(mark, wanted string) bool {
	return mark == wanted || strings.HasSuffix(wanted, "/") && strings.HasPrefix(mark, wanted)
}

func carriesMark(command, wanted string) bool {
	_, rest, found := strings.Cut(command, " "+markVariable+"=")
	if !found {
		return false
	}
	mark, _, _ := strings.Cut(rest, " ")
	return matches(mark, wanted)
}

// listProcesses returns every process that has not ended, by PID.
func listProcesses(ctx context.Context) (map[int]process, error) {
	args := []string{"-axww", "-E"}
	if runtime.GOOS == "linux" {
		args = []string{"axeww"}
	}
	cmd := exec.CommandContext(ctx, "ps", append(args, "-o", "pid=,ppid=,pgid=,stat=,"+terminalColumn+"=,lstart=,command=")...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("list processes: %w", err)
	}
	running := map[int]process{}
	for line := range strings.Lines(string(out)) {
		// Five fields, five more of the start time, then the command.
		fields := strings.Fields(line)
		if len(fields) < 10 || strings.HasPrefix(fields[3], "Z") {
			continue
		}
		pid, err1 := strconv.Atoi(fields[0])
		parent, err2 := strconv.Atoi(fields[1])
		group, err3 := strconv.Atoi(fields[2])
		if errors.Join(err1, err2, err3) != nil {
			continue // The rest of a command that contains a line break.
		}
		running[pid] = process{
			pid: pid, parent: parent, group: group,
			startedAt: strings.Join(fields[5:10], " "),
			terminal:  fields[4],
			command:   " " + strings.Join(fields[10:], " "),
		}
	}
	return running, nil
}
