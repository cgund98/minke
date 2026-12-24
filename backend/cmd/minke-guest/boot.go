package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

const (
	// bootVariable names the boot that a command is meant for. A command for a VM that has
	// just stopped would otherwise run in its next boot, or bring it back.
	bootVariable = "MINKE_BOOT"
	bootFile     = "/proc/sys/kernel/random/boot_id"
	// otherBootCode is the exit code then. No shell uses it, and few programs do.
	otherBootCode = 75
)

var errOtherBoot = errors.New("the sandbox was started again since")

// checkBoot guards against mistakes, not against an agent, who can set any variable.
func checkBoot(wanted, path string) error {
	if wanted == "" {
		return nil
	}
	content, err := os.ReadFile(path) //nolint:gosec // A fixed path.
	if err != nil {
		return fmt.Errorf("find out the boot: %w", err)
	}
	if strings.TrimSpace(string(content)) != wanted {
		return errOtherBoot
	}
	return nil
}
