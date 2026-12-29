// Package config knows how each project wants its sandboxes. A project says so
// in .minke/sandbox.toml; what it leaves out has a default that all projects share.
package config

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/cgund98/minke/backend/internal/domain/sandbox"
	"github.com/cgund98/minke/backend/internal/domain/skill"
)

// FilePath is the file, inside a project.
const FilePath = ".minke/sandbox.toml"

// Settings are what the file says. Nil means that it does not say.
type Settings struct {
	Image *string
	// ImageArchive is a file with an image, for VMs. There it wins over Image.
	ImageArchive *string
	Runtime      *sandbox.RuntimeName
	MemoryMB     *int
	CPUs         *int
	Setup        []string
	Copy         []string
	Caches       []string
	Env          map[string]string
	// Skills name folders of skills. Each is searched two levels down for SKILL.md files, and the folder of each skill found is mounted. A project's file and the
	// user's both have them, and they add up.
	Skills []string
	// Agents name folders of agent files: the .md files directly in each are mounted, one by one. A project's file and the user's both have them, and they add up.
	Agents []string
	// HostClaudePath is where Claude's CLI is, for sessions that run directly on this computer.
	// Only the user's own file can have it: a repository must not choose a program that runs
	// here. No sandbox is made of it.
	HostClaudePath *string
}

// Defaults are for what a project does not say.
type Defaults struct {
	Image    string
	VMImage  string // Instead of Image, in a VM.
	Runtime  sandbox.RuntimeName
	MemoryMB int
	CPUs     int
	// Skills are the user's own, from their file.
	Skills []string
	// Agents are the user's own, from their file.
	Agents []string
}

// GlobalDefaults count for what the user's own file does not say either.
var GlobalDefaults = Defaults{
	// Built from resources/docker/, whose compose.yaml has the same tag.
	Image: "cgundlach13/minke-docker-agent:0.2.0",
	// The same, with Docker inside.
	VMImage: "cgundlach13/minke-vm-agent:0.1.0",
	Runtime: sandbox.RuntimeDocker, MemoryMB: 4096, CPUs: 2,
}

// Config is what counts for a project's sandboxes.
type Config struct {
	Image string
	// VMImage is the one for VMs. It only differs when nobody has named an image.
	VMImage string
	// ImageArchive is the file that VMImage comes from, as the settings name it. Empty for an
	// image with a name.
	ImageArchive string
	// Archive is that file, once it was found.
	Archive ImageArchive
	// Runtime is for new sessions. One that exists keeps its own, and only takes the rest.
	Runtime  sandbox.RuntimeName
	MemoryMB int
	CPUs     int
	Setup    []string          // Shell lines, run in order in the sandbox.
	Copy     []string          // Files that Git ignores, relative to the project.
	Caches   []string          // Folders in the sandbox, as ~/path, that outlive it.
	Env      map[string]string // Not for secrets.
	// Skills are the project's, then the user's, each in the order of its file.
	Skills []skill.Entry
	// Agents are the project's, then the user's. Their entries have Agents set.
	Agents []skill.Entry
}

// Errors of the Service.
var (
	// ErrInvalid is matched by every InvalidError.
	ErrInvalid = errors.New("the sandbox settings are not valid")
	// ErrNotApproved means that the file came from the repository, or was edited, and
	// that nobody has agreed to what it runs.
	ErrNotApproved = errors.New(FilePath + " is new or has changed. Look at what it runs, and approve it")
	// ErrChanged means that the file is not what the client has seen.
	ErrChanged = errors.New(FilePath + " has changed in the meantime")
)

// InvalidError says what is wrong with the settings, in a sentence for people.
type InvalidError struct {
	Message string
	// File is the path of the user's defaults, if they are what is wrong.
	File string
	// Setting is the key of the one that is wrong, if a client can show the problem beside it.
	Setting string
	// Location is where in the request the problem is, such as "skills[2]", when the Message
	// is for people as it is.
	Location string
}

// SettingHostClaudePath is the key of Settings.HostClaudePath.
const SettingHostClaudePath = "host_claude_path"

func (e *InvalidError) Error() string { return cmp.Or(e.File, FilePath) + ": " + e.Message }

// Reason is the message without the name of the setting, to show beside it.
func (e *InvalidError) Reason() string { return strings.TrimPrefix(e.Message, e.Setting+": ") }

// Is makes errors.Is(err, ErrInvalid) true.
func (e *InvalidError) Is(target error) bool { return target == ErrInvalid }

func invalid(format string, args ...any) error {
	return &InvalidError{Message: fmt.Sprintf(format, args...)}
}

// withDefaults fills in what the project does not say.
func (s Settings) withDefaults(d Defaults) Config {
	return Config{
		Image: valueOr(s.Image, d.Image), VMImage: valueOr(s.Image, d.VMImage), Runtime: valueOr(s.Runtime, d.Runtime),
		MemoryMB: valueOr(s.MemoryMB, d.MemoryMB), CPUs: valueOr(s.CPUs, d.CPUs),
		Setup: s.Setup, Copy: s.Copy, Caches: s.Caches, Env: s.Env, ImageArchive: valueOr(s.ImageArchive, ""),
		Skills: entries(s.Skills, d.Skills, false), Agents: entries(s.Agents, d.Agents, true),
	}
}

// entries puts the project's skills before the user's.
func entries(project, user []string, agents bool) []skill.Entry {
	var all []skill.Entry
	for _, path := range project {
		all = append(all, skill.Entry{Path: path, FromProject: true, Agents: agents})
	}
	for _, path := range user {
		all = append(all, skill.Entry{Path: path, Agents: agents})
	}
	return all
}

// ImageFor returns the image for a sandbox of this runtime.
func (c Config) ImageFor(runtime sandbox.RuntimeName) string {
	if runtime == sandbox.RuntimeMicroVM {
		return c.VMImage
	}
	return c.Image
}

func valueOr[T any](value *T, otherwise T) T {
	if value == nil {
		return otherwise
	}
	return *value
}

const (
	minMemoryMB = 512
	maxMemoryMB = 65536
)

var (
	imageReference = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:-]*(/[a-zA-Z0-9][a-zA-Z0-9._:-]*)*(@sha256:[0-9a-f]{64})?$`)
	variableName   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	// A project's file comes from its repository. These could send the token of the
	// agent elsewhere, or take away what Minke relies on.
	reservedVariable = regexp.MustCompile(`^(HOME|USER|(CLAUDE|ANTHROPIC|MINKE)_.*|DISABLE_AUTOUPDATER|GIT_CEILING_DIRECTORIES|GIT_OPTIONAL_LOCKS)$`)
)

// check is strict: a value that is out of range is refused, and not changed.
func (c Config) check(maxCPUs int) error {
	switch {
	case c.Image == "":
		return invalid("image is empty. Name an image that has git and claude in it, or leave the line out for the default.")
	case len(c.Image) > 512 || !imageReference.MatchString(c.Image):
		return invalid("image %q is not the name of an image.", c.Image)
	case c.Runtime != sandbox.RuntimeDocker && c.Runtime != sandbox.RuntimeMicroVM && c.Runtime != sandbox.RuntimeHost:
		return invalid(`runtime has to be "docker", "microvm", or "host" to work on this computer without a sandbox, not %q.`, c.Runtime)
	case c.MemoryMB < minMemoryMB || c.MemoryMB > maxMemoryMB:
		return invalid("memory_mb has to be between %d and %d, not %d.", minMemoryMB, maxMemoryMB, c.MemoryMB)
	case c.CPUs < 1 || c.CPUs > maxCPUs:
		return invalid("cpus has to be between 1 and %d on this computer, not %d.", maxCPUs, c.CPUs)
	}
	if err := checkImageArchive(c.ImageArchive); err != nil {
		return err
	}
	for _, line := range c.Setup {
		if strings.TrimSpace(line) == "" || strings.ContainsRune(line, 0) {
			return invalid("setup has an empty command.")
		}
	}
	for _, name := range c.Copy {
		if err := checkCopied(name); err != nil {
			return err
		}
	}
	for i, folder := range c.Caches {
		if err := checkCache(folder); err != nil {
			return err
		}
		for _, other := range c.Caches[:i] {
			if within(folder, other) || within(other, folder) {
				return invalid("caches has %s and %s, of which one is inside the other.", other, folder)
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(c.Env)) {
		switch {
		case !variableName.MatchString(name):
			return invalid("env has %q, which is no name for a variable.", name)
		case reservedVariable.MatchString(name):
			return invalid("env cannot set %s.", name)
		case strings.ContainsRune(c.Env[name], 0):
			return invalid("the value of %s in env cannot be used.", name)
		}
	}
	return nil
}

func checkCopied(name string) error {
	first, _, _ := strings.Cut(name, "/")
	switch {
	case !filepath.IsLocal(name) || path.Clean(name) != name || name == ".":
		return invalid("copy has %q. Use the path of a file, starting at the project.", name)
	case strings.ContainsAny(name, "*?[\\\x00"):
		return invalid("copy has %q. Name each file: patterns do not work.", name)
	case strings.EqualFold(first, ".git") || strings.EqualFold(first, ".minke"):
		return invalid("copy cannot have %q.", name)
	}
	return nil
}

func checkCache(folder string) error {
	inside, ok := strings.CutPrefix(folder, "~/")
	if !ok || !filepath.IsLocal(inside) || path.Clean(inside) != inside || inside == "." || strings.ContainsRune(folder, 0) {
		return invalid("caches has %q. Use a folder in the sandbox's home, such as ~/.cache/app.", folder)
	}
	return nil
}

// within says whether a path is the folder, or inside it.
func within(name, folder string) bool {
	return name == folder || strings.HasPrefix(name, folder+"/")
}
