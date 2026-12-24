package agent

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/cgund98/minke/backend/internal/domain/events"
)

func TestWorkingSessions(t *testing.T) {
	s := NewOverviewService(events.NewBus())
	assert.Equal(t, []string{}, s.WorkingSessions())
	for _, summary := range []SessionSummary{
		{ID: "working", Status: StatusWorking},
		{ID: "idle", Status: StatusIdle},
		{ID: "stopped", Status: StatusStopped},
		{ID: "asks", Status: StatusNeedsYou, OpenRequests: 1},
		{ID: "failed", Status: StatusNeedsYou, Problem: ProblemUsageLimit},
		{ID: "goes on", Status: StatusNeedsYou, Problem: ProblemUsageLimit, BackgroundTasks: 1},
		{ID: "setting up", Status: StatusSettingUp},
	} {
		s.setSummary(summary)
	}
	assert.Equal(t, []string{"asks", "goes on", "setting up", "working"}, s.WorkingSessions())
}
