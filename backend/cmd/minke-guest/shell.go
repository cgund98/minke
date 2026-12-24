package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

// shellSettings is what bash reads. The Docker adapter puts it beside this program.
const shellSettings = "/run/minke/shell.bashrc"

// startShell becomes an interactive shell in the folder, or if that is gone, in the one
// where it was started. It is no login shell: the files for those replace the image's PATH.
func startShell(folder string) error {
	worktree, err := os.Getwd() // The container starts everything there.
	if err != nil {
		return err
	}
	if folder != "" {
		_ = os.Chdir(folder)
	}
	// By name: the user that prepare adds has /bin/sh, which often knows no history.
	if _, err := exec.LookPath("bash"); err != nil {
		return runProgram([]string{"sh", "-i"}, append(os.Environ(), "PS1=$ "))
	}
	return runProgram([]string{"bash", "--rcfile", shellSettings, "-i"}, append(os.Environ(), "MINKE_WORKTREE="+worktree))
}

// printFolder prints where the program with this mark is now.
func printFolder(mark string, out io.Writer) error {
	program, found := programItself(listProcesses(), mark)
	if !found {
		return errors.New("the program has ended")
	}
	folder, err := os.Readlink(fmt.Sprintf("/proc/%d/cwd", program.pid))
	if err != nil {
		return err
	}
	_, err = io.WriteString(out, strings.TrimSuffix(folder, " (deleted)"))
	return err
}

// printRunsCommand prints whether something else than the shell with this mark has its
// terminal.
func printRunsCommand(mark string, out io.Writer) error {
	shell, found := programItself(listProcesses(), mark)
	if !found {
		return errors.New("the program has ended")
	}
	_, err := fmt.Fprint(out, shell.runsCommand())
	return err
}

// programItself tells the program that Docker started from those that it started itself,
// which inherit its mark. Its parent is outside of the container, and so has no number.
func programItself(all []process, mark string) (process, bool) {
	for _, p := range all {
		if mark != "" && p.mark == mark && p.parent == 0 {
			return p, true
		}
	}
	return process{}, false
}
