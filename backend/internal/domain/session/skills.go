package session

import (
	"context"
	"errors"
	"slices"

	"github.com/cgund98/minke/backend/internal/domain/project"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
	sandboxconfig "github.com/cgund98/minke/backend/internal/domain/sandbox/config"
	"github.com/cgund98/minke/backend/internal/domain/skill"
)

// ErrNoSuchSkill is for a name that no skill of the session has.
var ErrNoSuchSkill = errors.New("no such skill")

// SkillItem is a skill that a person can ask for.
type SkillItem struct {
	// Name is what the agent calls it. A later skill with a name that an earlier one has
	// gets the name of its folder in front of it, as the agent does.
	Name         string
	Description  string
	ArgumentHint string
	Group        skill.Group
	// Source says where it comes from: the folder that a setting names.
	Source string
	// File is the SKILL.md that holds it, on this computer.
	File string
	// Available says that the session's sandbox has it. A skill that a setting names is only
	// there after a rebuild.
	Available bool
	Problems  []string
	Warnings  []string
}

// ProjectSkills lists the skills that sessions of the project can use. Skills that the
// settings name wait for an approval of the settings; until then, only those that the agent
// reads by itself are in the list.
func (s *Service) ProjectSkills(ctx context.Context, projectID string) ([]SkillItem, error) {
	in, err := s.projects.GetByID(ctx, projectID)
	if err != nil {
		return nil, err
	}
	return s.skillsOf(ctx, in, in.Folder, nil)
}

// SessionSkills lists the skills of a session, and says which of them its sandbox has.
func (s *Service) SessionSkills(ctx context.Context, id string) ([]SkillItem, error) {
	session, err := s.get(ctx, id)
	if err != nil {
		return nil, err
	}
	in, err := s.projects.GetByID(ctx, session.ProjectID)
	if err != nil {
		return nil, err
	}
	found, err := s.sandboxes.Details(ctx, id)
	if err != nil {
		return nil, err
	}
	has := &found.Spec.Skills
	switch {
	case !found.Runtime.Isolated():
		has = &[]sandbox.ListedSkill{} // The agent on this computer gets only the folders it reads itself.
	case found.Spec.Dir == "":
		has = nil // No sandbox has been made yet, so it will be made with these.
	}
	// The agent reads the skills of the folder that it works in, which is the worktree.
	return s.skillsOf(ctx, in, session.Folder(), has)
}

// SkillFile returns the SKILL.md of a skill that the session offers.
func (s *Service) SkillFile(ctx context.Context, id, name string) (string, error) {
	items, err := s.SessionSkills(ctx, id)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(items, func(i SkillItem) bool { return i.Name == name })
	if i < 0 || items[i].File == "" || s.skills == nil {
		return "", ErrNoSuchSkill
	}
	return s.skills.Text(items[i].File)
}

// skillsOf builds the list. seen is the folder whose .claude/skills the agent reads. has is what a sandbox has, or nil when there is none to ask.
func (s *Service) skillsOf(ctx context.Context, in project.Project, seen string, has *[]sandbox.ListedSkill) ([]SkillItem, error) {
	if s.skills == nil {
		return nil, nil
	}
	var items []SkillItem
	taken := map[string]bool{}
	add := func(item SkillItem, slug string) {
		if taken[item.Name] && slug != "" {
			item.Name = slug + ":" + item.Name
		}
		taken[item.Name] = true
		items = append(items, item)
	}
	for _, found := range s.skills.Discover(seen) {
		item := SkillItem{
			Name: found.Name, Description: found.Meta.Description, ArgumentHint: found.Meta.ArgumentHint,
			Group: found.Group, File: found.File, Available: true, Problems: found.Meta.Problems,
		}
		if found.Meta.Hidden {
			continue
		}
		add(item, "")
	}
	config, err := s.configs.ForRuntime(ctx, in, "")
	if errors.Is(err, sandboxconfig.ErrInvalid) || errors.Is(err, sandboxconfig.ErrNotApproved) {
		return items, nil
	}
	if err != nil {
		return nil, err
	}
	result, err := s.skills.Resolve(ctx, in.Folder, config.Skills)
	if err != nil {
		var refused *skill.RefusedError
		if errors.As(err, &refused) {
			return items, nil // The settings say what is wrong.
		}
		return nil, err
	}
	for _, listed := range result.Listed {
		if listed.Meta.Hidden {
			continue
		}
		group := skill.GroupYours
		if listed.Entry.FromProject {
			group = skill.GroupProject
		}
		item := SkillItem{
			Name: listed.Name, Description: listed.Meta.Description, ArgumentHint: listed.Meta.ArgumentHint,
			Group: group, Source: listed.Entry.Path, File: listed.File, Available: true,
			Problems: listed.Meta.Problems, Warnings: listed.Warnings,
		}
		if has != nil {
			item.Available = slices.ContainsFunc(*has, func(h sandbox.ListedSkill) bool {
				return h.Name == listed.Name && h.Slug == listed.Slug && h.Source == listed.Folder
			})
		}
		add(item, listed.Slug)
	}
	return items, nil
}

// CheckSkill returns ErrNoSuchSkill when the session does not offer a skill of this name. What the
// CLI does with other names is not for a message to choose: "clear" would run, and the chat would
// not show it.
func (s *Service) CheckSkill(ctx context.Context, id, name string) error {
	items, err := s.SessionSkills(ctx, id)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(items, func(i SkillItem) bool { return i.Name == name && i.Available }) {
		return ErrNoSuchSkill
	}
	return nil
}
