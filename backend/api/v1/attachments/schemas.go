// Package attachments is what the API says about files that people attach to messages.
package attachments

import "github.com/cgund98/minke/backend/api/v1/files"

// Attachment is a copy of a file, which an agent can read once a message names it.
type Attachment struct {
	ID     string `json:"id" doc:"Made by the client. A message names it"`
	Name   string `json:"name" doc:"The name of the copy, which can differ a little from the file's own"`
	Kind   string `json:"kind" enum:"image,file" doc:"An image is a PNG, JPEG, GIF, or WebP that a window can show"`
	Width  int    `json:"width,omitempty" doc:"Of an image, in pixels"`
	Height int    `json:"height,omitempty" doc:"Of an image, in pixels"`
	Path   string `json:"path" doc:"Where the agent finds it"`
}

// AttachmentInput names an attachment.
type AttachmentInput struct {
	SessionID    string `path:"sessionId" pattern:"^[A-Za-z0-9_-]{1,64}$"`
	AttachmentID string `path:"attachmentId" format:"uuid"`
}

// CopyInput is the request of PUT /api/v1/sessions/{sessionId}/attachments/{attachmentId},
// besides its body, which is the file.
type CopyInput struct {
	AttachmentInput
	Name string `query:"name" required:"true" minLength:"1" maxLength:"1000" doc:"What the file is called, without a folder"`
}

// AttachmentContent is an attachment and what it holds.
type AttachmentContent struct {
	Attachment Attachment        `json:"attachment"`
	Content    files.FileContent `json:"content"`
}

// AttachmentContentOutput is the response of GET
// /api/v1/sessions/{sessionId}/attachments/{attachmentId}.
type AttachmentContentOutput struct{ Body AttachmentContent }

// AttachmentOutput is the response of a copy.
type AttachmentOutput struct{ Body Attachment }
