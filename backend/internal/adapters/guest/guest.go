// Package guest brings along minke-guest, Minke's helper inside sandboxes, for the runtimes
// that isolate. backend/cmd/minke-guest/ is its source.
package guest

import (
	"embed"
	"fmt"
)

const (
	// Command is the helper, as a sandbox sees it.
	Command = "/run/minke/minke-guest"
	// ShellSettingsName is what the file with ShellSettings is called, beside the helper.
	ShellSettingsName = "shell.bashrc"
	// ProcessVariable marks a program that a runtime starts, and all it starts, for
	// minke-guest kill.
	ProcessVariable = "MINKE_PROCESS"
)

// programs holds minke-guest for each architecture, built by scripts/build-guest.sh. Git
// has only the folder.
//
//go:embed all:programs
var programs embed.FS

// ShellSettings are for the shells that people open. The helper expects them beside it.
//
//go:embed shell.bashrc
var ShellSettings []byte

// Program returns minke-guest for an architecture, as Go names it.
func Program(architecture string) ([]byte, error) {
	program, err := programs.ReadFile("programs/minke-guest-" + architecture)
	if err != nil {
		return nil, fmt.Errorf("this build of Minke has no minke-guest for %s images: run 'make guest' and build it again", architecture)
	}
	return program, nil
}
