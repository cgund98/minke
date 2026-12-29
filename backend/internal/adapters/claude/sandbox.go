package claude

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/project"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
	sandboxconfig "github.com/cgund98/minke/backend/internal/domain/sandbox/config"
	"github.com/cgund98/minke/backend/internal/domain/skill"
)

const (
	// Where things are in a sandbox. minke-guest looks for the token there too.
	settingsInSandbox = "/minke/claude"
	tokenInSandbox    = "/minke/claude-token"
	// listedInSandbox has a folder for each place that listed skills come from. The CLI is
	// given each as an extra folder (--add-dir), and reads its .claude/skills.
	listedInSandbox = "/minke/listed"

	transcriptsFolder = "projects"
	instructionsFile  = "CLAUDE.md"
)

// sharedFolders are the user's own additions to Claude, which sandboxes can read. Not
// settings.json: its hooks and paths belong to this computer.
var sharedFolders = []string{"skills", "agents", "commands", "rules", "output-styles"}

// SkillMounts returns where each listed skill is in the sandbox, and the mount for it. The
// folder is read-only, with all that is beside its SKILL.md.
func SkillMounts(listed []skill.Listed) ([]sandbox.Mount, []sandbox.ListedSkill) {
	mounts := make([]sandbox.Mount, 0, len(listed))
	skills := make([]sandbox.ListedSkill, 0, len(listed))
	for _, l := range listed {
		target := path.Join(listedInSandbox, l.Slug, ".claude", "skills", l.MountName)
		mounts = append(mounts, sandbox.Mount{Purpose: "Skill " + l.Name, Source: l.Folder, Target: target, ReadOnly: true, Listed: true})
		skills = append(skills, sandbox.ListedSkill{Name: l.Name, Slug: l.Slug, Source: l.Folder, Target: target})
	}
	return mounts, skills
}

// AgentMounts returns where each listed agent file is in the sandbox, and the mount for it.
// Only the file is mounted, read-only, and nothing else of its folder. The CLI finds it in
// .claude/agents of the folder that it is given as an extra folder.
func AgentMounts(listed []skill.ListedAgent) ([]sandbox.Mount, []sandbox.ListedSkill) {
	mounts := make([]sandbox.Mount, 0, len(listed))
	agents := make([]sandbox.ListedSkill, 0, len(listed))
	for _, l := range listed {
		target := path.Join(listedInSandbox, l.Slug, ".claude", "agents", l.MountName+".md")
		mounts = append(mounts, sandbox.Mount{
			Purpose: "Agent " + l.Name, Source: l.File, Target: target, ReadOnly: true, Listed: true, File: fileIdentity(l.File),
		})
		agents = append(agents, sandbox.ListedSkill{Name: l.Name, Agent: true, Slug: l.Slug, Source: l.File, Target: target})
	}
	return mounts, agents
}

// fileIdentity says which file is at a path: an editor replaces a file instead of writing into
// it, and then a running sandbox has the old one. It is empty where that cannot be told.
func fileIdentity(file string) string {
	info, err := os.Stat(file)
	if err != nil {
		return ""
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		return strconv.FormatUint(uint64(stat.Ino), 10)
	}
	return ""
}

// SkillDirs are the folders that the CLI is told about, one for each place that skills come
// from, in the order in which the skills were named. The order decides which skill keeps a
// name that two have.
func SkillDirs(skills []sandbox.ListedSkill) []string {
	var dirs []string
	for _, s := range skills {
		if dir := path.Join(listedInSandbox, s.Slug); !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

// Projects lists the projects, into which the token must not leak.
type Projects interface {
	List(ctx context.Context) ([]project.Project, error)
}

// Sessions knows the conversation of each session.
type Sessions interface {
	GetBySessionID(ctx context.Context, sessionID string) (agent.StoredSession, error)
}

// SandboxFiles keeps on this computer what Claude needs in the sandboxes that isolate.
// The user's own ~/.claude is no such place: a sandbox that could write there could
// plant a hook, which runs outside.
type SandboxFiles struct {
	folder       string // Minke's own.
	attachments  func(sessionID string) string
	userSettings string // The user's ~/.claude.
	tokenFile    TokenFile
	projects     Projects
	sessions     Sessions
	logger       *slog.Logger
}

// TokenFile is where the user keeps a token of Claude for the sandboxes.
type TokenFile struct {
	Path string // May be empty.
	// MayBeMissing is for the usual place, which nobody has named. It is looked at each
	// time, so a file that comes later counts.
	MayBeMissing bool
}

func (t TokenFile) absent() bool {
	if t.Path == "" {
		return true
	}
	_, err := os.Lstat(t.Path)
	return t.MayBeMissing && errors.Is(err, fs.ErrNotExist)
}

// NewSandboxFiles returns SandboxFiles. attachments names the folder with what the user
// attached to messages.
func NewSandboxFiles(folder string, attachments func(sessionID string) string, userSettings string, tokenFile TokenFile, projects Projects, sessions Sessions, logger *slog.Logger) *SandboxFiles {
	return &SandboxFiles{folder: folder, attachments: attachments, userSettings: userSettings, tokenFile: tokenFile, projects: projects, sessions: sessions, logger: logger}
}

// Transcripts is where the conversations of a session are. They outlive its sandboxes.
func (f *SandboxFiles) Transcripts(sessionID string) string {
	return filepath.Join(f.folder, "sessions", sessionID, "transcripts")
}

// ownSettings is where Claude's settings are for a session that does not share them.
func (f *SandboxFiles) ownSettings(sessionID string) string {
	return filepath.Join(f.folder, "sessions", sessionID, "claude")
}

// DeleteSettings deletes the settings that a session has to itself, once its sandbox is
// gone. Its conversations stay.
func (f *SandboxFiles) DeleteSettings(sessionID string) (err error) {
	folder := f.ownSettings(sessionID)
	root, err := os.OpenRoot(filepath.Dir(folder))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	return removeFolder(root, filepath.Base(folder))
}

// Prepare makes the folders, and returns what a sandbox needs so that Claude works. The
// sandboxes of a project share Claude's settings if they may, and otherwise each session has
// its own.
func (f *SandboxFiles) Prepare(ctx context.Context, sessionID, projectID string, mayShare bool, listed []skill.Listed, agents []skill.ListedAgent) (sandboxconfig.AgentNeeds, error) {
	settings := filepath.Join(f.folder, "projects", projectID, "claude")
	if !mayShare {
		settings = f.ownSettings(sessionID)
	}
	transcripts, attachments := f.Transcripts(sessionID), f.attachments(sessionID)
	for _, folder := range []string{settings, transcripts, attachments} {
		if err := os.MkdirAll(folder, 0o700); err != nil {
			return sandboxconfig.AgentNeeds{}, err
		}
	}
	shared := f.shared()
	if err := f.prepareSettings(settings, shared); err != nil {
		return sandboxconfig.AgentNeeds{}, fmt.Errorf("prepare Claude's folder for the sandbox: %w", err)
	}
	needs := sandboxconfig.AgentNeeds{
		Mounts: []sandbox.Mount{
			{Purpose: "Claude's settings", Source: settings, Target: settingsInSandbox},
			{Purpose: "Conversations", Source: transcripts, Target: path.Join(settingsInSandbox, transcriptsFolder)},
			// The same path as outside, because messages name it.
			{Purpose: "Attached files", Source: attachments, Target: attachments, ReadOnly: true},
		},
		Env: []string{
			"CLAUDE_CONFIG_DIR=" + settingsInSandbox,
			"DISABLE_AUTOUPDATER=1", // The image decides the version.
		},
		Checks: []sandbox.Check{{
			Args: []string{"/bin/sh", "-c", "claude --version"}, Missing: "The image needs Claude Code, as claude on its PATH.",
		}},
	}
	for _, name := range shared {
		needs.Mounts = append(needs.Mounts, sandbox.Mount{
			Purpose: "Your " + strings.ReplaceAll(name, "-", " "), Source: filepath.Join(f.userSettings, name), Target: path.Join(settingsInSandbox, name), ReadOnly: true,
		})
	}
	skillMounts, skills := SkillMounts(listed)
	agentMounts, agentList := AgentMounts(agents)
	needs.Mounts, needs.Skills = append(needs.Mounts, skillMounts...), skills
	needs.Mounts, needs.Skills = append(needs.Mounts, agentMounts...), append(needs.Skills, agentList...)
	if !f.tokenFile.absent() {
		token, which, err := f.checkTokenFile(ctx)
		if err != nil {
			return sandboxconfig.AgentNeeds{}, err
		}
		needs.Mounts = append(needs.Mounts, sandbox.Mount{Purpose: "Claude's token", Source: token, Target: tokenInSandbox, ReadOnly: true, File: which})
	}
	return needs, nil
}

func (f *SandboxFiles) shared() (names []string) {
	for _, name := range sharedFolders {
		if info, err := os.Stat(filepath.Join(f.userSettings, name)); err == nil && info.IsDir() {
			names = append(names, name)
		}
	}
	return names
}

// prepareSettings works on a folder that sandboxes can write to. So it stays inside, and
// trusts nothing that is there.
func (f *SandboxFiles) prepareSettings(folder string, shared []string) (err error) {
	root, err := os.OpenRoot(folder)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	if err := root.Chmod(".", 0o700); err != nil { // A sandbox may have changed it.
		return err
	}
	// Docker needs a folder for each mount.
	for _, name := range append([]string{transcriptsFolder}, shared...) {
		info, err := root.Lstat(name)
		if err == nil && !info.IsDir() {
			err = root.Remove(name)
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err := root.Mkdir(name, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
	}
	return f.copyInstructions(root)
}

// copyInstructions copies the user's CLAUDE.md. Mounted alone, a sandbox would keep the
// old one when an editor replaces the file.
func (f *SandboxFiles) copyInstructions(root *os.Root) error {
	content, err := os.ReadFile(filepath.Join(f.userSettings, instructionsFile))
	if errors.Is(err, fs.ErrNotExist) {
		return removeFolder(root, instructionsFile)
	}
	if err != nil {
		return err
	}
	info, err := root.Lstat(instructionsFile)
	if err == nil && info.IsDir() {
		if err := removeFolder(root, instructionsFile); err != nil {
			return err
		}
	}
	if err == nil && info.Mode().IsRegular() && info.Size() == int64(len(content)) {
		if there, err := root.ReadFile(instructionsFile); err == nil && bytes.Equal(there, content) {
			return nil
		}
	}
	temporary := instructionsFile + "." + rand.Text() + ".new" // Another sandbox may be reading.
	err = root.WriteFile(temporary, content, 0o600)
	if err == nil {
		err = root.Rename(temporary, instructionsFile)
	}
	if err != nil {
		_ = root.Remove(temporary)
	}
	return err
}

// removeFolder removes a file or folder with all that is in it, also where a sandbox has
// taken away the permission to.
func removeFolder(root *os.Root, name string) error {
	if info, err := root.Lstat(name); err == nil && info.IsDir() {
		_ = fs.WalkDir(root.FS(), name, func(path string, entry fs.DirEntry, _ error) error {
			if entry != nil && entry.IsDir() {
				_ = root.Chmod(path, 0o700)
			}
			return nil // What is still in the way, RemoveAll says.
		})
	}
	return root.RemoveAll(name)
}

// checkTokenFile returns the file itself, after any links, and which file it is. It never
// opens it.
func (f *SandboxFiles) checkTokenFile(ctx context.Context) (path, which string, err error) {
	file, err := filepath.EvalSymlinks(f.tokenFile.Path)
	if err != nil {
		return "", "", fmt.Errorf("the file with Claude's token, %s, cannot be found", f.tokenFile.Path)
	}
	info, err := os.Stat(file)
	if err != nil || !info.Mode().IsRegular() {
		return "", "", fmt.Errorf("%s should be the file with Claude's token, but is not a file", f.tokenFile.Path)
	}
	projects, err := f.projects.List(ctx)
	if err != nil {
		return "", "", err
	}
	for _, p := range projects {
		folder, err := filepath.EvalSymlinks(p.Folder)
		if err != nil {
			continue // It is gone.
		}
		if strings.HasPrefix(file, folder+string(filepath.Separator)) {
			return "", "", fmt.Errorf("the file with Claude's token is inside the project %s, where it could be committed. Move it elsewhere", p.Folder)
		}
	}
	if info.Mode().Perm()&0o077 != 0 {
		f.logger.Warn("other users can read the file with Claude's token; chmod 600 helps", "file", f.tokenFile.Path)
	}
	// An editor replaces a file instead of writing into it, and then a running sandbox has
	// the old one.
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		which = strconv.FormatUint(stat.Ino, 10)
	}
	return file, which, nil
}
