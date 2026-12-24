package main

import (
	"os"
	"os/signal"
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

func reap() {
	for {
		pid, err := syscall.Wait4(-1, nil, syscall.WNOHANG, nil)
		if pid <= 0 && err != syscall.EINTR { //nolint:errorlint // A plain errno.
			return
		}
	}
}
