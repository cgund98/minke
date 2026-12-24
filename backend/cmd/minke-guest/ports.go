package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	dialTimeout = 5 * time.Second
	// lingerTimeout is for a server that says nothing more after the client has gone, and
	// does not hang up either.
	lingerTimeout = 30 * time.Second
	// firstTemporaryPort is where Linux starts by default for programs that ask for any port.
	firstTemporaryPort = 32768
)

// reachable are the addresses that dial can reach, as /proc writes them: this machine's
// own, and all.
var reachable = []string{
	"00000000", "0100007F",
	"00000000000000000000000000000000", "00000000000000000000000001000000", "0000000000000000FFFF00000100007F",
}

// printPorts prints the ports that programs here listen on, one per line.
func printPorts(out io.Writer) error {
	first := firstTemporaryPort
	if content, err := os.ReadFile("/proc/sys/net/ipv4/ip_local_port_range"); err == nil {
		if fields := strings.Fields(string(content)); len(fields) > 0 {
			if n, err := strconv.Atoi(fields[0]); err == nil {
				first = n
			}
		}
	}
	var ports []int
	for _, name := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		file, err := os.Open(name) //nolint:gosec // One of the two above.
		if errors.Is(err, os.ErrNotExist) {
			continue // No IPv6.
		}
		if err != nil {
			return err
		}
		ports = append(ports, listening(file, first)...)
		_ = file.Close()
	}
	slices.Sort(ports)
	for _, port := range slices.Compact(ports) {
		if _, err := fmt.Fprintln(out, port); err != nil {
			return err
		}
	}
	return nil
}

// listening reads one of the kernel's tables. Ports from firstTemporary on were given to
// programs that did not care which. They are no servers that somebody wants to open.
func listening(table io.Reader, firstTemporary int) (ports []int) {
	const listens = "0A"
	lines := bufio.NewScanner(table)
	for lines.Scan() {
		fields := strings.Fields(lines.Text())
		if len(fields) < 4 || fields[3] != listens {
			continue
		}
		address, hex, _ := strings.Cut(fields[1], ":")
		port, err := strconv.ParseUint(hex, 16, 16)
		if err == nil && slices.Contains(reachable, address) && int(port) < firstTemporary {
			ports = append(ports, int(port))
		}
	}
	return ports
}

// dial connects the input and output to a port here. It is how a program outside reaches
// a server that listens on localhost only.
func dial(port string, in io.Reader, out io.Writer) error {
	connection, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", port), dialTimeout)
	if err != nil {
		if connection, err = net.DialTimeout("tcp", net.JoinHostPort("::1", port), dialTimeout); err != nil {
			return err
		}
	}
	defer connection.Close() //nolint:errcheck // Both sides have ended.
	go func() {
		_, _ = io.Copy(connection, in)
		_ = connection.(*net.TCPConn).CloseWrite()
		time.AfterFunc(lingerTimeout, func() { _ = connection.Close() })
	}()
	_, err = io.Copy(out, connection)
	if errors.Is(err, net.ErrClosed) {
		return nil
	}
	return err
}
