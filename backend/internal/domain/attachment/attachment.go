// Package attachment keeps copies of the files that people attach to messages. An agent
// reads them, and they are no part of its worktree, so they never end up in a commit.
package attachment

import (
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/cgund98/minke/backend/internal/domain/picture"
)

// Kind is how an Attachment is shown.
type Kind string

// The kinds of attachments.
const (
	KindImage Kind = "image"
	KindFile  Kind = "file"
)

// Attachment is a copy of a file.
type Attachment struct {
	ID     string `json:"id"` // A UUID that the client made, in lower case.
	Name   string `json:"name"`
	Kind   Kind   `json:"kind"`
	Width  int    `json:"width,omitempty"` // Of an image.
	Height int    `json:"height,omitempty"`
	// Path is where the agent finds it, once it is sent.
	Path string `json:"path"`
}

// WithSize returns the attachment as an image.
func (a Attachment) WithSize(size picture.Size) Attachment {
	a.Kind, a.Width, a.Height = KindImage, size.Width, size.Height
	return a
}

const (
	maxNameBytes      = 200 // File systems allow 255.
	maxExtensionBytes = 20
)

// cleanName makes a file's name one that is safe in a path, and that an agent can type.
// macOS puts a narrow space into the names of screenshots, which looks like any other.
func cleanName(name string) string {
	name = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r), unicode.Is(unicode.Zs, r):
			return ' '
		case r == '/', r == '\\', r == utf8.RuneError, unicode.IsControl(r):
			return '-'
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." {
		return "file"
	}
	if len(name) <= maxNameBytes {
		return name
	}
	extension := filepath.Ext(name)
	if len(extension) > maxExtensionBytes {
		extension = ""
	}
	end := maxNameBytes - len(extension)
	for !utf8.RuneStart(name[end]) {
		end--
	}
	return name[:end] + extension
}
