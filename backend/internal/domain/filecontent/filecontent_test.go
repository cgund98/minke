package filecontent

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/cgund98/minke/backend/internal/domain/picture"
)

func TestVersionChangesWithWhatIsShown(t *testing.T) {
	versions := map[string]bool{}
	for _, content := range []Content{
		{Kind: KindText}, {Kind: KindText, Text: "a"}, {Kind: KindText, Text: "b"}, {Kind: KindMissing},
		{Kind: KindUnreadable, Reason: "a"}, {Kind: KindUnreadable, Reason: "b"},
		{Kind: KindImage, Stamp: "a"}, {Kind: KindImage, Stamp: "b"},
		{Kind: KindImage, Stamp: "a", Size: picture.Size{Width: 1, Height: 1}},
	} {
		versions[content.Version()] = true
	}
	assert.Len(t, versions, 9)
}
