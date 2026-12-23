package repo

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/adapters/sqlite"
	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/project"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
	"github.com/cgund98/minke/backend/internal/domain/session"
)

func open(t *testing.T, dir string) *sqlite.Database {
	t.Helper()
	d, err := sqlite.Open(t.Context(), dir)
	require.NoError(t, err)
	t.Cleanup(func() { _ = d.Close() })
	return d
}

var (
	created = time.Date(2026, 1, 2, 3, 4, 5, 6e6, time.UTC)
	work    = project.Project{ID: "p1", Folder: "/work", CreatedAt: created, LastUsedAt: created}
	one     = session.Session{ID: "s1", ProjectID: "p1", Name: "one", Folder: "/work", CreatedAt: created}
)

func openWithProject(t *testing.T, dir string) *sqlite.Database {
	t.Helper()
	d := open(t, dir)
	_, err := NewProjectRepository(d).CreateOrTouch(t.Context(), work)
	require.NoError(t, err)
	return d
}

// All repositories have to find the transaction. One that does not waits forever
// for the only connection, or keeps its change.
func TestRepositoriesShareATransaction(t *testing.T) {
	d := open(t, t.TempDir())
	sessions, sandboxes, agents := NewSessionRepository(d), NewSandboxRepository(d), NewAgentRepository(d)

	err := sqlite.TransactionManager{Database: d}.WithTransaction(t.Context(), func(ctx context.Context) error {
		_, err := NewProjectRepository(d).CreateOrTouch(ctx, work)
		require.NoError(t, err)
		_, err = sessions.Create(ctx, one)
		require.NoError(t, err)
		require.NoError(t, sandboxes.Create(ctx, sandbox.Record{ID: "s1"}))
		require.NoError(t, agents.AddToOutbox(ctx, "s1", agent.Message{ID: "m1"}))
		stored, err := agents.GetBySessionID(ctx, "s1")
		require.NoError(t, err)
		assert.Len(t, stored.Outbox, 1)
		return assert.AnError
	})

	require.ErrorIs(t, err, assert.AnError)
	_, err = sessions.GetByID(t.Context(), "s1")
	require.ErrorIs(t, err, session.ErrNotFound)
	rows, err := sandboxes.List(t.Context())
	require.NoError(t, err)
	assert.Empty(t, rows)
}

func TestProjects(t *testing.T) {
	d := openWithProject(t, t.TempDir())
	ctx, projects := t.Context(), NewProjectRepository(d)
	other := project.Project{ID: "p2", Folder: "/other", CreatedAt: created.Add(time.Hour), LastUsedAt: created.Add(time.Hour)}
	_, err := projects.CreateOrTouch(ctx, other)
	require.NoError(t, err)
	names := func() (names []string) {
		all, err := projects.List(ctx)
		require.NoError(t, err)
		for _, p := range all {
			names = append(names, p.Name())
		}
		return names
	}
	assert.Equal(t, []string{"other", "work"}, names())

	later := created.Add(2 * time.Hour)
	again, err := projects.CreateOrTouch(ctx, project.Project{ID: "p3", Folder: "/work", CreatedAt: later, LastUsedAt: later})
	require.NoError(t, err)
	assert.Equal(t, project.Project{ID: "p1", Folder: "/work", CreatedAt: created, LastUsedAt: later}, again)
	assert.Equal(t, []string{"work", "other"}, names())

	_, err = NewSessionRepository(d).Create(ctx, session.Session{ID: "s2", ProjectID: "p2", Name: "x", CreatedAt: created.Add(3 * time.Hour)})
	require.NoError(t, err)
	assert.Equal(t, []string{"other", "work"}, names(), "a new session uses its project")
	_, err = projects.GetByID(ctx, "p3")
	require.ErrorIs(t, err, project.ErrNotFound)
}

func TestSessionNames(t *testing.T) {
	d := openWithProject(t, t.TempDir())
	ctx, sessions := t.Context(), NewSessionRepository(d)
	_, err := NewProjectRepository(d).CreateOrTouch(ctx, project.Project{ID: "p2", Folder: "/other", CreatedAt: created, LastUsedAt: created})
	require.NoError(t, err)
	_, err = sessions.Create(ctx, one)
	require.NoError(t, err)
	_, err = sessions.Create(ctx, session.Session{ID: "s2", ProjectID: "p1", Name: "ONE", CreatedAt: created})
	require.ErrorIs(t, err, session.ErrNameTaken)
	_, err = sessions.Create(ctx, session.Session{ID: "s2", ProjectID: "none", Name: "two", CreatedAt: created})
	require.Error(t, err, "a session has a project")
	for id, in := range map[string]string{"s2": "p2", "s3": "p1"} {
		_, err = sessions.Create(ctx, session.Session{ID: id, ProjectID: in, Name: map[string]string{"s2": "one", "s3": "three"}[id], CreatedAt: created})
		require.NoError(t, err)
	}

	_, err = sessions.Update(ctx, "s3", session.Changes{Name: new("One")})
	require.ErrorIs(t, err, session.ErrNameTaken)
	changed, err := sessions.Update(ctx, "s1", session.Changes{Name: new("One")})
	require.NoError(t, err, "its own name, written differently")
	assert.Equal(t, "One", changed.Name)
	changed, err = sessions.Update(ctx, "s1", session.Changes{Archived: new(true)})
	require.NoError(t, err)
	assert.True(t, changed.Archived)
	assert.Equal(t, "One", changed.Name)
	_, err = sessions.Update(ctx, "none", session.Changes{Archived: new(true)})
	require.ErrorIs(t, err, session.ErrNotFound)
}

func TestSessionsAndSandboxes(t *testing.T) {
	dir := t.TempDir()
	d := openWithProject(t, dir)
	want := one
	got, err := NewSessionRepository(d).Create(t.Context(), want)
	require.NoError(t, err)
	assert.Equal(t, want, got)
	got, err = NewSessionRepository(d).Create(t.Context(), session.Session{ID: "s1", ProjectID: "p1", Name: "two", CreatedAt: created})
	require.NoError(t, err)
	assert.Equal(t, want, got, "the first one stays")

	record := sandbox.Record{ID: "s1", Generation: 2, Spec: sandbox.Spec{Dir: "/work"}, Failure: &sandbox.Failure{Message: "no", At: created}}
	require.NoError(t, NewSandboxRepository(d).Create(t.Context(), record))
	require.Error(t, NewSandboxRepository(d).Create(t.Context(), record))
	record.Generation = 3
	require.NoError(t, NewSandboxRepository(d).Update(t.Context(), record))
	require.Error(t, NewSandboxRepository(d).Update(t.Context(), sandbox.Record{ID: "other"}))

	require.NoError(t, d.Close())
	d = open(t, dir)
	all, err := NewSandboxRepository(d).List(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []sandbox.Record{record}, all)
	require.NoError(t, NewSandboxRepository(d).Delete(t.Context(), "s1"))

	require.NoError(t, NewSessionRepository(d).MarkDeleting(t.Context(), "s1"))
	got, err = NewSessionRepository(d).GetByID(t.Context(), "s1")
	require.NoError(t, err)
	assert.True(t, got.Deleting)
	require.NoError(t, NewSessionRepository(d).Delete(t.Context(), "s1"))
	_, err = NewSessionRepository(d).GetByID(t.Context(), "s1")
	require.ErrorIs(t, err, session.ErrNotFound)
}

func TestAgents(t *testing.T) {
	dir := t.TempDir()
	d := openWithProject(t, dir)
	ctx, repository := t.Context(), NewAgentRepository(d)
	_, err := repository.GetBySessionID(ctx, "s1")
	require.ErrorIs(t, err, agent.ErrNoSession)
	require.Error(t, repository.AddToOutbox(ctx, "s1", agent.Message{ID: "m0"}), "no session")

	_, err = NewSessionRepository(d).Create(ctx, one)
	require.NoError(t, err)
	stored, err := repository.GetBySessionID(ctx, "s1")
	require.NoError(t, err)
	assert.Equal(t, agent.StoredSession{LastActiveAt: created}, stored)
	lastActive := created.Add(time.Hour)
	require.NoError(t, repository.UpdateLastActiveAt(ctx, "s1", lastActive))

	first := agent.Message{ID: "m1", Text: "private words", Files: []string{"/a"}, Feedback: []agent.Feedback{{Text: "x", Line: 2}}}
	second := agent.Message{ID: "m2", Continue: true}
	require.NoError(t, repository.UpdateHoldReason(ctx, "s1", agent.HoldStopped))
	require.NoError(t, repository.UpdateConversationID(ctx, "s1", "c"))
	require.NoError(t, repository.UpdateRunID(ctx, "s1", "r"))
	require.NoError(t, repository.UpdateModelAndEffort(ctx, "s1", agent.ModelAndEffort{Model: "opus", Effort: "low"}))
	require.NoError(t, repository.AddAllowedCall(ctx, "s1", "h"))
	require.NoError(t, repository.AddAllowedCall(ctx, "s1", "h"))
	require.NoError(t, repository.AddToOutbox(ctx, "s1", first))
	require.NoError(t, repository.AddToOutbox(ctx, "s1", first), "again changes nothing")
	require.NoError(t, repository.AddToOutbox(ctx, "s1", second))
	require.NoError(t, repository.MarkMessageFailed(ctx, "m1", "why"))

	require.NoError(t, d.Close())
	d = open(t, dir)
	repository = NewAgentRepository(d)
	want := agent.StoredSession{
		ConversationID: "c", HoldReason: agent.HoldStopped, ModelAndEffort: agent.ModelAndEffort{Model: "opus", Effort: "low"}, RunID: "r",
		LastActiveAt: lastActive, AllowedCalls: []string{"h"}, Outbox: []agent.OutboxMessage{{Message: first, FailureReason: "why"}, {Message: second}},
	}
	stored, err = repository.GetBySessionID(ctx, "s1")
	require.NoError(t, err)
	assert.Equal(t, want, stored)

	require.NoError(t, repository.ClearMessageFailures(ctx, "s1"))
	require.NoError(t, repository.RemoveFromOutbox(ctx, "m1"))
	stored, err = repository.GetBySessionID(ctx, "s1")
	require.NoError(t, err)
	assert.Equal(t, []agent.OutboxMessage{{Message: second}}, stored.Outbox)

	require.NoError(t, NewSessionRepository(d).Delete(ctx, "s1"))
	var left int
	require.NoError(t, d.Connection(ctx).QueryRowContext(ctx, "SELECT (SELECT count(*) FROM outbox) + (SELECT count(*) FROM agent_sessions) + (SELECT count(*) FROM session_allowed_calls)").Scan(&left))
	assert.Zero(t, left)
	require.NoError(t, d.Close())

	raw, err := os.ReadFile(filepath.Join(dir, "minke.db"))
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "private words", "deleted text does not stay in the file")
}
