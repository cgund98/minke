package github

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"

	"github.com/cgund98/minke/backend/internal/domain/codereview"
)

const publicServer = "github.com"

// Name is what people call the host.
func (Host) Name() string { return "GitHub" }

// Reference returns how GitHub writes a number.
func (Host) Reference(number int) string { return "#" + strconv.Itoa(number) }

// Find reads the address of origin. It asks GitHub nothing.
func (h Host) Find(ctx context.Context, repository string) (codereview.Project, error) {
	unknown := &codereview.UnavailableError{
		Availability: codereview.AvailabilityUnknownHost, Hint: "Minke cannot open code reviews on the host of origin.",
	}
	for _, args := range [][]string{
		{"config", "--get", "remote.origin.url"},
		{"remote", "get-url", "origin"}, // With the person's own abbreviations replaced.
	} {
		out, err := exec.CommandContext(ctx, "git", append([]string{"-C", repository}, args...)...).Output()
		if ctx.Err() != nil {
			return codereview.Project{}, ctx.Err()
		}
		if err != nil {
			continue
		}
		project, isSSH, ok := parseAddress(strings.TrimSpace(string(out)))
		if !ok {
			continue
		}
		if isSSH {
			project.Server = resolveAlias(ctx, project.Server)
		}
		if project.Server == publicServer {
			return project, nil
		}
		_, err = h.run(ctx, nil, "auth", "status", "--hostname", project.Server)
		var failed *commandError
		if errors.As(err, &failed) {
			continue // It may be an abbreviation.
		}
		return project, err
	}
	return codereview.Project{}, unknown
}

var shortAddress = regexp.MustCompile(`^(?:[^/@:]+@)?([^/:]+):([^/].*)$`)

// parseAddress reads https://server/owner/name.git, ssh://git@server/owner/name, and
// git@server:owner/name.
func parseAddress(address string) (project codereview.Project, isSSH, ok bool) {
	server, path := "", ""
	if parsed, err := url.Parse(address); err == nil && parsed.Host != "" {
		server, path = parsed.Hostname(), parsed.Path
		isSSH = strings.Contains(parsed.Scheme, "ssh")
	} else if short := shortAddress.FindStringSubmatch(address); short != nil {
		server, path, isSSH = short[1], short[2], true
	}
	owner, name, found := strings.Cut(strings.TrimSuffix(strings.Trim(path, "/"), ".git"), "/")
	if server == "" || strings.HasPrefix(server, "-") || !found || owner == "" || name == "" || strings.Contains(name, "/") {
		return codereview.Project{}, false, false
	}
	return codereview.Project{Server: strings.ToLower(server), Owner: owner, Name: name}, isSSH, true
}

// resolveAlias asks SSH what a name in its configuration stands for. gh does not.
func resolveAlias(ctx context.Context, server string) string {
	if server == publicServer {
		return server
	}
	out, err := exec.CommandContext(ctx, "ssh", "-G", "--", server).Output()
	if err != nil {
		return server
	}
	for line := range strings.Lines(string(out)) {
		if name, ok := strings.CutPrefix(strings.TrimSpace(line), "hostname "); ok {
			if name == "ssh."+publicServer { // For networks that block SSH's own port.
				return publicServer
			}
			return name
		}
	}
	return server
}

// maxTemplate is about as long as GitHub lets a description be.
const maxTemplate = 64 << 10

// Template returns what the repository wants a description to look like. An agent can write
// to the folder, so os.Root refuses links that lead out of it. A place that cannot be read
// is an error only if no other has a template.
func (Host) Template(folder string) (string, error) {
	root, err := os.OpenRoot(folder)
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()
	var problems []error
	for _, place := range []string{".github", ".", "docs"} {
		text, found, err := templateIn(root, place)
		if found {
			return text, nil
		}
		if err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", place, err))
		}
	}
	return "", errors.Join(problems...)
}

func templateIn(root *os.Root, place string) (text string, found bool, _ error) {
	folder, err := openIn(root, place)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	defer func() { _ = folder.Close() }()
	names, err := folder.Readdirnames(-1)
	if errors.Is(err, syscall.ENOTDIR) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	for _, name := range names {
		if strings.EqualFold(name, "pull_request_template.md") {
			text, err := readTemplate(root, filepath.Join(place, name))
			return text, err == nil, err
		}
	}
	return "", false, nil
}

// readTemplate judges the file that it has opened, because an agent could change what is
// at the path meanwhile.
func readTemplate(root *os.Root, path string) (string, error) {
	file, err := openIn(root, path)
	if err != nil {
		return "", err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("the template is not a regular file")
	}
	text, err := io.ReadAll(io.LimitReader(file, maxTemplate+1))
	if err != nil {
		return "", err
	}
	if len(text) > maxTemplate {
		return "", fmt.Errorf("the template has more than %d KB", maxTemplate>>10)
	}
	return strings.TrimSpace(string(text)), nil
}

func openIn(root *os.Root, path string) (*os.File, error) {
	// Without O_NONBLOCK, opening a named pipe would wait for a writer.
	return root.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
}
