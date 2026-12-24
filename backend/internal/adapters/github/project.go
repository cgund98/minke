package github

import (
	"context"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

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

// Template returns what the repository wants a description to look like.
func (Host) Template(folder string) (string, error) {
	for _, place := range []string{".github", ".", "docs"} {
		entries, err := os.ReadDir(filepath.Join(folder, place))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		for _, entry := range entries {
			if strings.EqualFold(entry.Name(), "pull_request_template.md") && entry.Type().IsRegular() {
				text, err := os.ReadFile(filepath.Join(folder, place, entry.Name())) //nolint:gosec // A file of the session's own worktree.
				return strings.TrimSpace(string(text)), err
			}
		}
	}
	return "", nil
}
