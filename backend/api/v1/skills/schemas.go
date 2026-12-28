// Package skills is what the API says about the skills that a person can ask an agent for.
package skills

import "github.com/cgund98/minke/backend/api/v1/sessions"

// Skill is one skill that a message can ask for.
type Skill struct {
	Name         string   `json:"name" doc:"What the agent calls it. A later skill with the name of an earlier one has its folder's name in front, like in the agent"`
	Description  string   `json:"description,omitempty"`
	ArgumentHint string   `json:"argumentHint,omitempty" doc:"What the skill's file says about the words that go with it, as written"`
	Group        string   `json:"group" enum:"project,yours" doc:"Where it comes from: this project, or the person's own"`
	Source       string   `json:"source,omitempty" doc:"The folder that a setting names. Missing for a skill that the agent reads by itself"`
	HasFile      bool     `json:"hasFile" doc:"Whether the file can be shown"`
	Available    bool     `json:"available" doc:"Whether the session's sandbox has it. A skill that was just listed is there after the sandbox is made again"`
	Problems     []string `json:"problems" nullable:"false" doc:"What is wrong with the file. The skill may still work"`
	Warnings     []string `json:"warnings" nullable:"false" doc:"What a person should look at, for example a folder with very many files"`
}

// SkillList is the skills in the order they are shown, a group after another.
type SkillList struct {
	Skills []Skill `json:"skills" nullable:"false"`
}

// ProjectInput is the request of GET /api/v1/projects/{projectId}/skills.
type ProjectInput struct {
	ProjectID string `path:"projectId" minLength:"1" maxLength:"64"`
}

// ListOutput is the response of both lists.
type ListOutput struct{ Body SkillList }

// FileInput is the request of GET /api/v1/sessions/{sessionId}/skills/{name}/file.
type FileInput struct {
	sessions.SessionInput
	Name string `path:"name" pattern:"^\\S+$" maxLength:"128"`
}

// SkillText is the SKILL.md of a skill.
type SkillText struct {
	Kind string `json:"kind" enum:"text"`
	Text string `json:"text" doc:"The file. Bytes that are not UTF-8 are replaced"`
}

// FileOutput is its response.
type FileOutput struct{ Body SkillText }
