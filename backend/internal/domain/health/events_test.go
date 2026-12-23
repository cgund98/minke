package health

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNewChecked(t *testing.T) {
	event := NewChecked("1.2.3")

	assert.Equal(t, "minke/health", event.Source)
	assert.Equal(t, TypeChecked, event.Type)
	assert.Equal(t, "api", event.Subject)
	assert.Equal(t, CheckedPayload{Version: "1.2.3"}, event.Data)
}
