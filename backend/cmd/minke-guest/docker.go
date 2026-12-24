package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	dockerSocket  = "/run/docker.sock"
	dockerPIDFile = "/run/docker.pid"
	dockerLog     = "/var/log/dockerd.log"
	// dockerTimeout is much more than it takes, which is below a second.
	dockerTimeout = 10 * time.Second
	// shownDockerLog is how much of the log a message has.
	shownDockerLog = 2 << 10
)

// startDocker starts the VM's own Docker, for the user's group. It returns when Docker
// answers, or says why it does not. Docker goes on after this program.
func startDocker(gid int) error {
	path, err := exec.LookPath("dockerd")
	if err != nil {
		return errors.New("The image has no Docker") //nolint:revive,staticcheck // Shown to people.
	}
	if answers(dockerSocket) {
		return nil
	}
	// What the last boot left there keeps it from starting: a VM's /run is on its disk.
	for _, left := range []string{dockerPIDFile, dockerSocket, "/run/docker", "/run/containerd"} {
		if err := os.RemoveAll(left); err != nil {
			return err
		}
	}
	log, err := os.Create(dockerLog)
	if err != nil {
		return err
	}
	defer log.Close()                                          //nolint:errcheck // Docker has its own descriptor.
	daemon := exec.Command(path, "--group", strconv.Itoa(gid)) //nolint:gosec // The image's Docker.
	daemon.Stdout, daemon.Stderr, daemon.Dir = log, log, "/"
	daemon.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := daemon.Start(); err != nil {
		return err
	}
	ended := make(chan error, 1)
	go func() { ended <- daemon.Wait() }()
	deadline := time.After(dockerTimeout)
	for {
		select {
		case err := <-ended:
			return fmt.Errorf("Docker did not start (%v): %s", err, endOf(dockerLog)) //nolint:revive,staticcheck,errorlint // Shown to people.
		case <-deadline:
			return fmt.Errorf("Docker does not answer after %s: %s", dockerTimeout, endOf(dockerLog)) //nolint:revive,staticcheck // As above.
		case <-time.After(20 * time.Millisecond):
			if answers(dockerSocket) {
				return nil
			}
		}
	}
}

func answers(socket string) bool {
	connection, err := net.DialTimeout("unix", socket, time.Second)
	if err != nil {
		return false
	}
	defer connection.Close() //nolint:errcheck // It was read.
	_ = connection.SetDeadline(time.Now().Add(time.Second))
	if _, err := io.WriteString(connection, "GET /_ping HTTP/1.0\r\n\r\n"); err != nil {
		return false
	}
	answer, _ := io.ReadAll(io.LimitReader(connection, 1024))
	first, _, _ := strings.Cut(string(answer), "\r\n")
	return strings.HasSuffix(first, " 200 OK")
}

func endOf(path string) string {
	content, _ := os.ReadFile(path) //nolint:gosec // A fixed path.
	return strings.TrimSpace(string(content[max(0, len(content)-shownDockerLog):]))
}

// stopDocker asks Docker to end its containers and itself, and waits until it has, or the
// grace is over. What is left then ends with the VM.
func stopDocker(pidFile string, grace time.Duration) error {
	content, err := os.ReadFile(pidFile) //nolint:gosec // A fixed path.
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(content)))
	if err != nil || pid <= 1 {
		return fmt.Errorf("%s has no process ID", pidFile)
	}
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		return nil //nolint:nilerr // It has ended before.
	}
	for begin := time.Now(); time.Since(begin) < grace; time.Sleep(20 * time.Millisecond) {
		if syscall.Kill(pid, 0) != nil {
			return nil
		}
	}
	return nil
}
