package session

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNames(t *testing.T) {
	for _, name := range []string{"MIN-7", "retry.webhooks", "über_1", strings.Repeat("ü", maxNameLength)} {
		require.NoError(t, checkNewName(name), name)
	}
	for _, name := range []string{"", "a/b", "a b", "a..b", ".a", "-a", "a.", "a.lock", "a~", `a\b`, "a@b", "a\tb", strings.Repeat("x", maxNameLength+1), strings.Repeat("😀", maxNameLength)} {
		var problem *NameError
		require.ErrorAs(t, checkNewName(name), &problem, name)
		assert.NotEmpty(t, problem.Message)
	}
	require.NoError(t, checkRename("Steady tables: 2/2"))
	for _, name := range []string{"", " ", "a ", strings.Repeat("x", maxNameLength+1)} {
		require.Error(t, checkRename(name), name)
	}
}
