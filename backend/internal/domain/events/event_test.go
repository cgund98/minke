package events

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestNew(t *testing.T) {
	params := NewParams{Source: "source", Type: "type", Subject: "subject", Data: 1}
	first, second := New(params), New(params)

	assert.Equal(t, Event{
		ID: first.ID, Source: "source", Type: "type", Subject: "subject", Time: first.Time, Data: 1,
	}, first)
	assert.Equal(t, time.UTC, first.Time.Location())
	assert.WithinDuration(t, time.Now(), first.Time, time.Minute)
	assert.NotEmpty(t, first.ID)
	assert.NotEqual(t, first.ID, second.ID)
}
