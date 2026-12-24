// Package attachments takes the files that people attach to messages.
package attachments

import (
	"context"
	"io"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	apiv1 "github.com/cgund98/minke/backend/api/v1/attachments"
	filesv1 "github.com/cgund98/minke/backend/api/v1/files"
	"github.com/cgund98/minke/backend/internal/domain/attachment"
	"github.com/cgund98/minke/backend/internal/presentation/httpapi/files"
	"github.com/cgund98/minke/backend/internal/presentation/httpapi/problems"
)

// Controller answers requests about attachments.
type Controller struct{ attachments *attachment.Service }

// NewController returns a Controller.
func NewController(attachments *attachment.Service) *Controller {
	return &Controller{attachments: attachments}
}

// RegisterRoutes registers the routes. Names are in the query, which the log leaves out.
func (c *Controller) RegisterRoutes(api huma.API) {
	const path = "/api/v1/sessions/{sessionId}/attachments/{attachmentId}"
	huma.Register(api, huma.Operation{
		OperationID: "copy-attachment", Method: http.MethodPut, Path: path,
		Summary: "Copy a file, so that a message can name it. The same ID again returns the first copy", Tags: []string{"Attachments"},
		RequestBody: &huma.RequestBody{Required: true, Description: "The file", Content: map[string]*huma.MediaType{
			"application/octet-stream": {Schema: &huma.Schema{Type: huma.TypeString, Format: "binary"}},
		}},
	}, c.Copy)
	huma.Register(api, huma.Operation{
		OperationID: "remove-attachment", Method: http.MethodDelete, Path: path,
		Summary: "Delete a copy that was not sent. One that was stays", Tags: []string{"Attachments"},
	}, c.Remove)
	huma.Register(api, huma.Operation{
		OperationID: "get-attachment-picture", Method: http.MethodGet, Path: path + "/picture",
		Summary: "Get an attachment that is an image", Tags: []string{"Attachments"},
		Responses: files.PictureResponse(), Errors: []int{http.StatusNotFound},
	}, c.Picture)
	huma.Register(api, huma.Operation{
		OperationID: "get-attachment", Method: http.MethodGet, Path: path,
		Summary: "Read an attachment, as a file of a worktree", Tags: []string{"Attachments"},
	}, c.Read)
}

// copyInput has no field called Body: Huma would hold the whole file in memory.
type copyInput struct {
	apiv1.CopyInput
	content     io.Reader
	setDeadline func(time.Time) error
}

// Resolve implements huma.Resolver.
func (in *copyInput) Resolve(ctx huma.Context) []error {
	in.content, in.setDeadline = ctx.BodyReader(), ctx.SetReadDeadline
	return nil
}

// Copy handles PUT /api/v1/sessions/{sessionId}/attachments/{attachmentId}.
func (c *Controller) Copy(ctx context.Context, in *copyInput) (*apiv1.AttachmentOutput, error) {
	// A client that sends nothing more must not hold up the end of Minke.
	defer context.AfterFunc(ctx, func() { _ = in.setDeadline(time.Now()) })()
	copied, err := c.attachments.Copy(ctx, in.SessionID, in.AttachmentID, in.Name, in.content)
	// A browser hears the answer only after it has sent everything. More than this is no
	// mistake of a person: the window checks the size first.
	_, _ = io.CopyN(io.Discard, in.content, attachment.MaxBytes)
	if err != nil {
		return nil, problems.From(ctx, err)
	}
	return &apiv1.AttachmentOutput{Body: ToAttachment(copied)}, nil
}

// Remove handles DELETE /api/v1/sessions/{sessionId}/attachments/{attachmentId}.
func (c *Controller) Remove(ctx context.Context, in *apiv1.AttachmentInput) (*struct{}, error) {
	return nil, problems.From(ctx, c.attachments.Remove(ctx, in.SessionID, in.AttachmentID))
}

// Read handles GET /api/v1/sessions/{sessionId}/attachments/{attachmentId}.
func (c *Controller) Read(ctx context.Context, in *apiv1.AttachmentInput) (*apiv1.AttachmentContentOutput, error) {
	found, content, err := c.attachments.Read(ctx, in.SessionID, in.AttachmentID)
	if err != nil {
		return nil, problems.From(ctx, err)
	}
	return &apiv1.AttachmentContentOutput{Body: apiv1.AttachmentContent{
		Attachment: ToAttachment(found), Content: files.ToFileContent(content),
	}}, nil
}

// Picture handles GET /api/v1/sessions/{sessionId}/attachments/{attachmentId}/picture.
func (c *Controller) Picture(ctx context.Context, in *apiv1.AttachmentInput) (*filesv1.PictureOutput, error) {
	content, err := c.attachments.Picture(ctx, in.SessionID, in.AttachmentID)
	if err != nil {
		return nil, problems.From(ctx, err)
	}
	return files.ToPicture(content), nil
}

// ToAttachment returns the public form of an attachment.
func ToAttachment(a attachment.Attachment) apiv1.Attachment {
	return apiv1.Attachment{ID: a.ID, Name: a.Name, Kind: string(a.Kind), Width: a.Width, Height: a.Height, Path: a.Path}
}
