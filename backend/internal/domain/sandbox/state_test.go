package sandbox

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestArbitrate(t *testing.T) {
	wants := []CommandKind{CommandStart, CommandRetry, CommandStop, CommandRestart, CommandRebuild, CommandDelete}
	const j, w, r, x = joinRunning, waitForRunning, replaceRunning, refuseWhileDeleted
	for have, verdicts := range map[CommandKind][]verdict{
		CommandStart:   {j, j, r, r, r, r},
		CommandRetry:   {j, j, r, r, r, r},
		CommandStop:    {w, w, j, w, w, w},
		CommandRestart: {j, j, r, j, r, r},
		CommandRebuild: {j, j, r, r, r, r},
		CommandDelete:  {x, x, x, x, x, j},
	} {
		for i, want := range wants {
			assert.Equal(t, verdicts[i], arbitrate(have, want), "%s, then %s", have, want)
		}
	}
}

// Walks every queue that commands can lead to.
func TestAcceptKeepsTheNewestCommand(t *testing.T) {
	kinds := []CommandKind{CommandStart, CommandRetry, CommandStop, CommandRestart, CommandRebuild, CommandDelete, commandResume}
	var walk func(history []CommandKind)
	walk = func(history []CommandKind) {
		current := &job{kind: history[0], cancel: func(error) {}}
		var queue []*job
		for _, kind := range history[1:] {
			reply := make(chan error, 1)
			queue = accept(current, queue, acceptedCommand{kind: kind, reply: reply})
			require.LessOrEqual(t, len(queue), 3, "%v", history)
			last := current
			if len(queue) > 0 {
				last = queue[len(queue)-1]
			}
			if (kind == CommandStop || kind == CommandDelete) && len(reply) == 0 {
				require.Equal(t, kind, last.kind, "%v", history)
			}
			if current.replaced {
				require.NotContains(t, current.waiters, reply, "a canceled job is never joined: %v", history)
			}
		}
		if len(history) < 5 {
			for _, kind := range kinds {
				walk(append(history[:len(history):len(history)], kind))
			}
		}
	}
	for _, kind := range append(kinds, commandLook) {
		walk([]CommandKind{kind})
	}
}

func TestDeriveStatus(t *testing.T) {
	at := time.Unix(100, 0)
	up := Health{Up: true, Info: Info{Instance: "one"}}
	running := &Facts{State: StateRunning, Layer: "l"}
	stopped := &Facts{State: StateStopped, Layer: "l"}
	for name, tt := range map[string]struct {
		row    Record
		health Health
		want   Phase
	}{
		"never made":          {Record{}, up, PhaseStopped},
		"running":             {Record{Seen: running}, up, PhaseRunning},
		"stopped":             {Record{Seen: stopped}, up, PhaseStopped},
		"runtime away":        {Record{Seen: running}, Health{}, PhaseUnavailable},
		"another daemon":      {Record{Seen: running, Instance: "two"}, up, PhaseUnavailable},
		"starting":            {Record{Operation: &Operation{Kind: CommandStart, Stage: StageSandbox}}, up, PhaseWorking},
		"setting up":          {Record{Operation: &Operation{Kind: CommandStart, Stage: StageSetup}}, up, PhaseSettingUp},
		"setup failed":        {Record{Seen: running, Setup: []string{"a"}, Failure: &Failure{Stage: StageSetup}}, up, PhaseSetupFailed},
		"stopped after setup": {Record{Seen: stopped, Setup: []string{"a"}, Failure: &Failure{Stage: StageSetup}}, up, PhaseStopped},
		"setup of old files":  {Record{Seen: running, Setup: []string{"a"}, SetupDone: 1, SetupLayer: "x"}, up, PhaseSetupFailed},
		"image not checked":   {Record{Seen: running, Spec: Spec{Checks: []Check{{}}}}, up, PhaseSetupFailed},
		"image checked":       {Record{Seen: running, Spec: Spec{Checks: []Check{{}}}, CheckedLayer: "l"}, up, PhaseRunning},
		"could not start":     {Record{Failure: &Failure{Stage: StageSandbox}}, up, PhaseFailed},
		"being deleted":       {Record{Seen: running, DeletedAt: &at}, up, PhaseDeleting},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tt.want, DeriveStatus(tt.row, tt.health).Phase)
		})
	}
}

func TestStartingIsRefusedOnceClosed(t *testing.T) {
	processes := newProcesses(t.Context(), newFakeRuntime(), nil)
	ref := Ref{ID: "s"}
	_, err := processes.start(t.Context(), ref, "p", Command{Args: []string{"x"}})
	require.ErrorIs(t, err, ErrNotOpen)
	require.NoError(t, processes.openFor(context.Background(), ref, "boot"))
	_, err = processes.start(t.Context(), ref, "p", Command{Args: []string{"x"}})
	require.NoError(t, err)
	require.NoError(t, processes.close(t.Context(), ref, 0))
	_, err = processes.start(t.Context(), ref, "p", Command{Args: []string{"x"}})
	require.ErrorIs(t, err, ErrNotOpen)
}
