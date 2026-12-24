// Command minke-guest is Minke's helper inside a sandbox. It is static, so that it
// runs in any image, and the API brings it along.
//
//	minke-guest hold                          the first process: keeps a container up
//	minke-guest hold --until-input-ends       prints a VM's boot, and keeps it up while its input is open
//	minke-guest prepare <uid> <gid> <home> [folder...]
//	minke-guest run <program> [argument...]   becomes the program
//	minke-guest run-reported <uid> <gid> <process id> <program> [argument...]
//	                                          runs the program for a user of a VM, and reports
//	                                          its outputs and its end in frames
//	minke-guest run-reported --terminal=<columns>x<rows> ...
//	                                          the same, with a terminal
//	minke-guest claude [argument...]          signs Claude in, and becomes it
//	minke-guest shell <folder>                becomes an interactive shell
//	minke-guest folder <process id>           prints where a program is now
//	minke-guest runs-command <process id>     prints whether a shell runs a command
//	minke-guest resize <process id> <columns>x<rows>
//	                                          changes the size of a program's terminal
//	minke-guest ports                         prints the ports that programs listen on
//	minke-guest sample                        prints the memory in use in bytes, then the ports
//	minke-guest dial <port>                   connects its input and output to one
//	minke-guest kill <process id> <grace>     ends a program and all it started
//	minke-guest start-docker <gid>            starts the Docker of a VM, for a group
//	minke-guest stop-docker <grace>           ends it, with its containers
//
// With MINKE_BOOT, it does nothing in another boot of the machine than that.
package main

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err) // The chat shows it when claude does not start.
		var missing *notInImageError
		if errors.As(err, &missing) {
			os.Exit(127) // As a shell does.
		}
		if errors.Is(err, errOtherBoot) {
			os.Exit(otherBootCode)
		}
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("no command")
	}
	if err := checkBoot(os.Getenv(bootVariable), bootFile); err != nil {
		return err
	}
	_ = os.Unsetenv(bootVariable) // It is for this program alone.
	command, args := args[0], args[1:]
	switch command {
	case "hold":
		if len(args) == 1 && args[0] == "--until-input-ends" {
			return holdUntilInputEnds(os.Stdin, os.Stdout, bootFile)
		}
		if len(args) > 0 {
			return fmt.Errorf("hold does not know %q", args[0])
		}
		hold()
		return nil
	case "prepare":
		if len(args) < 3 {
			return errors.New("prepare needs a user, a group, and a home")
		}
		uid, uidErr := strconv.Atoi(args[0])
		gid, gidErr := strconv.Atoi(args[1])
		if err := errors.Join(uidErr, gidErr); err != nil {
			return err
		}
		return prepare("/etc/passwd", uid, gid, args[2], args[3:])
	case "run":
		return runProgram(args, os.Environ())
	case "run-reported":
		if _, err := parseKeep(args); err != nil {
			return err
		}
		return runReported(args)
	case "keep": // Of run-reported alone.
		kept, err := parseKeep(args)
		if err != nil {
			return err
		}
		return keep(kept, os.Stdout)
	case "claude":
		return startClaude(args)
	case "shell":
		if len(args) != 1 {
			return errors.New("shell needs a folder, which may be empty")
		}
		return startShell(args[0])
	case "folder":
		if len(args) != 1 {
			return errors.New("folder needs a process ID")
		}
		return printFolder(args[0], os.Stdout)
	case "runs-command":
		if len(args) != 1 {
			return errors.New("runs-command needs a process ID")
		}
		return printRunsCommand(args[0], os.Stdout)
	case "resize":
		if len(args) != 2 {
			return errors.New("resize needs a process ID and a size")
		}
		return resize(args[0], args[1])
	case "ports":
		return printPorts(os.Stdout)
	case "sample":
		return printSample(os.Stdout, "/proc/meminfo")
	case "dial":
		if len(args) != 1 {
			return errors.New("dial needs a port")
		}
		return dial(args[0], os.Stdin, os.Stdout)
	case "kill":
		if len(args) != 2 {
			return errors.New("kill needs a process ID and a duration")
		}
		grace, err := time.ParseDuration(args[1])
		if err != nil {
			return err
		}
		return kill(args[0], grace)
	case "start-docker":
		if len(args) != 1 {
			return errors.New("start-docker needs a group")
		}
		gid, err := strconv.Atoi(args[0])
		if err != nil {
			return err
		}
		return startDocker(gid)
	case "stop-docker":
		if len(args) != 1 {
			return errors.New("stop-docker needs a duration")
		}
		grace, err := time.ParseDuration(args[0])
		if err != nil {
			return err
		}
		return stopDocker(dockerPIDFile, grace)
	}
	return fmt.Errorf("no command %q", command)
}
