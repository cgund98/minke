package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// markVariable is set by the runtimes for each program. What the program starts
// inherits it.
const markVariable = "MINKE_PROCESS"

// forceTimeout is for processes that cannot end at once, such as in a slow disk call.
const forceTimeout = 5 * time.Second

type process struct {
	pid, parent, group int
	user               int
	started            string // With the PID, it names one process for good.
	mark               string
	keeps              bool // It is minke-guest keep, the parent of one program.
	hasTerminal        bool
	inFront            int // The group that has the terminal, or -1.
}

func (p process) key() string { return fmt.Sprint(p.pid, "/", p.started) }

// runsCommand is for a shell. It leads a group of its own, and gives each command another.
func (p process) runsCommand() bool { return p.hasTerminal && p.inFront != p.group }

// hangUp tells a process that its terminal is gone. An interactive shell ignores SIGTERM.
func (p process) hangUp() {
	if p.hasTerminal {
		_ = syscall.Kill(p.pid, syscall.SIGHUP)
	}
}

// kill ends the marked programs, or with an empty mark all programs, and what they
// started: also what has left the group, or has dropped the variable. Processes of other
// users do not count, as they cannot be ended from here. A VM has many: the kernel's, its
// first process and what holds it, and the containers of an agent that has Docker there.
func kill(mark string, grace time.Duration) error {
	signal.Ignore(syscall.SIGTERM) // From a stop of the whole container, at the same time.
	known := map[string]bool{}
	asked := map[string]bool{}
	begin := time.Now()
	for {
		left := ofUser(belonging(listProcesses(), mark, known), os.Getuid())
		if len(left) == 0 {
			return nil
		}
		elapsed := time.Since(begin)
		if elapsed > grace+forceTimeout {
			return fmt.Errorf("%d processes do not end", len(left))
		}
		for _, p := range left {
			if elapsed >= grace {
				_ = syscall.Kill(p.pid, syscall.SIGKILL)
			} else if !asked[p.key()] {
				asked[p.key()] = true
				_ = syscall.Kill(p.pid, syscall.SIGTERM)
				p.hangUp()
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// belonging finds the processes of a mark. It adds them to known, so that a process
// counts also after the parent that led to it has ended.
func belonging(all []process, mark string, known map[string]bool) []process {
	others := othersAlive(all)
	if mark == "" {
		return others
	}
	pids, groups := map[int]bool{}, map[int]bool{}
	for grew := true; grew; {
		grew = false
		for _, p := range others {
			if pids[p.pid] || (p.mark != mark && !known[p.key()] && !pids[p.parent] && !groups[p.group]) {
				continue
			}
			pids[p.pid], known[p.key()], grew = true, true, true
			if p.group == p.pid { // Only a group that it leads is all its own.
				groups[p.group] = true
			}
		}
	}
	var found []process
	for _, p := range others {
		if pids[p.pid] {
			found = append(found, p)
		}
	}
	return found
}

// othersAlive leaves out the first process and this one.
func othersAlive(all []process) []process {
	var others []process
	for _, p := range all {
		if p.pid != 1 && p.pid != os.Getpid() {
			others = append(others, p)
		}
	}
	return others
}

func ofUser(all []process, user int) []process {
	return slices.DeleteFunc(all, func(p process) bool { return p.user != user })
}

// listProcesses leaves out those that have ended, and only wait for their parent to
// take note.
func listProcesses() []process {
	folders, _ := filepath.Glob("/proc/[0-9]*")
	var all []process
	for _, folder := range folders {
		stat, err := os.ReadFile(filepath.Join(folder, "stat")) //nolint:gosec // The kernel's own files.
		if err != nil {
			continue // It has ended since.
		}
		p, err := parseStat(string(stat))
		if err != nil {
			continue
		}
		status, err := os.ReadFile(filepath.Join(folder, "status")) //nolint:gosec // As above.
		if err != nil {
			continue
		}
		if p.user, err = parseUser(string(status)); err != nil {
			continue
		}
		environment, _ := os.ReadFile(filepath.Join(folder, "environ")) //nolint:gosec // As above.
		p.mark = markIn(environment)
		arguments, _ := os.ReadFile(filepath.Join(folder, "cmdline")) //nolint:gosec // As above.
		p.keeps = p.user == 0 && isKeep(arguments)
		all = append(all, p)
	}
	return all
}

var errEnded = errors.New("the process has ended")

// parseStat reads /proc/<pid>/stat. The program's name is in parentheses, and may have
// spaces and parentheses itself.
func parseStat(stat string) (process, error) {
	begin, end := strings.IndexByte(stat, '('), strings.LastIndexByte(stat, ')')
	if begin < 0 || end < begin {
		return process{}, errors.New("not the format of a stat file")
	}
	fields := strings.Fields(stat[end+1:])
	if len(fields) < 20 {
		return process{}, errors.New("not the format of a stat file")
	}
	if fields[0] == "Z" || fields[0] == "X" {
		return process{}, errEnded
	}
	pid, pidErr := strconv.Atoi(strings.TrimSpace(stat[:begin]))
	parent, parentErr := strconv.Atoi(fields[1])
	group, groupErr := strconv.Atoi(fields[2])
	inFront, frontErr := strconv.Atoi(fields[5])
	return process{
		pid: pid, parent: parent, group: group, started: fields[19], hasTerminal: fields[4] != "0", inFront: inFront,
	}, errors.Join(pidErr, parentErr, groupErr, frontErr)
}

// parseUser finds the real user in /proc/<pid>/status. The owner of the folder will not do:
// that is root for a program that may not be looked into.
func parseUser(status string) (int, error) {
	for line := range strings.Lines(status) {
		if users, ok := strings.CutPrefix(line, "Uid:"); ok {
			if fields := strings.Fields(users); len(fields) > 0 {
				return strconv.Atoi(fields[0])
			}
		}
	}
	return 0, errors.New("not the format of a status file")
}

// isKeep looks at the arguments of a process, each of which ends with a zero.
func isKeep(arguments []byte) bool {
	parts := bytes.SplitN(arguments, []byte{0}, 3)
	return len(parts) == 3 && filepath.Base(string(parts[0])) == "minke-guest" && string(parts[1]) == "keep"
}

func markIn(environment []byte) string {
	for variable := range bytes.SplitSeq(environment, []byte{0}) {
		if value, ok := bytes.CutPrefix(variable, []byte(markVariable+"=")); ok {
			return string(value)
		}
	}
	return ""
}
