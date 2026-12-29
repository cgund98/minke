package config

import (
	"context"
	"errors"
	"path/filepath"
	"sync"

	"github.com/cgund98/minke/backend/internal/domain/keyedlocks"
	"github.com/cgund98/minke/backend/internal/domain/project"
	"github.com/cgund98/minke/backend/internal/domain/skill"
)

// File is one look at a project's file.
type File struct {
	Exists bool
	// Revision stands for the exact content. Empty when there is no file.
	Revision string
	Settings Settings
}

// Files reads and writes the projects' files.
type Files interface {
	// Read returns an *InvalidError for a file that cannot be understood, and then
	// with its Revision.
	Read(projectFolder string) (File, error)
	// Write changes the values that differ, and keeps the rest of the text. It returns
	// ErrChanged when the file does not have the expected revision.
	Write(projectFolder, expectedRevision string, settings Settings) (File, error)
}

// Repository keeps which contents of the files the user has approved.
type Repository interface {
	IsApproved(ctx context.Context, projectID, revision string) (bool, error)
	Approve(ctx context.Context, projectID, revision string) error
}

// Factory makes the Config of a project's sandboxes: the values of its file, those of the
// user's file for the rest, and GlobalDefaults for what neither says. It reads the files
// each time, so an edit counts from the next use on.
type Factory struct {
	files        Files
	defaultsFile DefaultsFile
	repository   Repository
	builtIn      Defaults
	maxCPUs      int
	archives     ImageArchives
	hostClaude   HostClaude
	skills       SkillChecker // May be nil: then only the number of skills is checked.
	// readingDefaults makes the newest path be the one that counts.
	readingDefaults sync.Mutex
}

// NewFactory returns a Factory. maxCPUs is how many this computer has.
func NewFactory(files Files, defaultsFile DefaultsFile, repository Repository, builtIn Defaults, maxCPUs int, archives ImageArchives, hostClaude HostClaude, skills SkillChecker) *Factory {
	builtIn.CPUs = min(builtIn.CPUs, maxCPUs)
	return &Factory{files: files, defaultsFile: defaultsFile, repository: repository, builtIn: builtIn, maxCPUs: maxCPUs, archives: archives, hostClaude: hostClaude, skills: skills}
}

// usable returns the settings, or an *InvalidError or ErrNotApproved.
func (s State) usable() (Config, error) {
	switch {
	case s.Invalid != nil:
		return Config{}, s.Invalid
	case !s.Approved:
		return Config{}, ErrNotApproved
	}
	return s.Config, nil
}

// State is what there is to know about a project's settings.
type State struct {
	File
	Path     string   // Of the file, also when there is none.
	Config   Config   // With the defaults. Empty when Invalid is set.
	Invalid  error    // An *InvalidError, or nil.
	Approved bool     // Also without a file.
	Defaults Defaults // Of the user, and the built-in ones for the rest.
	// ArchiveProblem is why the ImageArchive cannot be used. An *InvalidError, or nil.
	ArchiveProblem error
	// AgentNotes are about the agent folders that the settings name, for people to see beside
	// the lines. Only for settings that were approved and can be used.
	AgentNotes []skill.Note
}

func (f *Factory) look(ctx context.Context, in project.Project) (State, error) {
	defaults, err := f.lookAtDefaults(ctx)
	if err != nil {
		return State{}, err
	}
	file, err := f.files.Read(in.Folder)
	state := State{File: file, Path: filepath.Join(in.Folder, FilePath), Defaults: defaults.Effective, Invalid: defaults.Invalid}
	if err != nil {
		if !errors.Is(err, ErrInvalid) {
			return State{}, err
		}
		state.Invalid = err
	}
	if file.Settings.HostClaudePath != nil {
		state.Invalid = invalid("%s belongs to you, not to a project. Set it in Minke's settings, under Sandbox.", SettingHostClaudePath)
	}
	if !file.Exists {
		state.Approved = true
		if state.Invalid == nil {
			state.Config = Settings{}.withDefaults(state.Defaults)
		}
		return state, nil
	}
	if state.Approved, err = f.repository.IsApproved(ctx, in.ID, file.Revision); err != nil {
		return State{}, err
	}
	if state.Invalid == nil {
		switch err := f.checkSkills(ctx, in.Folder, file.Settings.Skills, true); {
		case errors.Is(err, ErrInvalid):
			state.Invalid = err
		case err != nil:
			return State{}, err
		}
	}
	if state.Invalid == nil {
		switch err := f.checkAgents(ctx, in.Folder, file.Settings.Agents, true); {
		case errors.Is(err, ErrInvalid):
			state.Invalid = err
		case err != nil:
			return State{}, err
		}
	}
	if state.Invalid == nil {
		config := file.Settings.withDefaults(state.Defaults)
		if state.Invalid = config.check(f.maxCPUs); state.Invalid == nil {
			state.Config = config
		}
	}
	if state.Invalid == nil && state.Config.ImageArchive != "" {
		archive, err := f.archives.Look(ctx, in.Folder, state.Config.ImageArchive)
		if err != nil && !errors.Is(err, ErrInvalid) {
			return State{}, err
		}
		if state.ArchiveProblem = err; err == nil {
			state.Config.Archive, state.Config.VMImage = archive, localImage(in.ID, archive.ID)
		}
	}
	return state, nil
}

// Projects finds a project.
type Projects interface {
	// GetByID returns project.ErrNotFound when there is none.
	GetByID(ctx context.Context, id string) (project.Project, error)
}

// Service shows and changes the settings of the projects.
type Service struct {
	factory          *Factory
	projects         Projects
	changing         keyedlocks.Locks // One change of a project at a time.
	changingDefaults sync.Mutex
}

// NewService returns a Service.
func NewService(factory *Factory, projects Projects) *Service {
	return &Service{factory: factory, projects: projects}
}

// Get reads a project's file.
func (s *Service) Get(ctx context.Context, projectID string) (State, error) {
	in, err := s.projects.GetByID(ctx, projectID)
	if err != nil {
		return State{}, err
	}
	return s.factory.noted(ctx, in)
}

// noted is look, with the notes on agent folders that a person looks at in Settings. Sessions
// do not need them, and so look leaves them out.
func (f *Factory) noted(ctx context.Context, in project.Project) (State, error) {
	state, err := f.look(ctx, in)
	if err != nil {
		return State{}, err
	}
	return f.withNotes(ctx, in, state)
}

func (f *Factory) withNotes(ctx context.Context, in project.Project, state State) (State, error) {
	if state.Invalid != nil || !state.Approved {
		return state, nil
	}
	var err error
	state.AgentNotes, err = f.agentNotes(ctx, in.Folder, state.Config.Agents)
	return state, err
}

// Change writes the settings into the project's file, which it creates if need be. What
// is nil in settings is taken out of the file. The user has written the result, so it
// needs no approval. For the same reason, a file that still needs one is refused: its
// other lines would be approved unseen.
func (s *Service) Change(ctx context.Context, projectID, expectedRevision string, settings Settings) (State, error) {
	in, err := s.projects.GetByID(ctx, projectID)
	if err != nil {
		return State{}, err
	}
	defer s.changing.Lock(projectID)()
	before, err := s.factory.look(ctx, in)
	switch {
	case err != nil:
		return State{}, err
	case before.Revision != expectedRevision:
		return State{}, ErrChanged
	case !before.Approved:
		return State{}, ErrNotApproved
	}
	if err := settings.withDefaults(before.Defaults).check(s.factory.maxCPUs); err != nil {
		return State{}, err
	}
	if err := s.factory.checkSkills(ctx, in.Folder, settings.Skills, true); err != nil {
		return State{}, err
	}
	if err := s.factory.checkAgents(ctx, in.Folder, settings.Agents, true); err != nil {
		return State{}, err
	}
	written, err := s.factory.files.Write(in.Folder, expectedRevision, settings)
	if err != nil {
		return State{}, err
	}
	// Also when the client has gone: nobody should be asked about their own change.
	if err := s.factory.repository.Approve(context.WithoutCancel(ctx), projectID, written.Revision); err != nil {
		return State{}, err
	}
	return s.factory.noted(ctx, in)
}

// Approve notes that the user has seen this content of the file, and agrees that it
// runs.
func (s *Service) Approve(ctx context.Context, projectID, revision string) (State, error) {
	in, err := s.projects.GetByID(ctx, projectID)
	if err != nil {
		return State{}, err
	}
	defer s.changing.Lock(projectID)()
	state, err := s.factory.look(ctx, in)
	switch {
	case err != nil:
		return State{}, err
	case !state.Exists || state.Revision != revision:
		return State{}, ErrChanged
	case state.Invalid != nil:
		return State{}, state.Invalid
	}
	if err := s.factory.repository.Approve(ctx, projectID, revision); err != nil {
		return State{}, err
	}
	state.Approved = true
	return s.factory.withNotes(ctx, in, state)
}
