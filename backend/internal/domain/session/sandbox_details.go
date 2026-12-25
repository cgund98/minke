package session

import (
	"context"
	"errors"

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
	return details, nil
}
