package session

import (
	"context"
	"errors"
	"slices"

	"github.com/cgund98/minke/backend/internal/domain/project"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
	sandboxconfig "github.com/cgund98/minke/backend/internal/domain/sandbox/config"
)

// SettingsState compares a sandbox with the project's settings as they are now.
type SettingsState string

// The states.
const (
	SettingsCurrent     SettingsState = "current" // Also of a sandbox that has no settings.
	SettingsChanged     SettingsState = "changed" // They apply when the sandbox is made again.
	SettingsNotApproved SettingsState = "not_approved"
	SettingsInvalid     SettingsState = "invalid"
)

// SandboxDetails are the details of a session's sandbox.
type SandboxDetails struct {
	sandbox.Details
	Settings SettingsState
	// SettingsProblem says why they cannot be used, for people.
	SettingsProblem string
	// SkillsChanged says that the skills which the settings name are not those that the
	// sandbox was made with. Unlike other settings, they wait for a rebuild that the user asks
	// for.
	SkillsChanged bool
}

// SandboxDetails measures the session's sandbox, and reads the project's settings.
func (s *Service) SandboxDetails(ctx context.Context, id string) (SandboxDetails, error) {
	session, err := s.get(ctx, id)
	if err != nil {
		return SandboxDetails{}, err
	}
	found, err := s.sandboxes.Details(ctx, id)
	if err != nil {
		return SandboxDetails{}, err
	}
	details := SandboxDetails{Details: found, Settings: SettingsCurrent}
	if !found.Runtime.Isolated() {
		return details, nil
	}
	in, err := s.projects.GetByID(ctx, session.ProjectID)
	if err != nil {
		return SandboxDetails{}, err
	}
	config, err := s.configs.ForRuntime(ctx, in, found.Runtime)
	switch {
	case errors.Is(err, sandboxconfig.ErrInvalid):
		details.Settings, details.SettingsProblem = SettingsInvalid, err.Error()
	case errors.Is(err, sandboxconfig.ErrNotApproved):
		details.Settings, details.SettingsProblem = SettingsNotApproved, err.Error()
	case err != nil:
		return SandboxDetails{}, err
	case found.Spec.Dir != "" && !config.HasMade(in.ID, found.Runtime, found.Spec, found.Setup):
		details.Settings = SettingsChanged
	}
	if err == nil && found.Spec.Dir != "" {
		details.SkillsChanged = s.skillsChanged(ctx, in, config, found.Spec)
	}
	return details, nil
}

// skillsChanged compares the skills that the settings name now with those that the sandbox has.
// A path that cannot be used now is for the settings to say.
func (s *Service) skillsChanged(ctx context.Context, in project.Project, config sandboxconfig.Config, spec sandbox.Spec) bool {
	if s.skills == nil {
		return false
	}
	found, err := s.skills.Resolve(ctx, in.Folder, config.Skills)
	if err != nil {
		return false
	}
	agents, err := s.skills.ResolveAgents(ctx, in.Folder, config.Agents)
	if err != nil {
		return false
	}
	now := make([]sandbox.ListedSkill, 0, len(found.Listed)+len(agents.Listed))
	for _, l := range found.Listed {
		now = append(now, sandbox.ListedSkill{Name: l.Name, Slug: l.Slug, Source: l.Folder})
	}
	for _, l := range agents.Listed {
		now = append(now, sandbox.ListedSkill{Name: l.Name, Agent: true, Slug: l.Slug, Source: l.File})
	}
	has := make([]sandbox.ListedSkill, len(spec.Skills))
	for i, l := range spec.Skills {
		has[i] = sandbox.ListedSkill{Name: l.Name, Agent: l.Agent, Slug: l.Slug, Source: l.Source} // Not where it is in the sandbox.
	}
	return !slices.Equal(now, has)
}
