// Package projects defines the public contract of the projects.
package projects

import "time"

// Project is a Git repository that sessions work in.
type Project struct {
	ID         string    `json:"id"`
	Name       string    `json:"name" doc:"The folder's name. Two projects can have the same"`
	Folder     string    `json:"folder" doc:"Absolute path of the repository"`
	CreatedAt  time.Time `json:"createdAt"`
	LastUsedAt time.Time `json:"lastUsedAt" doc:"When it was opened, or a session in it was added"`
}

// ProjectFolder names a folder on the computer that runs Minke.
type ProjectFolder struct {
	Folder string `json:"folder" minLength:"1" maxLength:"4096" doc:"Full path of the top folder of a Git repository. It may start with ~"`
}

// ProjectList is all projects, the most recently used first.
type ProjectList struct {
	Projects []Project `json:"projects" nullable:"false"`
}

// OpenInput is the request of POST /api/v1/projects.
type OpenInput struct{ Body ProjectFolder }

// ProjectOutput is a response with one project.
type ProjectOutput struct{ Body Project }

// ListOutput is the response of GET /api/v1/projects.
type ListOutput struct{ Body ProjectList }

// ProjectInput names a project.
type ProjectInput struct {
	ProjectID string `path:"projectId" minLength:"1" maxLength:"64"`
}

// BranchList is the local branches of a project, the one with the newest commit first.
type BranchList struct {
	Branches []string `json:"branches" nullable:"false"`
	Default  string   `json:"default,omitempty" doc:"What new work starts from, if nothing else is chosen"`
}

// BranchListOutput is the response of GET /api/v1/projects/{projectId}/branches.
type BranchListOutput struct{ Body BranchList }
