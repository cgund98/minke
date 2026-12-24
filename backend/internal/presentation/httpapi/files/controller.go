// Package files serves the files of sessions' worktrees.
package files

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	apiv1 "github.com/cgund98/minke/backend/api/v1/files"
	"github.com/cgund98/minke/backend/internal/domain/filecontent"
	"github.com/cgund98/minke/backend/internal/domain/picture"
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
	huma.Register(api, huma.Operation{
		OperationID: "get-file-picture", Method: http.MethodGet, Path: "/api/v1/sessions/{sessionId}/files/picture",
		Summary: "Get a PNG, JPEG, GIF, or WebP of a worktree", Tags: []string{"Files"},
		Responses: PictureResponse(), Errors: []int{http.StatusNotFound, http.StatusConflict},
	}, c.Picture)
}

// File handles GET /api/v1/sessions/{sessionId}/files/content.
func (c *Controller) File(ctx context.Context, in *apiv1.FileInput) (*apiv1.FileOutput, error) {
	file, err := c.files.ReadFile(ctx, in.SessionID, in.Path)
	if err != nil {
		return nil, problems.From(ctx, err)
	}
	if file.Version() == in.Unless {
		return &apiv1.FileOutput{Status: http.StatusNoContent}, nil
	}
	body := ToFileContent(file)
	return &apiv1.FileOutput{Status: http.StatusOK, Body: &body}, nil
}

// ToFileContent returns the public form of what a file holds.
func ToFileContent(c filecontent.Content) apiv1.FileContent {
	return apiv1.FileContent{
		Kind: string(c.Kind), Text: c.Text, Reason: c.Reason, Width: c.Size.Width, Height: c.Size.Height, Version: c.Version(),
	}
}

// Picture handles GET /api/v1/sessions/{sessionId}/files/picture.
func (c *Controller) Picture(ctx context.Context, in *apiv1.PictureInput) (*apiv1.PictureOutput, error) {
	content, err := c.files.ReadPicture(ctx, in.SessionID, in.Path)
	if err != nil {
		return nil, problems.From(ctx, err)
	}
	return ToPicture(content), nil
}

// ToPicture returns the response with a picture, under the type that its bytes have.
func ToPicture(content []byte) *apiv1.PictureOutput {
	return &apiv1.PictureOutput{ContentType: picture.ContentType(content), Sniffing: "nosniff", Body: content}
}

// PictureResponse describes ToPicture in the API's schema.
func PictureResponse() map[string]*huma.Response {
	return map[string]*huma.Response{"200": {Description: "The picture", Content: map[string]*huma.MediaType{
		"image/*": {Schema: &huma.Schema{Type: huma.TypeString, Format: "binary"}},
	}}}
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
