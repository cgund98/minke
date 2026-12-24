// Package files is what the API says about the files of a session's worktree.
package files

// WorktreeFile is what is at a path in the worktree now.
type WorktreeFile struct {
	Kind    string `json:"kind" enum:"text,binary,too_large,missing,unreadable"`
	Text    string `json:"text,omitempty" doc:"Only for text. Bytes that are not UTF-8 are replaced"`
	Reason  string `json:"reason,omitempty" doc:"Only for unreadable. A sentence for people"`
	Version string `json:"version" doc:"Changes when anything else in here does. Send it as unless"`
}

// FolderEntry is a file or a folder.
type FolderEntry struct {
	Name     string `json:"name"`
	IsFolder bool   `json:"isFolder"`
}

// FolderContent is what is in one folder, without what Git ignores.
type FolderContent struct {
	Entries   []FolderEntry `json:"entries" nullable:"false" doc:"Folders first, then by name"`
	Truncated bool          `json:"truncated" doc:"There are more than are listed"`
}

// FileInput is the request of GET /api/v1/sessions/{sessionId}/files/content.
type FileInput struct {
	SessionID string `path:"sessionId" minLength:"1" maxLength:"64"`
	Path      string `query:"path" required:"true" minLength:"1" maxLength:"4096" doc:"From the top of the worktree"`
	Unless    string `query:"unless" maxLength:"64" doc:"The version that the client has. If it is still the same, the answer is 204"`
}

// FileOutput is its response.
type FileOutput struct {
	Status int
	Body   *WorktreeFile
}

// FolderInput is the request of GET /api/v1/sessions/{sessionId}/files.
type FolderInput struct {
	SessionID string `path:"sessionId" minLength:"1" maxLength:"64"`
	Folder    string `query:"folder" maxLength:"4096" doc:"From the top of the worktree. Leave it out for the top itself"`
}

// FolderOutput is its response.
type FolderOutput struct{ Body FolderContent }
