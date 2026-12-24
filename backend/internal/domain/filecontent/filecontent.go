// Package filecontent says what a file holds, as far as a window can show it.
package filecontent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"github.com/cgund98/minke/backend/internal/domain/picture"
)

// MaxTextBytes is the size of the largest text that is shown. A window needs almost half a
// second for one, because every line is an element.
const MaxTextBytes = 256 << 10

// Kind is what was found at a path.
type Kind string

// The kinds.
const (
	KindText       Kind = "text"
	KindImage      Kind = "image"
	KindBinary     Kind = "binary"
	KindTooLarge   Kind = "too_large"
	KindMissing    Kind = "missing"
	KindUnreadable Kind = "unreadable" // Such as a folder. Reason says why.
)

// Content is what is at a path now.
type Content struct {
	Kind   Kind
	Text   string       // Only for KindText.
	Reason string       // Only for KindUnreadable. A sentence for people.
	Size   picture.Size // Only for KindImage.
	// Stamp is only for KindImage, and is another one once the file was written. Reading
	// all of a picture every few seconds would take too long.
	Stamp string
}

// Version is another one whenever anything in the content is. A text file that was only
// touched keeps it.
func (c Content) Version() string {
	all, _ := json.Marshal(c) // Strings and numbers cannot fail.
	sum := sha256.Sum256(all)
	return hex.EncodeToString(sum[:])
}
