package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

const (
	// endTimeout is how long Git may take to clean up after it was told to end.
	endTimeout = time.Second
	// maxOutput is how much of the output of Git and its hooks is kept for people.
	maxOutput = 64 << 10
)

// call is one run of Git.
type call struct {
	folder string
	args   []string
	input  string
	env    []string // Besides what every run gets.
}

// commandError is a command that Git refused.
type commandError struct {
	message string // The first line, without "fatal: ".
	output  string // The end of all that was said, by hooks too. It holds no password.
	stdout  string
	code    int
}

func (e *commandError) Error() string { return "git: " + e.message }

func run(ctx context.Context, folder string, args ...string) (string, error) {
	return call{folder: folder, args: args}.run(ctx)
}

// run starts Git, which never goes into submodules by itself: see nested.go. It ends Git and the hooks it started when ctx ends. Git gets a moment to remove what
// it has half made.
func (c call) run(ctx context.Context) (string, error) {
	command := exec.CommandContext(ctx, "git", append([]string{"-C", c.folder, "-c", "submodule.recurse=false"}, c.args...)...)
	// Variables such as GIT_DIR would name another repository.
	for _, variable := range os.Environ() {
		if !strings.HasPrefix(variable, "GIT_") {
			command.Env = append(command.Env, variable)
		}
	}
	// There is no terminal in which somebody could answer.
	command.Env = append(command.Env, "LC_ALL=C", "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "GIT_EDITOR=true")
	if inWorktrees(c.folder) {
		// A worktree can lose its .git file at any moment. Git must not go up then, and
		// change the project around it.
		command.Env = append(command.Env, "GIT_CEILING_DIRECTORIES="+filepath.Dir(c.folder))
	}
	command.Env = append(command.Env, c.env...)
	command.Stdin = strings.NewReader(c.input)
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	// A session of its own also takes away the terminal of make up, in which ssh would ask
	// for a password and wait.
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	command.Cancel = func() error { return syscall.Kill(-command.Process.Pid, syscall.SIGTERM) }
	command.WaitDelay = endTimeout
	err := command.Run()
	if ctx.Err() != nil {
		if command.Process != nil { // Its hooks may have ignored the request.
			_ = syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
		}
		return "", ctx.Err()
	}
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		output := maskPasswords(stderr.String())
		message, _, _ := strings.Cut(strings.TrimPrefix(output, "fatal: "), "\n")
		return "", &commandError{message: message, output: end(output), stdout: maskPasswords(stdout.String()), code: exit.ExitCode()}
	case errors.Is(err, exec.ErrWaitDelay): // A hook left something running.
	case err != nil:
		return "", fmt.Errorf("run git: %w", err)
	}
	return stdout.String(), nil
}

func inWorktrees(folder string) bool {
	return strings.HasSuffix(filepath.Dir(folder), string(filepath.Separator)+filepath.Join(minkeFolder, worktreesFolder))
}

func end(output string) string {
	output = strings.TrimSpace(output)
	if len(output) <= maxOutput {
		return output
	}
	return "…" + strings.ToValidUTF8(output[len(output)-maxOutput:], "")
}

var passwordInURL = regexp.MustCompile(`(://)[^/\s@]+@`)

// maskPasswords takes the user and password out of every URL.
func maskPasswords(output string) string { return passwordInURL.ReplaceAllString(output, "$1") }
