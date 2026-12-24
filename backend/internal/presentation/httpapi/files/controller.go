// Package files serves the files of sessions' worktrees.
package files

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	apiv1 "github.com/cgund98/minke/backend/api/v1/files"
	"github.com/cgund98/minke/backend/internal/domain/worktreefiles"
	"github.com/cgund98/minke/backend/internal/presentation/httpapi/problems"
)

// Controller answers requests about files.
type Controller struct{ files *worktreefiles.Service }

// NewController returns a Controller.
func NewController(files *worktreefiles.Service) *Controller { return &Controller{files: files} }

// RegisterRoutes registers the routes. Paths are in the query, which the log leaves out.
func (c *Controller) RegisterRoutes(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "get-folder", Method: http.MethodGet, Path: "/api/v1/sessions/{sessionId}/files",
		Summary: "List one folder of a worktree", Tags: []string{"Files"},
	}, c.Folder)
	huma.Register(api, huma.Operation{
		OperationID: "get-file", Method: http.MethodGet, Path: "/api/v1/sessions/{sessionId}/files/content",
		Summary: "Read a file of a worktree. One that is missing is an answer too", Tags: []string{"Files"},
		Responses: map[string]*huma.Response{"204": {Description: "The client has this version"}},
		// Named, because Huma leaves out its general one when there are several responses.
		Errors: []int{http.StatusNotFound, http.StatusConflict},
	}, c.File)
}

// File handles GET /api/v1/sessions/{sessionId}/files/content.
func (c *Controller) File(ctx context.Context, in *apiv1.FileInput) (*apiv1.FileOutput, error) {
	file, err := c.files.ReadFile(ctx, in.SessionID, in.Path)
	if err != nil {
		return nil, problems.From(ctx, err)
	}
	version := file.Version()
	if version == in.Unless {
		return &apiv1.FileOutput{Status: http.StatusNoContent}, nil
	}
	return &apiv1.FileOutput{Status: http.StatusOK, Body: &apiv1.WorktreeFile{
		Kind: string(file.Kind), Text: file.Text, Reason: file.Reason, Version: version,
	}}, nil
}

// Folder handles GET /api/v1/sessions/{sessionId}/files.
func (c *Controller) Folder(ctx context.Context, in *apiv1.FolderInput) (*apiv1.FolderOutput, error) {
	folder, err := c.files.ReadFolder(ctx, in.SessionID, in.Folder)
	if err != nil {
		return nil, problems.From(ctx, err)
	}
	entries := make([]apiv1.FolderEntry, len(folder.Entries))
	for i, entry := range folder.Entries {
		entries[i] = apiv1.FolderEntry(entry)
	}
	return &apiv1.FolderOutput{Body: apiv1.FolderContent{Entries: entries, Truncated: folder.Truncated}}, nil
}
