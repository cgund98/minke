package config

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

// home is the home of the sandbox's user. It is in the sandbox's own files, so a new
// sandbox starts with an empty one.
const home = "/home/minke"

// SessionPaths is where a session works. The paths are the same in the sandbox, so that
// what the chat and Git say is true on both sides.
type SessionPaths struct {
	ProjectID string
	Worktree  string
	// GitFolder is the .git of the main repository, into which the worktree's .git file
	// points.
	GitFolder string
}

// AgentNeeds is what an agent's CLI needs from the sandbox that it will run in.
type AgentNeeds struct {
	Mounts []sandbox.Mount
	// Env never has a credential, because runtimes show it. Its names are among those that
	// the settings cannot set, or HasMade would take them for old settings.
	Env    []string
	Checks []sandbox.Check
	// Skills are the listed skills of which Mounts has the mounts. A Spec keeps both.
	Skills []sandbox.ListedSkill
}

// dockerDiskGB is what the Docker of a VM can use. The file takes only what is used.
const dockerDiskGB = 20

// BuildSpec turns the settings into what a runtime makes a sandbox of. It is pure, and
// the same input gives an equal result. The runtime may be another one than the settings
// have now.
func BuildSpec(config Config, runtime sandbox.RuntimeName, session SessionPaths, needs AgentNeeds, user sandbox.User) (sandbox.Spec, error) {
	mounts := []sandbox.Mount{
		{Purpose: "Worktree", Source: session.Worktree, Target: session.Worktree},
		// Read-only, or the sandbox could plant a hook or point the host's Git elsewhere.
		{Purpose: "Link to Git", Source: filepath.Join(session.Worktree, ".git"), Target: filepath.Join(session.Worktree, ".git"), ReadOnly: true},
		{Purpose: "Git history", Source: session.GitFolder, Target: session.GitFolder, ReadOnly: true},
	}
	mounts = append(mounts, needs.Mounts...)
	for _, folder := range config.Caches {
		mounts = append(mounts, sandbox.Mount{
			Purpose: "Cache", Source: cacheVolume(session.ProjectID, folder), Target: path.Join(home, strings.TrimPrefix(folder, "~/")), Volume: true,
		})
	}
	if runtime == sandbox.RuntimeMicroVM {
		// A disk, because Docker cannot use a shared folder. It is the session's own, and outlives
		// the VM, so that images are not built again after each change of the settings.
		mounts = append(mounts, sandbox.Mount{Purpose: "Docker's files", Source: "docker", Target: "/var/lib/docker", Volume: true, DiskGB: dockerDiskGB})
	}
	targets := map[string]bool{}
	for _, mount := range mounts {
		if targets[mount.Target] {
			return sandbox.Spec{}, invalid("two things would be at %s in the sandbox.", mount.Target)
		}
		targets[mount.Target] = true
	}

	var env []string
	for _, name := range slices.Sorted(maps.Keys(config.Env)) {
		env = append(env, name+"="+config.Env[name])
	}
	env = append(env, needs.Env...)
	env = append(env,
		"HOME="+home, "USER=minke",
		// Without its .git file, Git would find the project around the worktree.
		"GIT_CEILING_DIRECTORIES="+filepath.Dir(session.Worktree),
		// Git cannot refresh its index in a folder that is read-only.
		"GIT_OPTIONAL_LOCKS=0",
	)
	checks := []sandbox.Check{
		{Args: []string{"/bin/sh", "-c", "exit 0"}, Missing: "The image needs /bin/sh."},
		{Args: []string{"/bin/sh", "-c", "git --version"}, Missing: "The image needs git."},
	}
	archive := ""
	if runtime == sandbox.RuntimeMicroVM {
		archive = config.Archive.Path
	}
	return sandbox.Spec{
		Dir: session.Worktree, Env: env, ImageArchive: archive,
		Image: config.ImageFor(runtime), User: user, Home: home, MemoryMB: config.MemoryMB, CPUs: config.CPUs,
		Mounts: mounts, Skills: needs.Skills, Checks: append(checks, needs.Checks...),
	}, nil
}

// cacheVolume names the volume of a cache. The sessions of a project share it, and no
// other project does.
func cacheVolume(projectID, folder string) string {
	return fmt.Sprintf("minke-cache-%s-%x", projectID, sha256.Sum256([]byte(folder)))[:len("minke-cache-")+len(projectID)+1+12]
}

// HasMade says whether a sandbox of this runtime was made of these settings. Which runtime
// they name is no part of that: it only counts for new sessions.
func (c Config) HasMade(projectID string, runtime sandbox.RuntimeName, spec sandbox.Spec, setup []string) bool {
	var volumes, wanted []string
	for _, m := range spec.Mounts {
		if m.Volume && m.DiskGB == 0 {
			volumes = append(volumes, m.Source)
		}
	}
	for _, folder := range c.Caches {
		wanted = append(wanted, cacheVolume(projectID, folder))
	}
	env := map[string]string{}
	for _, variable := range spec.Env {
		// What the settings cannot set was not from them.
		if name, value, _ := strings.Cut(variable, "="); !reservedVariable.MatchString(name) {
			env[name] = value
		}
	}
	return c.ImageFor(runtime) == spec.Image && c.MemoryMB == spec.MemoryMB && c.CPUs == spec.CPUs &&
		slices.Equal(c.Setup, setup) && slices.Equal(wanted, volumes) && maps.Equal(c.Env, env)
}
