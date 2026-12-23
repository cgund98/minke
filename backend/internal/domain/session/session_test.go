package session

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/project"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
)

func TestAdd(t *testing.T) {
	w := newWorld()
	s := w.service()

	added, err := s.Add(t.Context(), "s1", "work", "one")
	require.NoError(t, err)
	assert.Equal(t, "work", added.ProjectID)
	assert.Equal(t, "one", added.Name)
	assert.Equal(t, []string{"create session", "create sandbox", "add agent"}, w.calls)

	again, err := s.Add(t.Context(), "s1", "work", "one")
	require.NoError(t, err)
	assert.Equal(t, added, again)

	_, err = s.Add(t.Context(), "s1", "other", "one")
	require.ErrorIs(t, err, ErrOtherProject)
	_, err = s.Add(t.Context(), "s2", "gone", "two")
	require.ErrorIs(t, err, project.ErrFolder)
	_, err = s.Add(t.Context(), "s2", "unknown", "two")
	require.ErrorIs(t, err, project.ErrNotFound)
	_, err = s.Add(t.Context(), "s2", "work", "a/b")
	require.ErrorAs(t, err, new(*NameError))
	for _, id := range []string{"", "a/b", "..", "a b", strings.Repeat("x", 65)} {
		_, err = s.Add(t.Context(), id, "work", "one")
		require.ErrorIs(t, err, ErrInvalidID, id)
	}
	assert.Len(t, w.sessions, 1)
}

func TestAddCanBeRepeatedAfterAFailure(t *testing.T) {
	w := newWorld()
	w.failing["create sandbox"] = assert.AnError
	_, err := w.service().Add(t.Context(), "s1", "work", "one")
	require.ErrorIs(t, err, assert.AnError)
	assert.NotContains(t, w.calls, "add agent")

	clear(w.failing)
	_, err = w.service().Add(t.Context(), "s1", "work", "one")
	require.NoError(t, err)
	assert.Contains(t, w.sandboxes, "s1")
	assert.Contains(t, w.calls, "add agent")
}

func TestAddWaitsForAnEarlierSandboxToBeDeleted(t *testing.T) {
	w := newWorld()
	w.sandboxes["s1"] = sandbox.Status{Phase: sandbox.PhaseDeleting}

	_, err := w.service().Add(t.Context(), "s1", "work", "one")

	require.ErrorIs(t, err, sandbox.ErrDeleting)
}

func TestRepairCreatesMissingSandboxes(t *testing.T) {
	w := newWorld()
	w.sessions["s1"], w.sessions["s2"] = Session{ID: "s1"}, Session{ID: "s2"}
	w.sandboxes["s2"] = sandbox.Status{Phase: sandbox.PhaseRunning}

	require.NoError(t, w.service().Repair(t.Context()))

	assert.Equal(t, []string{"create sandbox"}, w.calls)
	assert.Equal(t, sandbox.PhaseRunning, w.sandboxes["s2"].Phase)
}

func TestChange(t *testing.T) {
	w := newWorld()
	w.sessions["s1"] = Session{ID: "s1", Name: "one"}
	name, bad, archived := "Two words", " ", true

	changed, err := w.service().Change(t.Context(), "s1", Changes{Name: &name})
	require.NoError(t, err)
	assert.Equal(t, Session{ID: "s1", Name: name}, changed)
	changed, err = w.service().Change(t.Context(), "s1", Changes{Archived: &archived})
	require.NoError(t, err)
	assert.Equal(t, Session{ID: "s1", Name: name, Archived: true}, changed)

	_, err = w.service().Change(t.Context(), "s1", Changes{Name: &bad})
	require.ErrorAs(t, err, new(*NameError))
	assert.Equal(t, name, w.sessions["s1"].Name)
}

func TestDelete(t *testing.T) {
	w := newWorld()
	s := w.service()
	_, err := s.Add(t.Context(), "s1", "work", "one")
	require.NoError(t, err)

	// The session stays until everything of it is gone, so that it can be tried again.
	w.calls = nil
	w.failing["sandbox delete"] = assert.AnError
	require.ErrorIs(t, s.Delete(t.Context(), "s1"), assert.AnError)
	assert.Contains(t, w.sessions, "s1")

	w.calls = nil
	clear(w.failing)
	require.NoError(t, s.Delete(t.Context(), "s1"))
	assert.Equal(t, []string{"mark deleting", "remove agent", "sandbox delete", "delete session"}, w.calls)
	require.ErrorIs(t, s.Delete(t.Context(), "s1"), ErrNotFound)
}

func TestDeleteGoesOnWithoutItsCaller(t *testing.T) {
	w := newWorld()
	w.sessions["s1"], w.sandboxes["s1"] = Session{ID: "s1"}, sandbox.Status{}
	ctx, cancel := context.WithCancel(t.Context())
	w.whenAgentRemoved = cancel

	require.NoError(t, w.service().Delete(ctx, "s1"))

	assert.Empty(t, w.sessions)
	assert.Empty(t, w.sandboxes)
}

func TestRepairFinishesADeletion(t *testing.T) {
	for name, sandboxes := range map[string]map[string]sandbox.Status{
		"with the sandbox": {"s1": {Phase: sandbox.PhaseDeleting}}, "after the sandbox": {},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld()
			w.sessions["s1"], w.sandboxes = Session{ID: "s1", Deleting: true}, sandboxes

			require.NoError(t, w.service().Repair(t.Context()))

			assert.Empty(t, w.sessions)
			assert.Empty(t, w.sandboxes)
		})
	}
}

func TestRepairGoesOnAfterAFailure(t *testing.T) {
	w := newWorld()
	w.sessions["s1"], w.sessions["s2"] = Session{ID: "s1", ProjectID: "work", Deleting: true}, Session{ID: "s2"}
	w.failing["sandbox delete"] = assert.AnError

	require.NoError(t, w.service().Repair(t.Context()))

	assert.Contains(t, w.sandboxes, "s2")
	assert.NotContains(t, w.sandboxes, "s1")
	_, err := w.service().Add(t.Context(), "s1", "work", "one")
	require.ErrorIs(t, err, sandbox.ErrDeleting, "adding it again does not bring it back")
}

func TestDeleteWithoutASandbox(t *testing.T) {
	w := newWorld()
	w.sessions["s1"] = Session{ID: "s1"}

	require.NoError(t, w.service().Delete(t.Context(), "s1"))

	assert.Empty(t, w.sessions)
}

func TestStoppingTheSandboxHoldsTheMessagesFirst(t *testing.T) {
	w := newWorld()
	s := w.service()
	_, err := s.Add(t.Context(), "s1", "work", "one")
	require.NoError(t, err)
	w.calls = nil

	require.NoError(t, s.ControlSandbox(t.Context(), "s1", sandbox.CommandStop))
	require.NoError(t, s.ControlSandbox(t.Context(), "s1", sandbox.CommandStart))
	require.ErrorIs(t, s.ControlSandbox(t.Context(), "s2", sandbox.CommandStart), ErrNotFound)
	_, err = s.SandboxStatus(t.Context(), "s2")
	require.ErrorIs(t, err, ErrNotFound)

	assert.Equal(t, []string{"hold messages", "sandbox stop", "sandbox start"}, w.calls)
}

func TestWorkspace(t *testing.T) {
	w := newWorld()
	w.sessions["s1"], w.sessions["s2"] = Session{ID: "s1", Folder: "/work"}, Session{ID: "s2", Folder: "/missing"}
	workspace := NewWorkspace(repository{w}, w)

	require.NoError(t, workspace.EnsureFolder(t.Context(), "s1"))
	require.ErrorIs(t, workspace.EnsureFolder(t.Context(), "s2"), project.ErrFolder)
	require.ErrorIs(t, workspace.EnsureFolder(t.Context(), "s3"), ErrNotFound)

	spec, setup, err := workspace.Plan(t.Context(), "s1")
	require.NoError(t, err)
	assert.Equal(t, "/work", spec.Dir)
	assert.Empty(t, setup)
}
