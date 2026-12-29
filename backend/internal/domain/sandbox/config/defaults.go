package config

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/cgund98/minke/backend/internal/domain/skill"
)

// SkillChecker says whether a line of the skills setting may be used.
type SkillChecker interface {
	// Check returns a *skill.RefusedError for an entry that is refused. A file that is not
	// there is fine.
	Check(ctx context.Context, projectFolder string, e skill.Entry) error
	// AgentNotes says what is wrong with the agent files that lines of the agents setting name.
	AgentNotes(ctx context.Context, projectFolder string, entries []skill.Entry) ([]skill.Note, error)
}

// agentNotes looks at the folders that the entries name. It is for settings that can be used,
// and that were approved: nothing is read of a file that nobody has looked at.
func (f *Factory) agentNotes(ctx context.Context, projectFolder string, entries []skill.Entry) ([]skill.Note, error) {
	if f.skills == nil || len(entries) == 0 {
		return nil, nil
	}
	return f.skills.AgentNotes(ctx, projectFolder, entries)
}

// checkSkills checks the lines of one file. The location of a problem is the line's place in
// that file's list.
func (f *Factory) checkSkills(ctx context.Context, projectFolder string, lines []string, fromProject bool) error {
	return f.checkLines(ctx, projectFolder, lines, fromProject, false)
}

// checkAgents checks the lines of the agents setting of one file, as checkSkills does.
func (f *Factory) checkAgents(ctx context.Context, projectFolder string, lines []string, fromProject bool) error {
	return f.checkLines(ctx, projectFolder, lines, fromProject, true)
}

func (f *Factory) checkLines(ctx context.Context, projectFolder string, lines []string, fromProject, agents bool) error {
	setting := skill.Entry{Agents: agents}
	key := setting.Setting()
	if len(lines) > skill.MaxEntries {
		return &InvalidError{Message: skill.TooManyOf(setting, len(lines)).Error(), Location: key}
	}
	if f.skills == nil {
		return nil
	}
	for i, line := range lines {
		err := f.skills.Check(ctx, projectFolder, skill.Entry{Path: line, FromProject: fromProject, Agents: agents})
		var refused *skill.RefusedError
		switch {
		case errors.As(err, &refused):
			return &InvalidError{Message: refused.Message, Location: fmt.Sprintf("%s[%d]", key, i)}
		case err != nil:
			return err
		}
	}
	return nil
}

// DefaultsFile is the user's own file with defaults, which every project shares.
type DefaultsFile interface {
	Path() string
	// Read and Write are as those of Files. With ErrInvalid, Read still returns HostClaudePath
	// if that can be found.
	Read() (File, error)
	Write(expectedRevision string, settings Settings) (File, error)
}

// HostClaude is Claude's CLI for sessions that run directly on this computer.
type HostClaude interface {
	// Check says why the file at a path cannot be started, or nothing.
	Check(path string) error
	// Use says where it is from now on. With an empty path, it is the one that Found returns.
	Use(path string)
	// Found returns the full path of the one that counts while the user has chosen none. It is
	// empty when there is none.
	Found() string
}

// DefaultsState is what there is to know about the user's defaults.
type DefaultsState struct {
	File
	Path      string   // Also when there is no file.
	Invalid   error    // An *InvalidError, or nil.
	BuiltIn   Defaults // For what the file does not say.
	Effective Defaults // What counts. BuiltIn when Invalid is set.
	// FoundClaude is the CLI for sessions on this computer, without HostClaudePath.
	FoundClaude string
	// AgentNotes are about the user's own agent folders.
	AgentNotes []skill.Note
}

// lookAtDefaults reads the user's file. It needs no approval: it is not from a
// repository, and only the user can write it.
func (f *Factory) lookAtDefaults(ctx context.Context) (DefaultsState, error) {
	f.readingDefaults.Lock()
	defer f.readingDefaults.Unlock()
	file, err := f.defaultsFile.Read()
	state := DefaultsState{File: file, Path: f.defaultsFile.Path(), BuiltIn: f.builtIn, Effective: f.builtIn, FoundClaude: f.hostClaude.Found()}
	if err != nil && !errors.Is(err, ErrInvalid) {
		return DefaultsState{}, err
	}
	if err == nil {
		state.Effective, err = f.checkDefaults(ctx, file.Settings)
		if err != nil && !errors.Is(err, ErrInvalid) {
			return DefaultsState{}, err // The disk, and not the settings.
		}
	}
	state.Invalid = f.inDefaultsFile(err)
	// Also when something is wrong, in this line or another one. Sessions on this computer do not
	// need the rest, and a path that cannot be used is refused where it would be started.
	f.hostClaude.Use(valueOr(file.Settings.HostClaudePath, ""))
	return state, nil
}

// checkDefaults fills in what the user does not say. With an error, it returns the
// built-in defaults.
func (f *Factory) checkDefaults(ctx context.Context, settings Settings) (Defaults, error) {
	for name, isSet := range map[string]bool{
		"setup": settings.Setup != nil, "copy": settings.Copy != nil, "caches": settings.Caches != nil, "env": settings.Env != nil,
		"image_archive": settings.ImageArchive != nil,
	} {
		if isSet {
			return f.builtIn, invalid("%s belongs to one project. Move it to the %s of that project.", name, FilePath)
		}
	}
	if path := settings.HostClaudePath; path != nil && !filepath.IsAbs(*path) && !strings.HasPrefix(*path, "~/") {
		return f.builtIn, invalidPath("use a full path, or one that starts with ~/.")
	}
	config := settings.withDefaults(f.builtIn)
	if err := config.check(f.maxCPUs); err != nil {
		return f.builtIn, err
	}
	if err := f.checkSkills(ctx, "", settings.Skills, false); err != nil {
		return f.builtIn, err
	}
	if err := f.checkAgents(ctx, "", settings.Agents, false); err != nil {
		return f.builtIn, err
	}
	return Defaults{
		Image: config.Image, VMImage: config.VMImage, Runtime: config.Runtime, MemoryMB: config.MemoryMB, CPUs: config.CPUs,
		Skills: settings.Skills, Agents: settings.Agents,
	}, nil
}

func invalidPath(reason string) error {
	return &InvalidError{Message: SettingHostClaudePath + ": " + reason, Setting: SettingHostClaudePath}
}

// inDefaultsFile makes an *InvalidError name the user's file and not the project's.
func (f *Factory) inDefaultsFile(err error) error {
	var wrong *InvalidError
	if errors.As(err, &wrong) {
		return &InvalidError{Message: wrong.Message, File: f.defaultsFile.Path(), Setting: wrong.Setting, Location: wrong.Location}
	}
	return err
}

// Defaults reads the user's defaults.
func (s *Service) Defaults(ctx context.Context) (DefaultsState, error) {
	return s.factory.notedDefaults(ctx)
}

// notedDefaults is lookAtDefaults, with the notes on the user's agent folders. Sessions do not
// need them.
func (f *Factory) notedDefaults(ctx context.Context) (DefaultsState, error) {
	state, err := f.lookAtDefaults(ctx)
	if err != nil || state.Invalid != nil {
		return state, err
	}
	state.AgentNotes, err = f.agentNotes(ctx, "", entries(nil, state.Effective.Agents, true))
	return state, err
}

// ChangeDefaults writes the user's defaults into their file, which it creates if need
// be. What is nil in settings is taken out of the file.
func (s *Service) ChangeDefaults(ctx context.Context, expectedRevision string, settings Settings) (DefaultsState, error) {
	s.changingDefaults.Lock()
	defer s.changingDefaults.Unlock()
	if _, err := s.factory.checkDefaults(ctx, settings); err != nil {
		return DefaultsState{}, s.factory.inDefaultsFile(err)
	}
	// Only now, while somebody looks. Written by hand, or when the program goes away later, it
	// must not keep containers from starting, or other settings from being changed.
	before, err := s.factory.defaultsFile.Read()
	if err != nil && !errors.Is(err, ErrInvalid) {
		return DefaultsState{}, err
	}
	if path := settings.HostClaudePath; path != nil && *path != valueOr(before.Settings.HostClaudePath, "") {
		if err := s.factory.hostClaude.Check(*path); err != nil {
			return DefaultsState{}, s.factory.inDefaultsFile(invalidPath(err.Error() + "."))
		}
	}
	if _, err := s.factory.defaultsFile.Write(expectedRevision, settings); err != nil {
		return DefaultsState{}, s.factory.inDefaultsFile(err)
	}
	return s.factory.notedDefaults(ctx)
}
