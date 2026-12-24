package main

import (
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

// hold runs until it is told to end. As the first process it also inherits every
// process whose parent has ended, and has to take note of their end.
func hold() {
	signals := make(chan os.Signal, 16)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT, syscall.SIGCHLD)
	var again <-chan time.Time // Set once it ends.
	for {
		select {
		case received := <-signals:
			reap()
			if received != syscall.SIGCHLD && again == nil {
				// Everything but this process. After its grace, Docker uses force.
				_ = syscall.Kill(-1, syscall.SIGTERM)
				for _, p := range othersAlive(listProcesses()) {
					p.hangUp()
				}
				again = time.After(0)
			}
		case <-again:
			reap()
			if len(othersAlive(listProcesses())) == 0 {
				return
			}
			again = time.After(20 * time.Millisecond)
		}
	}
}

// holdUntilInputEnds is hold for a VM, where another program is the first process and ends
// the others. Whoever started the VM keeps the input open, and it ends with them, however
// they end. Only that counts, and no signal. First it prints the boot: that says that the VM
// is up, and which run of it this is.
func holdUntilInputEnds(input io.Reader, output io.Writer, bootFile string) error {
	signal.Ignore(syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	boot, err := os.ReadFile(bootFile) //nolint:gosec // A fixed path.
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintln(output, strings.TrimSpace(string(boot))); err != nil {
		return err
	}
	_, err = io.Copy(io.Discard, input)
	return err
}

func reap() {
	for {
		pid, err := syscall.Wait4(-1, nil, syscall.WNOHANG, nil)
		if pid <= 0 && err != syscall.EINTR { //nolint:errorlint // A plain errno.
			return
		}
	}
}
