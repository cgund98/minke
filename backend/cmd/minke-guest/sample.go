package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// printSample prints the memory that this machine uses, and then its ports, one per line.
// It is for a VM. In a container, the kernel shows the memory of the machine around it.
func printSample(out io.Writer, memoryFile string) error {
	content, err := os.ReadFile(memoryFile) //nolint:gosec // A fixed path.
	if err != nil {
		return err
	}
	used, err := memoryUsed(string(content))
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintln(out, used); err != nil {
		return err
	}
	return printPorts(out)
}

// memoryUsed reads /proc/meminfo. What the kernel can drop, such as files that it keeps in
// memory, does not count.
func memoryUsed(table string) (int64, error) {
	const total, available = "MemTotal", "MemAvailable"
	found := map[string]int64{}
	for line := range strings.Lines(table) {
		name, value, _ := strings.Cut(line, ":")
		if name != total && name != available {
			continue
		}
		kilobytes, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimSpace(value), " kB"), 10, 64)
		if err != nil {
			return 0, err
		}
		found[name] = kilobytes << 10
	}
	if len(found) != 2 {
		return 0, errors.New("the kernel does not say how much memory is in use")
	}
	return found[total] - found[available], nil
}
