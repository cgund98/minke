// Package branches is what the API says about the branch of a session.
package branches

// ChangedFile is how much changed in one file.
type ChangedFile struct {
	Path    string `json:"path"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
	Binary  bool   `json:"binary" doc:"Then no lines were counted"`
}

// CommitMessage is the text of a commit.
type CommitMessage struct {
	Subject string `json:"subject" maxLength:"1000"`
	Body    string `json:"body" maxLength:"100000"`
}

// BranchCommit is one commit.
type BranchCommit struct {
	SHA string `json:"sha"`
	CommitMessage
	Author string        `json:"author"`
	Ours   bool          `json:"ours" doc:"Made with the name that Git has for the user here. The agent uses the same"`
	Ahead  bool          `json:"ahead" doc:"Origin does not have it"`
	Files  []ChangedFile `json:"files" nullable:"false" doc:"Empty for a merge"`
}

// BranchProblem is why the last step was stopped.
type BranchProblem struct {
	Kind    string `json:"kind" enum:"commit_hook,push_hook,commit,push,conflict"`
	Message string `json:"message" doc:"For people. Text between backticks is code"`
	Output  string `json:"output" doc:"The end of what Git and the hooks said"`
}

// BranchState is everything about the branch of a session. Lists have the newest first.
type BranchState struct {
	Name       string `json:"name"`
	Base       string `json:"base" doc:"The branch that the session started from"`
	BaseExists bool   `json:"baseExists"`
	Head       string `json:"head" doc:"The commit that the branch is at"`
	Origin     string `json:"origin,omitempty" doc:"The commit that origin's branch was at when Git last heard of it. Missing if it was never pushed"`
	HasOrigin  bool   `json:"hasOrigin" doc:"Whether the repository has a remote called origin"`

	Files    []ChangedFile  `json:"files" nullable:"false" doc:"What is not committed. New files count"`
	Commits  []BranchCommit `json:"commits" nullable:"false" doc:"What the base does not have"`
	Replaced []BranchCommit `json:"replaced" nullable:"false" doc:"Our own commits on origin that the next push replaces"`
	Theirs   []BranchCommit `json:"theirs" nullable:"false" doc:"What somebody else has pushed and the branch does not have"`

	Blocked    string `json:"blocked,omitempty" doc:"Why no step is possible, as a sentence. Such as another branch that is checked out"`
	CanRewrite bool   `json:"canRewrite" doc:"Whether changes can be folded in and commits squashed"`
	CanReword  bool   `json:"canReword" doc:"Whether the message of the newest commit can be changed"`
	Undoable   string `json:"undoable,omitempty" enum:"fold,squash,new message" doc:"What undo takes back"`

	CommitDraft CommitMessage  `json:"commitDraft" doc:"A suggestion for a new commit"`
	SquashDraft CommitMessage  `json:"squashDraft" doc:"A suggestion for everything as one commit"`
	Problem     *BranchProblem `json:"problem,omitempty" doc:"Why the last step was stopped, until something changes"`
	Busy        string         `json:"busy,omitempty" doc:"What Git does now, such as Pushing"`
	AgentWorks  bool           `json:"agentWorks" doc:"The agent may be changing files, so no step is possible"`
}

// ExpectedBranch is what was on the screen. If it is different now, nothing is done.
type ExpectedBranch struct {
	Head   string `json:"head" pattern:"^[0-9a-f]{40,64}$"`
	Origin string `json:"origin,omitempty" pattern:"^([0-9a-f]{40,64})?$" doc:"Leave it out if the branch was never pushed"`
}

// BranchSteps are done in order, up to the first problem.
type BranchSteps struct {
	Shape string `json:"shape,omitempty" enum:"commit,fold,squash,reword" doc:"commit makes one new commit. fold puts the changes into the last one, and keeps its message. squash makes everything one commit. reword gives the last commit a new message, and leaves the changes out"`
	// Message is needed for every shape except fold.
	Message   *CommitMessage `json:"message,omitempty" doc:"Needed for every shape except fold"`
	Push      string         `json:"push,omitempty" enum:"normal,force" doc:"normal never replaces a commit on origin. force replaces only what is expected there"`
	SkipHooks bool           `json:"skipHooks,omitempty"`
	Expected  ExpectedBranch `json:"expected"`
}

// MessageRequest says which message to write.
type MessageRequest struct {
	Shape string `json:"shape" enum:"commit,squash,reword" doc:"The step that the message is for"`
}

// DiffHunk is a run of lines.
type DiffHunk struct {
	Before int      `json:"before" doc:"The number of its first line before the change"`
	After  int      `json:"after" doc:"The same, after the change"`
	Lines  []string `json:"lines" nullable:"false" doc:"Each begins with a space, +, or -"`
}

// DiffFile is a file with what changed in it.
type DiffFile struct {
	ChangedFile
	TooLarge bool       `json:"tooLarge" doc:"Then there are no hunks"`
	Hunks    []DiffHunk `json:"hunks" nullable:"false"`
}

// BranchDiff is all that changed.
type BranchDiff struct {
	Files []DiffFile `json:"files" nullable:"false"`
}

// SessionInput names a session.
type SessionInput struct {
	SessionID string `path:"sessionId" minLength:"1" maxLength:"64"`
}

// DiffInput is the request of GET /api/v1/sessions/{sessionId}/changes.
type DiffInput struct {
	SessionInput
	Scope string `query:"scope" default:"all" pattern:"^(all|uncommitted|push|[0-9a-f]{7,64})$" doc:"Up to the files as they are now: all since the base, uncommitted, or push for what changed since the last push. Or the hash of a commit"`
}

// StepsInput is the request of POST /api/v1/sessions/{sessionId}/branch/steps.
type StepsInput struct {
	SessionInput
	Body BranchSteps
}

// MessageInput is the request of POST /api/v1/sessions/{sessionId}/branch/message.
type MessageInput struct {
	SessionInput
	Body MessageRequest
}

// MessageOutput is its response.
type MessageOutput struct{ Body CommitMessage }

// ExpectedInput is the request of the steps that need nothing else.
type ExpectedInput struct {
	SessionInput
	Body ExpectedBranch
}

// StateOutput is a response with the branch as it is now.
type StateOutput struct{ Body BranchState }

// DiffOutput is the response of GET /api/v1/sessions/{sessionId}/changes.
type DiffOutput struct{ Body BranchDiff }
