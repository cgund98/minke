package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// tokenFile is the user's own file. The API knows only where it is.
const tokenFile = "/minke/claude-token"

type notInImageError struct{ program string }

func (e *notInImageError) Error() string { return "there is no program " + e.program + " in the image" }

// runProgram becomes the program. Some runtimes, such as OrbStack's, start programs in a
// way that lets everybody write to the files they make, also to those in the worktree.
func runProgram(args, environment []string) error {
	if len(args) == 0 {
		return errors.New("no program to run")
	}
	path, err := exec.LookPath(args[0])
	if err != nil {
		return &notInImageError{args[0]}
	}
	syscall.Umask(0o022)
	return syscall.Exec(path, args, environment) //nolint:gosec // What the API asks for.
}

// startClaude signs the image's own claude in, for this one program: the token is in no
// other environment, no command line, and nothing that Docker shows.
func startClaude(args []string) error {
	environment := os.Environ()
	token, err := readToken(tokenFile)
	if err != nil {
		return err
	}
	switch {
	case token != "":
		environment = append(environment, "CLAUDE_CODE_OAUTH_TOKEN="+token)
	case !signedIn():
		return errors.New("Claude is not signed in inside the sandbox. Run 'claude setup-token' on your computer, " + //nolint:revive,staticcheck // Shown to people.
			"and save the token in the file ~/.minke/secrets/claude-token there. Then try again")
	}
	return runProgram(append([]string{"claude"}, args...), environment)
}

// signedIn says whether claude has a sign-in of its own: from an earlier login in a
// sandbox of this project, or from the image.
func signedIn() bool {
	_, err := os.Stat(filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), ".credentials.json"))
	return err == nil || os.Getenv("ANTHROPIC_API_KEY") != "" || os.Getenv("CLAUDE_CODE_OAUTH_TOKEN") != ""
}

// readToken returns "" when no file was given.
func readToken(path string) (string, error) {
	content, err := os.ReadFile(path) //nolint:gosec // A fixed path.
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("the file with Claude's token cannot be read: %w", err)
	}
	token := strings.TrimSpace(string(content))
	if token == "" || strings.ContainsAny(token, " \t\r\n\x00") {
		return "", errors.New("the file with Claude's token has to hold the token and nothing else")
	}
	return token, nil
}
