// Package github is the codereview.ReviewHost for GitHub. It asks through GitHub's CLI
// and its sign-in, so Minke never has a token. This is the only package that knows
// GitHub's words, such as pull request.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/cgund98/minke/backend/internal/domain/codereview"
)

const (
	commandTimeout = 30 * time.Second
	// endTimeout is how long gh may take to end when it was told to.
	endTimeout = time.Second
	// signedOutCode is how gh exits when it needs a sign-in.
	signedOutCode = 4

	hintNotInstalled = "Code reviews on GitHub need its CLI. Install `gh`, then sign in with `gh auth login`."
	hintSignedOut    = "Sign in with `gh auth login` in a terminal."
	hintUnreachable  = "GitHub did not answer."
)

// usualFolders hold gh too. An app that was opened from the Finder has a PATH without them.
var usualFolders = []string{"/opt/homebrew/bin", "/usr/local/bin"}

// Host asks GitHub.
type Host struct{ command string }

// New returns a Host that runs the CLI with this name or path.
func New(command string) Host { return Host{command: command} }

var _ codereview.ReviewHost = Host{}

func (h Host) path() (string, error) {
	path, err := exec.LookPath(h.command)
	if err == nil || strings.ContainsRune(h.command, filepath.Separator) {
		return path, err
	}
	for _, folder := range usualFolders {
		if found, err := exec.LookPath(filepath.Join(folder, h.command)); err == nil {
			return found, nil
		}
	}
	return "", err
}

// commandError is a run of gh that GitHub, or gh itself, has refused.
type commandError struct {
	stdout, stderr string
	code           int
}

func (e *commandError) Error() string {
	message, _, _ := strings.Cut(strings.TrimSpace(e.stderr), "\n")
	return strings.TrimPrefix(message, "gh: ")
}

// run runs gh. What people wrote goes to its input and never into an argument.
func (h Host) run(ctx context.Context, input any, args ...string) (string, error) {
	path, err := h.path()
	if err != nil {
		return "", &codereview.UnavailableError{Availability: codereview.AvailabilityNotInstalled, Hint: hintNotInstalled}
	}
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	command := exec.CommandContext(ctx, path, args...)
	command.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "NO_COLOR=1")
	if input != nil {
		body, err := json.Marshal(input)
		if err != nil {
			return "", err
		}
		command.Stdin = bytes.NewReader(body)
	}
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	// A session of its own has no terminal in which something could ask.
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	command.Cancel = func() error { return syscall.Kill(-command.Process.Pid, syscall.SIGTERM) }
	command.WaitDelay = endTimeout
	err = command.Run()
	if ctx.Err() != nil {
		if command.Process != nil {
			_ = syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", &codereview.UnavailableError{Availability: codereview.AvailabilityUnreachable, Hint: hintUnreachable}
		}
		return "", ctx.Err()
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return "", &commandError{stdout: stdout.String(), stderr: stderr.String(), code: exit.ExitCode()}
	}
	if err != nil {
		return "", fmt.Errorf("run gh: %w", err)
	}
	return stdout.String(), nil
}

// answer is the body of an error. GraphQL and REST have their own fields.
type answer struct {
	Message string          `json:"message"`
	Errors  json.RawMessage `json:"errors"`
	Status  string          `json:"status"`
}

type answerError struct {
	Type    string `json:"type"`
	Message string `json:"message"`
	Path    []any  `json:"path"`
}

func (a answer) errors() []answerError {
	var list []answerError
	_ = json.Unmarshal(a.Errors, &list) // Some answers have only texts here.
	return list
}

// explain turns what went wrong into what people can do about it.
func explain(err error) error {
	var failed *commandError
	if !errors.As(err, &failed) {
		return err
	}
	var said answer
	_ = json.Unmarshal([]byte(failed.stdout), &said) // Without an answer, there is no body.
	switch {
	case failed.code == signedOutCode || said.Status == "401":
		return &codereview.UnavailableError{Availability: codereview.AvailabilitySignedOut, Hint: hintSignedOut}
	case said.Message == "" && len(said.errors()) == 0 || strings.HasPrefix(said.Status, "5"):
		return &codereview.UnavailableError{Availability: codereview.AvailabilityUnreachable, Hint: hintUnreachable}
	}
	messages := []string{}
	for _, each := range said.errors() {
		if each.Message != "" {
			messages = append(messages, strings.TrimSuffix(each.Message, "."))
		}
	}
	if len(messages) == 0 {
		messages = []string{strings.TrimSuffix(said.Message, ".")}
	}
	return &codereview.RefusedError{Message: strings.Join(messages, ". ") + "."}
}
