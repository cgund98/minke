package projects

import "time"

// SandboxConfig is how a project wants its sandboxes: its .minke/sandbox.toml, with the
// defaults of all projects for what the file does not say.
type SandboxConfig struct {
	Path     string `json:"path" doc:"Absolute path of the file, also when there is none"`
	Exists   bool   `json:"exists" doc:"False: every setting has its default"`
	Revision string `json:"revision" doc:"Stands for the exact content. Empty without a file"`
	Approved bool   `json:"approved" doc:"False: the file is new or somebody edited it, and no sandbox starts until its content is approved"`
	Problem  string `json:"problem,omitempty" doc:"Why new sessions cannot start with these settings"`

	Settings  SandboxSettings           `json:"settings" doc:"What the file says. Empty when it cannot be read"`
	Effective *EffectiveSandboxSettings `json:"effective,omitempty" doc:"What new sessions get. Missing when the file cannot be used"`
	Defaults  SandboxDefaults           `json:"defaults" doc:"What counts for a setting that is missing"`

	ImageArchive        *ImageArchive `json:"imageArchive,omitempty" doc:"The image in the settings' imageArchive. Missing without one, or when it cannot be used"`
	ImageArchiveCommand string        `json:"imageArchiveCommand" doc:"A command that builds such a file, for this computer's processor"`

	AgentNotes []AgentNote `json:"agentNotes,omitempty" doc:"What a person should know about a line of agents that works only in part: a folder that is not there, or a file that was skipped. Only for settings that are approved and can be used"`
}

// AgentNote is something to show beside a line of the agents setting.
type AgentNote struct {
	Entry       string `json:"entry" doc:"The line, as written"`
	FromProject bool   `json:"fromProject" doc:"The line is in the project's file, and not in the user's"`
	Message     string `json:"message" doc:"A sentence for people"`
}

// ImageArchive is an image that the user has built into a file.
type ImageArchive struct {
	ID        string    `json:"id" doc:"Of the image: sha256 and its digest. The same image in another file has the same one"`
	SizeBytes int64     `json:"sizeBytes"`
	BuiltAt   time.Time `json:"builtAt" doc:"When the file was written"`
}

// SandboxDefaults are the same for every project: those of the user, and Minke's own for
// the rest. The other settings are empty by default.
type SandboxDefaults struct {
	Image    string `json:"image"`
	VMImage  string `json:"vmImage" doc:"The image in a VM. It is another one only when the user has named none"`
	Runtime  string `json:"runtime" enum:"docker,microvm,host"`
	MemoryMB int    `json:"memoryMb"`
	CPUs     int    `json:"cpus"`
}

// SandboxSettings is what a project can decide. A value that is missing has the default.
type SandboxSettings struct {
	Image        *string           `json:"image,omitempty" doc:"An image with git and claude in it. By default, a small one of Minke's own"`
	ImageArchive *string           `json:"imageArchive,omitempty" doc:"A .tar file with an image, for VMs, where it wins over image. A path that starts at the project, or a full one"`
	Runtime      *string           `json:"runtime,omitempty" doc:"docker, microvm: a small virtual machine for each session, with a Docker of its own, or host: new sessions work on this computer, and nothing restricts them. One that exists stays where it is, until the user changes it"`
	MemoryMB     *int              `json:"memoryMb,omitempty" doc:"The most memory it can use"`
	CPUs         *int              `json:"cpus,omitempty"`
	Setup        []string          `json:"setup,omitempty" doc:"Shell commands that run once in each new sandbox, in order"`
	Copy         []string          `json:"copy,omitempty" doc:"Files that Git ignores, copied from the project into each new worktree"`
	Caches       []string          `json:"caches,omitempty" doc:"Folders such as ~/.cache/app that outlive a sandbox. The containers of a project share them, and each VM has its own"`
	Env          map[string]string `json:"env,omitempty" doc:"Variables. Not for secrets: the file is often committed"`
	Skills       []string          `json:"skills,omitempty" doc:"Folders of skills, which the agent can read in the sandbox. Each is searched two levels down for SKILL.md files, and the folder of each skill found is mounted read-only. A path inside the project, or one that starts with ~/ or $HOME/. They add up with the user's own"`
	Agents       []string          `json:"agents,omitempty" doc:"Folders of agent files, which Claude can use as subagents in the sandbox. The .md files directly in each folder are mounted read-only, one by one. A path inside the project, or one that starts with ~/ or $HOME/. They add up with the user's own"`
}

// EffectiveSandboxSettings are the settings with the defaults filled in.
type EffectiveSandboxSettings struct {
	Image    string            `json:"image"`
	Runtime  string            `json:"runtime"`
	MemoryMB int               `json:"memoryMb"`
	CPUs     int               `json:"cpus"`
	Setup    []string          `json:"setup" nullable:"false"`
	Copy     []string          `json:"copy" nullable:"false"`
	Caches   []string          `json:"caches" nullable:"false"`
	Env      map[string]string `json:"env"`
}

// SandboxDefaultsFile holds the user's own defaults, for what a project does not say.
type SandboxDefaultsFile struct {
	Path     string                 `json:"path" doc:"Absolute path of the file, also when there is none"`
	Exists   bool                   `json:"exists"`
	Revision string                 `json:"revision" doc:"Stands for the exact content. Empty without a file"`
	Problem  string                 `json:"problem,omitempty" doc:"Why the file cannot be used. No project can start a sandbox until it is repaired"`
	Settings SandboxDefaultSettings `json:"settings" doc:"What the file says. Empty when it cannot be read"`
	Defaults SandboxDefaults        `json:"defaults" doc:"Minke's own, for a setting that is missing"`

	FoundClaudePath string `json:"foundClaudePath,omitempty" doc:"The CLI for sessions on this computer when hostClaudePath is missing. Missing when there is none"`

	AgentNotes []AgentNote `json:"agentNotes,omitempty" doc:"As in a project's settings, for the lines of this file"`
}

// SandboxDefaultSettings are the settings that make sense for every project.
type SandboxDefaultSettings struct {
	Image    *string  `json:"image,omitempty"`
	Runtime  *string  `json:"runtime,omitempty" doc:"docker, microvm, or host"`
	MemoryMB *int     `json:"memoryMb,omitempty"`
	CPUs     *int     `json:"cpus,omitempty"`
	Skills   []string `json:"skills,omitempty" doc:"Folders of skills, for every project, searched as in a project's file. A full path, or one that starts with ~/ or $HOME/. They add up with those of each project"`
	Agents   []string `json:"agents,omitempty" doc:"Folders of agent files, for every project, as in a project's file. A full path, or one that starts with ~/ or $HOME/. They add up with those of each project"`

	HostClaudePath *string `json:"hostClaudePath,omitempty" doc:"Where Claude's CLI is, for sessions that run directly on this computer. A full path, or one that starts with ~/. Counts from its next start on"`
}

// SandboxDefaultsChange replaces the user's defaults.
type SandboxDefaultsChange struct {
	ExpectedRevision string                 `json:"expectedRevision" doc:"The revision that the change is based on. Empty when there was no file"`
	Settings         SandboxDefaultSettings `json:"settings" doc:"All of them. One that is missing is taken out of the file"`
}

// SandboxDefaultsOutput is a response with the user's defaults.
type SandboxDefaultsOutput struct{ Body SandboxDefaultsFile }

// ChangeSandboxDefaultsInput is the request of PUT /api/v1/sandbox-defaults.
type ChangeSandboxDefaultsInput struct{ Body SandboxDefaultsChange }

// SandboxConfigChange replaces the settings of a project.
type SandboxConfigChange struct {
	ExpectedRevision string          `json:"expectedRevision" doc:"The revision that the change is based on. Empty when there was no file"`
	Settings         SandboxSettings `json:"settings" doc:"All settings. One that is missing is taken out of the file, and gets the default"`
}

// SandboxConfigApproval agrees to one content of the file.
type SandboxConfigApproval struct {
	Revision string `json:"revision" minLength:"1" doc:"The revision that the user has seen"`
}

// SandboxConfigOutput is a response with the settings of a project.
type SandboxConfigOutput struct{ Body SandboxConfig }

// SandboxConfigInput is the request of GET /api/v1/projects/{projectId}/sandbox-config.
type SandboxConfigInput struct {
	ProjectInput
	Runtime string `query:"runtime" enum:"host,docker,microvm" doc:"What the session will choose instead of the project's. effective and problem are about that one then"`
}

// ChangeSandboxConfigInput is the request of PUT /api/v1/projects/{projectId}/sandbox-config.
type ChangeSandboxConfigInput struct {
	ProjectInput
	Body SandboxConfigChange
}

// ApproveSandboxConfigInput is the request of
// POST /api/v1/projects/{projectId}/sandbox-config/approve.
type ApproveSandboxConfigInput struct {
	ProjectInput
	Body SandboxConfigApproval
}

// SandboxRuntime is something that can run sandboxes, as it is on this computer now.
type SandboxRuntime struct {
	Runtime   string `json:"runtime" enum:"docker,microvm,host"`
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty" doc:"Why it cannot be used, for people"`
}

// SandboxRuntimeList has all runtimes.
type SandboxRuntimeList struct {
	Runtimes []SandboxRuntime `json:"runtimes" nullable:"false"`
}

// SandboxRuntimesOutput is the response of GET /api/v1/sandbox-runtimes.
type SandboxRuntimesOutput struct{ Body SandboxRuntimeList }
