package projects

// SandboxConfig is how a project wants its sandboxes: its .minke/sandbox.toml, with the
// defaults of all projects for what the file does not say.
type SandboxConfig struct {
	Path     string `json:"path" doc:"Absolute path of the file, also when there is none"`
	Exists   bool   `json:"exists" doc:"False: every setting has its default"`
	Revision string `json:"revision" doc:"Stands for the exact content. Empty without a file"`
	Approved bool   `json:"approved" doc:"False: the file is new or somebody edited it, and no sandbox starts until its content is approved"`
	Problem  string `json:"problem,omitempty" doc:"Why the file cannot be used"`

	Settings  SandboxSettings           `json:"settings" doc:"What the file says. Empty when it cannot be read"`
	Effective *EffectiveSandboxSettings `json:"effective,omitempty" doc:"What new sessions get. Missing when the file cannot be used"`
	Defaults  SandboxDefaults           `json:"defaults" doc:"What counts for a setting that is missing"`
}

// SandboxDefaults are the same for every project: those of the user, and Minke's own for
// the rest. The other settings are empty by default.
type SandboxDefaults struct {
	Image    string `json:"image"`
	Runtime  string `json:"runtime" enum:"docker,host"`
	MemoryMB int    `json:"memoryMb"`
	CPUs     int    `json:"cpus"`
}

// SandboxSettings is what a project can decide. A value that is missing has the default.
type SandboxSettings struct {
	Image    *string           `json:"image,omitempty" doc:"An image with git and claude in it. By default, a small one of Minke's own"`
	Runtime  *string           `json:"runtime,omitempty" doc:"docker, or host: new sessions work on this computer, and nothing restricts them. One that exists stays where it is"`
	MemoryMB *int              `json:"memoryMb,omitempty" doc:"The most memory it can use"`
	CPUs     *int              `json:"cpus,omitempty"`
	Setup    []string          `json:"setup,omitempty" doc:"Shell commands that run once in each new sandbox, in order"`
	Copy     []string          `json:"copy,omitempty" doc:"Files that Git ignores, copied from the project into each new worktree"`
	Caches   []string          `json:"caches,omitempty" doc:"Folders such as ~/.cache/app that the project's sandboxes share and keep"`
	Env      map[string]string `json:"env,omitempty" doc:"Variables. Not for secrets: the file is often committed"`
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
}

// SandboxDefaultSettings are the settings that make sense for every project.
type SandboxDefaultSettings struct {
	Image    *string `json:"image,omitempty"`
	Runtime  *string `json:"runtime,omitempty" doc:"docker or host"`
	MemoryMB *int    `json:"memoryMb,omitempty"`
	CPUs     *int    `json:"cpus,omitempty"`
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
