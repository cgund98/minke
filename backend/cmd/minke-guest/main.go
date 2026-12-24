// Command minke-guest is Minke's helper inside a container. It is static, so that it
// runs in any image, and the API brings it along.
//
//	minke-guest hold                          the first process: keeps the container up
//	minke-guest prepare <uid> <gid> <home> [folder...]
//	minke-guest run <program> [argument...]   becomes the program
//	minke-guest claude [argument...]          signs Claude in, and becomes it
//	minke-guest shell <folder>                becomes an interactive shell
//	minke-guest folder <process id>           prints where a program is now
//	minke-guest ports                         prints the ports that programs listen on
//	minke-guest dial <port>                   connects its input and output to one
//	minke-guest kill <process id> <grace>     ends a program and all it started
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
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("no command")
	}
	command, args := args[0], args[1:]
	switch command {
	case "hold":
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
	case "ports":
		return printPorts(os.Stdout)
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
	}
	return fmt.Errorf("no command %q", command)
}
