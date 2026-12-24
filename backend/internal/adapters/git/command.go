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
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

const (
	// endTimeout is how long Git may take to clean up after it was told to end.
	endTimeout = time.Second
	// maxOutput is how much of the output of Git and its hooks is kept for people.
	maxOutput = 64 << 10
	// notARepository is the code with which Git itself refuses such a folder.
	notARepository = 128
)

// call is one run of Git.
type call struct {
	folder string
	args   []string
	input  string
	env    []string // Besides what every run gets.
	// worktree is set for a call in a worktree. It is refused when the folder is not that
	// worktree any more.
	worktree *worktree.Worktree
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

// callIn is a call in a worktree. It names the worktree's own Git folder, so that Git does
// not read the .git file: whoever can change that file could send Git to a folder with
// settings that start a program. Git sets GIT_DIR like this for its hooks, too.
func callIn(w worktree.Worktree, args ...string) call {
	return call{folder: w.Folder, args: args, env: []string{"GIT_DIR=" + w.Registration}, worktree: &w}
}

// with adds variables.
func (c call) with(env ...string) call {
	c.env = append(slices.Clone(c.env), env...)
	return c
}

// reading adds an input.
func (c call) reading(input string) call {
	c.input = input
	return c
}

func runIn(ctx context.Context, w worktree.Worktree, args ...string) (string, error) {
	return callIn(w, args...).run(ctx)
}

// run starts Git, which never goes into submodules by itself: see nested.go. It ends Git and the hooks it started when ctx ends. Git gets a moment to remove what
// it has half made.
func (c call) run(ctx context.Context) (string, error) {
	// The file can still change right after. Then Git works in the right repository all the
	// same, as it does not read the file.
	if c.worktree != nil && !pointsTo(c.worktree.Folder, c.worktree.Registration) {
		message := "the .git file of " + c.worktree.Folder + " is missing, or not the one that Minke knows"
		return "", &commandError{message: message, output: message, code: notARepository}
	}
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
		// A worktree can lose its .git file at any moment. The Git of a hook, for which
		// GIT_DIR may be unset, must not go up then, and change the project around it.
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
