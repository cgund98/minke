// Package sessions defines the public contract of the sessions and their
// sandboxes.
package sessions

import "time"

// Session is an agent's work in a project.
type Session struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"projectId"`
	Name      string    `json:"name"`
	Folder    string    `json:"folder" doc:"Absolute path of the folder that the agent works in"`
	Archived  bool      `json:"archived"`
	CreatedAt time.Time `json:"createdAt"`
}

// NewSession says what a new session is.
type NewSession struct {
	ProjectID string `json:"projectId" minLength:"1" maxLength:"64"`
	Name      string `json:"name" doc:"A name that a Git branch can have. Used once per project"`
}

// SessionChanges are what to change of a session. A missing field stays as it is.
type SessionChanges struct {
	Name     *string `json:"name,omitempty" doc:"Any text of up to 80 characters. Used once per project"`
	Archived *bool   `json:"archived,omitempty"`
}

// SessionList is all sessions, oldest first.
type SessionList struct {
	Sessions []Session `json:"sessions" nullable:"false"`
}

// SessionInput names a session.
type SessionInput struct {
	SessionID string `path:"sessionId" pattern:"^[A-Za-z0-9_-]{1,64}$" doc:"Chosen by whoever adds the session"`
}

// PutInput is the request of PUT /api/v1/sessions/{sessionId}.
type PutInput struct {
	SessionInput
	Body NewSession
}

// PatchInput is the request of PATCH /api/v1/sessions/{sessionId}.
type PatchInput struct {
	SessionInput
	Body SessionChanges
}

// SessionOutput is a response with one session.
type SessionOutput struct{ Body Session }

// ListOutput is the response of GET /api/v1/sessions.
type ListOutput struct{ Body SessionList }

// SandboxState is what a session's sandbox does.
type SandboxState struct {
	Phase     string          `json:"phase" enum:"unavailable,working,setting_up,setup_failed,failed,running,stopped,deleting"`
	Since     *time.Time      `json:"since,omitempty" doc:"Missing when unknown"`
	Operation string          `json:"operation,omitempty" doc:"The command under way"`
	Stage     string          `json:"stage,omitempty" doc:"What the command is at"`
	StopCause string          `json:"stopCause,omitempty" doc:"Why it is not running"`
	Isolated  bool            `json:"isolated" doc:"False: programs can do all that the user can do"`
	Failure   *SandboxFailure `json:"failure,omitempty"`
}

// SandboxFailure is why the last command did not work.
type SandboxFailure struct {
	Stage   string    `json:"stage"`
	Message string    `json:"message"`
	Log     string    `json:"log,omitempty" doc:"The end of the output"`
	At      time.Time `json:"at"`
}

// SandboxInput is the request of POST /api/v1/sessions/{sessionId}/sandbox/{command}.
type SandboxInput struct {
	SessionInput
	Command string `path:"command" enum:"start,stop,restart,rebuild,retry"`
}

// SandboxOutput is a response with the state of a sandbox.
type SandboxOutput struct{ Body SandboxState }
