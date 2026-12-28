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
	Location  string    `json:"location" enum:"worktree,project" doc:"project: it works in the project's own folder, on this computer. It has no worktree and no branch, and all requests about its branch and code review are refused"`
	// Branch does not change when the session is renamed.
	Branch     string             `json:"branch,omitempty" doc:"The branch that was made for it. Missing without a worktree"`
	BaseBranch string             `json:"baseBranch,omitempty" doc:"The branch that it started from. Missing without a worktree"`
	Worktree   WorktreeStatus     `json:"worktree" doc:"In the project's folder, only whether that is there: ready or project_missing"`
	CodeReview *CodeReviewSummary `json:"codeReview,omitempty" doc:"Missing when none is known"`
	Isolated   bool               `json:"isolated" doc:"False: the agent works on this computer itself, and can do all that the user can do"`
	Runtime    string             `json:"runtime,omitempty" doc:"What runs its sandbox: host, docker, or microvm. The user can change it"`
	Terminals  []SessionTerminal  `json:"terminals" nullable:"false" doc:"Those that are open, by number"`
	Deletion   *Deletion          `json:"deletion,omitempty" doc:"Missing unless it is being deleted. Then nothing else can be done with it"`
}

// Deletion is how far the deletion of a session is.
type Deletion struct {
	State     string           `json:"state" enum:"working,waiting,needs_you" doc:"waiting is for what runs its sandbox to answer"`
	CanCancel bool             `json:"canCancel" doc:"Nothing is deleted yet, and no step runs"`
	Problem   *DeletionProblem `json:"problem,omitempty" doc:"Only with needs_you"`
}

// DeletionProblem is what a person has to decide or solve.
type DeletionProblem struct {
	Kind    string `json:"kind" enum:"changes,project_missing,sandbox,worktree,files"`
	Message string `json:"message" doc:"For people"`
	Folder  string `json:"folder,omitempty" doc:"What is left, and where"`
	Files   int    `json:"files,omitempty" doc:"Not committed. Only for changes"`
	Commits int    `json:"commits,omitempty" doc:"That no branch holds. Only for changes"`
}

// SessionTerminal is a terminal of a session.
type SessionTerminal struct {
	ID     string `json:"id"`
	Number int    `json:"number" doc:"For people"`
}

// WorktreeStatus is whether a session's worktree can be used, and what it holds.
type WorktreeStatus struct {
	Condition   string         `json:"condition" enum:"creating,create_failed,project_missing,missing,disconnected,unrecognized,ready"`
	Failure     string         `json:"failure,omitempty" doc:"Why it was not created or restored: a line, and maybe Git's output below"`
	NothingLeft bool           `json:"nothingLeft,omitempty" doc:"Its branch is gone too, so it cannot be restored"`
	Summary     *BranchSummary `json:"summary,omitempty" doc:"Missing until the branch was read"`
}

// BranchSummary is the state of a session's branch in a few numbers.
type BranchSummary struct {
	Files    int  `json:"files" doc:"Not committed"`
	Added    int  `json:"added"`
	Removed  int  `json:"removed"`
	ToPush   int  `json:"toPush" doc:"Commits that origin does not have"`
	Replaced int  `json:"replaced" doc:"Commits on origin that the next push replaces"`
	Problem  bool `json:"problem" doc:"The last step was stopped"`
	Pushed   bool `json:"pushed" doc:"Origin has exactly the commits that are here"`
	Paused   bool `json:"paused" doc:"A rebase waits at a conflict"`
	Rebased  bool `json:"rebased" doc:"It was rebased, and not pushed since"`
	Behind   int  `json:"behind" doc:"New commits of the source branch"`
}

// CodeReviewSummary is the state of a session's code review in a few words.
type CodeReviewSummary struct {
	Reference string `json:"reference" doc:"Such as #219"`
	Status    string `json:"status" enum:"open,merged,closed"`
	Approved  bool   `json:"approved"`
	Comments  int    `json:"comments" doc:"That the agent was not sent"`
	Failed    int    `json:"failed" doc:"Failed checks that the agent was not sent"`
}

// NewSession says what a new session is.
type NewSession struct {
	ProjectID  string `json:"projectId" minLength:"1" maxLength:"64"`
	Name       string `json:"name" doc:"Used once per project. With a worktree, one that a Git branch can have: it names the branch and worktree too"`
	Location   string `json:"location,omitempty" enum:"worktree,project" default:"worktree" doc:"Where it works: in a worktree of its own, or in the project's own folder. There, runtime is host"`
	BaseBranch string `json:"baseBranch,omitempty" maxLength:"1024" doc:"The local branch to start from. Required for a worktree, and only used there"`
	Runtime    string `json:"runtime,omitempty" enum:"host,docker,microvm" doc:"What runs its sandbox. Missing: what the project's settings say. host is this computer itself, where the agent can do all that the user can do"`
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

// DeleteInput is the request of DELETE /api/v1/sessions/{sessionId}.
type DeleteInput struct {
	SessionInput
	Worktree string `query:"worktree" enum:"remove,discard,keep" default:"remove" doc:"remove refuses when something would be lost. discard removes the worktree with its changes. keep leaves it"`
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
	StopCause string          `json:"stopCause,omitempty" doc:"Why it is not running: asked, idle, outside, runtime, or out_of_memory"`
	Runtime   string          `json:"runtime" doc:"What runs it: host, which is this computer itself, docker, or microvm"`
	Isolated  bool            `json:"isolated" doc:"False: programs can do all that the user can do"`
	Failure   *SandboxFailure `json:"failure,omitempty"`
	Elsewhere bool            `json:"elsewhere,omitempty" doc:"It is unavailable because another Docker answers than the one that has it. A rebuild makes a new one there"`
	Reason    string          `json:"reason,omitempty" doc:"Why it is unavailable, for people"`
}

// SandboxFailure is why the last command did not work.
type SandboxFailure struct {
	Stage   string    `json:"stage"`
	Message string    `json:"message"`
	Log     string    `json:"log,omitempty" doc:"The end of the output"`
	At      time.Time `json:"at"`
}

// SandboxDetails is what there is to know about a sandbox beyond its state.
type SandboxDetails struct {
	RuntimeName string `json:"runtimeName" doc:"What runs it, for people"`
	Name        string `json:"name,omitempty" doc:"Its name in the runtime. Missing without one of its own"`
	ID          string `json:"id,omitempty" doc:"Its ID in the runtime"`
	Image       string `json:"image,omitempty"`
	// MemoryUsedMB is measured for this answer.
	MemoryUsedMB  *int           `json:"memoryUsedMb,omitempty" doc:"Missing when it does not run"`
	MemoryLimitMB int            `json:"memoryLimitMb,omitempty" doc:"Missing: no limit"`
	CPUs          int            `json:"cpus,omitempty" doc:"Missing: no limit"`
	Ports         []SandboxPort  `json:"ports" nullable:"false" doc:"The servers in it"`
	Mounts        []SandboxMount `json:"mounts" nullable:"false" doc:"What it sees of this computer. For one that isolates, there is nothing else"`
	Setup         []SetupCommand `json:"setup" nullable:"false" doc:"The project's commands, in order"`
	Settings      string         `json:"settings" enum:"current,changed,not_approved,invalid" doc:"The project's settings as they are now, compared with what it was made of. Changed ones apply when it is made again"`
	// SettingsProblem goes with the last two.
	SettingsProblem string `json:"settingsProblem,omitempty" doc:"Why the settings cannot be used"`
	DockerProblem   string `json:"dockerProblem,omitempty" doc:"Why a VM that runs has no Docker of its own"`
	// SkillsChanged is apart from Settings: it never interrupts the agent.
	SkillsChanged bool `json:"skillsChanged" doc:"The skills that the settings name are not those that it was made with. They are there after it is made again, which a person asks for"`
}

// SandboxPort is a server in a sandbox. It is reached on this computer only.
type SandboxPort struct {
	Inside  int `json:"inside" doc:"The port in the sandbox"`
	Outside int `json:"outside" doc:"The port of localhost on this computer that leads to it"`
}

// SandboxMount is something of this computer that a sandbox sees.
type SandboxMount struct {
	Purpose string `json:"purpose" doc:"What it is, for people"`
	Path    string `json:"path" doc:"Where it is on this computer, or in the sandbox for a cache"`
	Access  string `json:"access" enum:"read,write"`
}

// SetupCommand is a line of the project's setup.
type SetupCommand struct {
	Command string `json:"command"`
	Done    bool   `json:"done" doc:"It has succeeded in this sandbox"`
}

// SandboxDetailsOutput is a response with the details of a sandbox.
type SandboxDetailsOutput struct{ Body SandboxDetails }

// SandboxInput is the request of POST /api/v1/sessions/{sessionId}/sandbox/{command}.
type SandboxInput struct {
	SessionInput
	Command string `path:"command" enum:"start,stop,restart,rebuild,retry"`
}

// SandboxRuntimeChoice says what is to run a session's sandbox.
type SandboxRuntimeChoice struct {
	Runtime string `json:"runtime" enum:"host,docker,microvm" doc:"host is this computer itself, where the agent can do all that the user can do"`
}

// SandboxRuntimeInput is the request of PUT /api/v1/sessions/{sessionId}/sandbox/runtime.
type SandboxRuntimeInput struct {
	SessionInput
	Body SandboxRuntimeChoice
}

// SandboxOutput is a response with the state of a sandbox.
type SandboxOutput struct{ Body SandboxState }
