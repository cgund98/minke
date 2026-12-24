package attachment

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCleanName(t *testing.T) {
	long := strings.Repeat("ü", 200)
	for name, want := range map[string]string{
		"chart.png": "chart.png",
		"Screenshot 2026-12-23 at 3.04.05\u202fPM.png": "Screenshot 2026-12-23 at 3.04.05 PM.png",
		"a\u00a0b\tc":    "a b c",
		"../../etc/x":    "..-..-etc-x",
		`C:\x.txt`:       "C:-x.txt",
		"a\x00b\x1b":     "a-b-",
		"caf\xe9.txt":    "caf-.txt",
		"..":             "file",
		".":              "file",
		" \u202f":        "file",
		".env":           ".env",
		"日本.txt":         "日本.txt",
		long + ".tar.gz": strings.Repeat("ü", 98) + ".gz",
		long:             strings.Repeat("ü", 100),
		"a." + long:      "a." + strings.Repeat("ü", 99),
	} {
		got := cleanName(name)
		assert.Equal(t, want, got, "%q", name)
		assert.LessOrEqual(t, len(got), maxNameBytes)
	}
}
