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
	"github.com/cgund98/minke/backend/internal/domain/attachment"
	"github.com/cgund98/minke/backend/internal/domain/branch"
	"github.com/cgund98/minke/backend/internal/domain/project"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
	"github.com/cgund98/minke/backend/internal/domain/session"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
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
	one     = session.Session{ID: "s1", ProjectID: "p1", Name: "one", CreatedAt: created, ProjectFolder: "/work", Worktree: &worktree.Worktree{
		SessionID: "s1", Repository: "/work", Folder: "/work/.minke/worktrees/one", State: worktree.StateCreating,
		Branch: "one", BaseBranch: "main", BaseCommit: "c0",
	}}
)

// unnamed is for sessions whose worktree does not matter.
var unnamed = &worktree.Worktree{State: worktree.StateCreated}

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
		require.NoError(t, sandboxes.Create(ctx, sandbox.Record{ID: "b1", SessionID: "s1", Runtime: sandbox.RuntimeHost}))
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

	_, err = NewSessionRepository(d).Create(ctx, session.Session{ID: "s2", ProjectID: "p2", Name: "x", CreatedAt: created.Add(3 * time.Hour), Worktree: unnamed})
	require.NoError(t, err)
	assert.Equal(t, []string{"other", "work"}, names(), "a new session uses its project")
	_, err = projects.GetByID(ctx, "p3")
	require.ErrorIs(t, err, project.ErrNotFound)
}

func TestSandboxConfigApprovals(t *testing.T) {
	dir := t.TempDir()
	d := openWithProject(t, dir)
	approvals := NewSandboxConfigRepository(d)
	require.NoError(t, approvals.Approve(t.Context(), "p1", "r1"))
	require.NoError(t, approvals.Approve(t.Context(), "p1", "r1"), "again")
	require.Error(t, approvals.Approve(t.Context(), "none", "r1"))
	require.NoError(t, d.Close())
	approvals = NewSandboxConfigRepository(open(t, dir))
	for revision, want := range map[string]bool{"r1": true, "r2": false} {
		approved, err := approvals.IsApproved(t.Context(), "p1", revision)
		require.NoError(t, err)
		assert.Equal(t, want, approved)
	}
}

func TestSessionNames(t *testing.T) {
	d := openWithProject(t, t.TempDir())
	ctx, sessions := t.Context(), NewSessionRepository(d)
	_, err := NewProjectRepository(d).CreateOrTouch(ctx, project.Project{ID: "p2", Folder: "/other", CreatedAt: created, LastUsedAt: created})
	require.NoError(t, err)
	_, err = sessions.Create(ctx, one)
	require.NoError(t, err)
	_, err = sessions.Create(ctx, session.Session{ID: "s2", ProjectID: "p1", Name: "ONE", CreatedAt: created, Worktree: unnamed})
	require.ErrorIs(t, err, session.ErrNameTaken)
	_, err = sessions.Create(ctx, session.Session{ID: "s2", ProjectID: "none", Name: "two", CreatedAt: created, Worktree: unnamed})
	require.Error(t, err, "a session has a project")
	for id, in := range map[string]string{"s2": "p2", "s3": "p1"} {
		_, err = sessions.Create(ctx, session.Session{ID: id, ProjectID: in, Name: map[string]string{"s2": "one", "s3": "three"}[id], CreatedAt: created, Worktree: unnamed})
		require.NoError(t, err)
	}

	// A renamed session keeps its branch, so its first name stays taken.
	_, err = sessions.Update(ctx, "s1", session.Changes{Name: new("other")})
	require.NoError(t, err)
	again := one
	other := *one.Worktree
	other.Branch = "ONE"
	again.ID, again.Worktree = "s4", &other
	_, err = sessions.Create(ctx, again)
	require.ErrorIs(t, err, session.ErrNameTaken)
	_, err = sessions.Update(ctx, "s1", session.Changes{Name: new("one")})
	require.NoError(t, err)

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
	got, err = NewSessionRepository(d).Create(t.Context(), session.Session{ID: "s1", ProjectID: "p1", Name: "two", CreatedAt: created, Worktree: unnamed})
	require.NoError(t, err)
	assert.Equal(t, want, got, "the first one stays")

	record := sandbox.Record{ID: "b1", SessionID: "s1", Runtime: sandbox.RuntimeDocker, Generation: 2, Spec: sandbox.Spec{Dir: "/work"}, Failure: &sandbox.Failure{Message: "no", At: created}}
	require.NoError(t, NewSandboxRepository(d).Create(t.Context(), record))
	require.Error(t, NewSandboxRepository(d).Create(t.Context(), record))
	second := record
	second.ID = "b2"
	require.Error(t, NewSandboxRepository(d).Create(t.Context(), second), "a session has one")
	second.SessionID = "none"
	require.Error(t, NewSandboxRepository(d).Create(t.Context(), second), "no session")
	// Another sandbox takes the place of the first.
	record.ID, record.Runtime, record.Generation = "b3", sandbox.RuntimeMicroVM, 3
	require.NoError(t, NewSandboxRepository(d).Update(t.Context(), record))
	require.Error(t, NewSandboxRepository(d).Update(t.Context(), sandbox.Record{ID: "other", SessionID: "other", Runtime: sandbox.RuntimeHost}))

	require.NoError(t, d.Close())
	d = open(t, dir)
	all, err := NewSandboxRepository(d).List(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []sandbox.Record{record}, all)
	found, err := NewSandboxRepository(d).GetBySessionID(t.Context(), "s1")
	require.NoError(t, err)
	assert.Equal(t, record, found)
	require.Error(t, NewSessionRepository(d).Delete(t.Context(), "s1"), "its container or VM is still there")
	require.NoError(t, NewSandboxRepository(d).DeleteBySessionID(t.Context(), "s1"))
	_, err = NewSandboxRepository(d).GetBySessionID(t.Context(), "s1")
	require.ErrorIs(t, err, sandbox.ErrNoRecord)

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

	first := agent.Message{ID: "m1", Text: "private words", Attachments: []attachment.Attachment{{ID: "f1", Name: "a", Kind: "image", Width: 2, Height: 1, Path: "/a"}}, Feedback: []agent.Feedback{{Text: "x", Line: 2}}}
	second := agent.Message{ID: "m2", Continue: true}
	require.NoError(t, repository.UpdateHoldReason(ctx, "s1", agent.HoldStopped))
	require.NoError(t, repository.UpdateConversationID(ctx, "s1", "c"))
	require.NoError(t, repository.UpdateRunID(ctx, "s1", "r"))
	require.NoError(t, repository.UpdateModelAndEffort(ctx, "s1", agent.ModelAndEffort{Model: "opus", Effort: "low"}))
	require.NoError(t, repository.AddAllowedCall(ctx, "s1", "h"))
	require.NoError(t, repository.AddAllowedCall(ctx, "s1", "h"))
	usage := agent.ContextUsage{Limit: 200, Parts: []agent.ContextUsagePart{{Name: "Messages", Tokens: 5}}}
	require.NoError(t, repository.UpdateContextUsage(ctx, "s1", usage))
	require.NoError(t, repository.AddToOutbox(ctx, "s1", first))
	require.NoError(t, repository.AddToOutbox(ctx, "s1", first), "again changes nothing")
	require.NoError(t, repository.AddToOutbox(ctx, "s1", second))
	require.NoError(t, repository.MarkMessageFailed(ctx, "m1", "why"))

	require.NoError(t, d.Close())
	d = open(t, dir)
	repository = NewAgentRepository(d)
	want := agent.StoredSession{
		ConversationID: "c", HoldReason: agent.HoldStopped, ModelAndEffort: agent.ModelAndEffort{Model: "opus", Effort: "low"}, RunID: "r",
		ContextUsage: &usage, LastActiveAt: lastActive, AllowedCalls: []string{"h"}, Outbox: []agent.OutboxMessage{{Message: first, FailureReason: "why"}, {Message: second}},
	}
	stored, err = repository.GetBySessionID(ctx, "s1")
	require.NoError(t, err)
	assert.Equal(t, want, stored)

	require.NoError(t, repository.UpdateConversationID(ctx, "s1", "c"))
	stored, err = repository.GetBySessionID(ctx, "s1")
	require.NoError(t, err)
	assert.Equal(t, &usage, stored.ContextUsage, "it is the same conversation")
	require.NoError(t, repository.UpdateConversationID(ctx, "s1", "c2"))
	stored, err = repository.GetBySessionID(ctx, "s1")
	require.NoError(t, err)
	assert.Nil(t, stored.ContextUsage, "it was of another conversation")
	for _, damaged := range []string{"{", `{"limit":"x"}`, "{}"} {
		_, err = d.Connection(ctx).ExecContext(ctx, "UPDATE agent_sessions SET context_usage = ?", damaged)
		require.NoError(t, err)
		stored, err = repository.GetBySessionID(ctx, "s1")
		require.NoError(t, err)
		assert.Nil(t, stored.ContextUsage, damaged)
	}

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

func TestWorktrees(t *testing.T) {
	d := openWithProject(t, t.TempDir())
	ctx, sessions, worktrees := t.Context(), NewSessionRepository(d), NewWorktreeRepository(d)
	_, err := sessions.Create(ctx, one)
	require.NoError(t, err)

	want := *one.Worktree
	want.State, want.Registration, want.Restored = worktree.StateCreated, "/work/.git/worktrees/one", true
	require.NoError(t, worktrees.UpdateState(ctx, want))
	got, err := worktrees.GetByID(ctx, "s1")
	require.NoError(t, err)
	assert.Equal(t, want, got)
	// Only being told ends it, not a later change.
	want.Restored = false
	require.NoError(t, worktrees.UpdateState(ctx, want))
	got, err = worktrees.GetByID(ctx, "s1")
	require.NoError(t, err)
	assert.True(t, got.Restored)
	require.NoError(t, worktrees.ClearRestored(ctx, "s1"))

	all, err := worktrees.List(ctx)
	require.NoError(t, err)
	assert.Equal(t, []worktree.Worktree{want}, all)
	stored, err := sessions.StartDeletion(ctx, "s1", session.DeletionRemoving, worktree.RemovalDiscard)
	require.NoError(t, err)
	assert.True(t, stored)
	deleting, err := worktrees.GetByID(ctx, "s1")
	require.NoError(t, err)
	assert.True(t, deleting.Deleting)
	all, err = worktrees.List(ctx)
	require.NoError(t, err)
	assert.Empty(t, all)
	_, err = worktrees.GetByID(ctx, "none")
	require.ErrorIs(t, err, worktree.ErrNotFound)
}

// Of two that want to change the phase, one is too late, and learns it.
func TestDeletionPhases(t *testing.T) {
	d := openWithProject(t, t.TempDir())
	ctx, sessions := t.Context(), NewSessionRepository(d)
	_, err := sessions.Create(ctx, one)
	require.NoError(t, err)
	start := func() (bool, error) {
		return sessions.StartDeletion(ctx, "s1", session.DeletionStopping, worktree.RemovalRemove)
	}
	remove := func() (bool, error) { return sessions.StartRemoving(ctx, "s1", worktree.RemovalDiscard) }
	cancel := func() (bool, error) { return sessions.CancelDeletion(ctx, "s1") }
	for i, step := range []struct {
		change  func() (bool, error)
		changes bool
		phase   session.DeletionPhase
		removal worktree.Removal
	}{
		{cancel, false, session.DeletionNone, worktree.RemovalNone},
		{remove, false, session.DeletionNone, worktree.RemovalNone},
		{start, true, session.DeletionStopping, worktree.RemovalRemove},
		{start, false, session.DeletionStopping, worktree.RemovalRemove},
		{cancel, true, session.DeletionNone, worktree.RemovalNone},
		{start, true, session.DeletionStopping, worktree.RemovalRemove},
		{remove, true, session.DeletionRemoving, worktree.RemovalDiscard},
		{cancel, false, session.DeletionRemoving, worktree.RemovalDiscard},
		{start, false, session.DeletionRemoving, worktree.RemovalDiscard},
	} {
		changed, err := step.change()
		require.NoError(t, err)
		assert.Equal(t, step.changes, changed, i)
		got, err := sessions.GetByID(ctx, "s1")
		require.NoError(t, err)
		assert.Equal(t, step.phase, got.DeletionPhase, i)
		assert.Equal(t, step.removal, got.Removal, i)
	}
}

func TestBranches(t *testing.T) {
	d := openWithProject(t, t.TempDir())
	ctx, branches := t.Context(), NewBranchRepository(d)
	_, err := NewSessionRepository(d).Create(ctx, one)
	require.NoError(t, err)

	stored, err := branches.GetByID(ctx, "s1")
	require.NoError(t, err)
	assert.Zero(t, stored)
	_, err = branches.GetByID(ctx, "gone")
	require.ErrorIs(t, err, worktree.ErrNotFound)

	want := branch.Stored{
		BroughtIn: "c1", Undo: branch.Undo{What: "rebase", Before: "c2", After: "c3", Place: -1, Origin: "o", BaseBranch: "main", BaseCommit: "m", Carry: true},
		Step: branch.UnfinishedStep{
			Kind: "carry", Head: "c3", Carry: branch.Carry{From: "c3", To: "c4", Snapshot: "s", Result: "r"},
			Then: branch.Rewritten{Undo: branch.Undo{What: "drop"}, BaseBranch: "dev", BaseCommit: "d", Retarget: true},
		},
		Paused: &branch.Paused{
			What: "rebase", Place: -1, Head: "c3", Before: "c2", Onto: "d", BaseBranch: "dev", Origin: "o", SetAside: "a", Looked: true,
			Files: []branch.ConflictFile{{Path: "a.txt", Hash: "h", Marked: true}},
		},
	}
	require.NoError(t, branches.UpdateBroughtIn(ctx, "s1", want.BroughtIn))
	require.NoError(t, branches.UpdateUndo(ctx, "s1", want.Undo))
	require.NoError(t, branches.UpdateStep(ctx, "s1", want.Step))
	require.NoError(t, branches.UpdatePaused(ctx, "s1", want.Paused))
	stored, err = branches.GetByID(ctx, "s1")
	require.NoError(t, err)
	assert.Equal(t, want, stored)
	unfinished, err := branches.ListUnfinished(ctx)
	require.NoError(t, err)
	assert.Equal(t, []string{"s1"}, unfinished)

	older, newer := *want.Paused, *want.Paused
	older.Looked, newer.Looked, newer.Head = false, false, "c9"
	require.NoError(t, branches.UpdatePaused(ctx, "s1", &newer))
	require.NoError(t, branches.UpdateLooked(ctx, "s1", older))
	stored, err = branches.GetByID(ctx, "s1")
	require.NoError(t, err)
	assert.Equal(t, &newer, stored.Paused, "another rebase is paused by now")
	require.NoError(t, branches.UpdateLooked(ctx, "s1", newer))
	stored, err = branches.GetByID(ctx, "s1")
	require.NoError(t, err)
	assert.True(t, stored.Paused.Looked)

	require.NoError(t, branches.UpdateRewritten(ctx, "s1", want.Step.Then))
	stored, err = branches.GetByID(ctx, "s1")
	require.NoError(t, err)
	assert.Nil(t, stored.Paused)
	assert.Equal(t, "drop", stored.Undo.What)
	w, err := NewWorktreeRepository(d).GetByID(ctx, "s1")
	require.NoError(t, err)
	assert.Equal(t, []string{"dev", "d"}, []string{w.BaseBranch, w.BaseCommit})
	review, err := NewCodeReviewRepository(d).GetByID(ctx, "s1")
	require.NoError(t, err)
	assert.True(t, review.Retarget)
	require.NoError(t, branches.UpdateRewritten(ctx, "s1", branch.Rewritten{}))
	w, err = NewWorktreeRepository(d).GetByID(ctx, "s1")
	require.NoError(t, err)
	assert.Equal(t, "dev", w.BaseBranch, "it stays")

	require.NoError(t, branches.UpdateUndo(ctx, "s1", branch.Undo{}))
	require.NoError(t, branches.UpdateStep(ctx, "s1", branch.UnfinishedStep{}))
	stored, err = branches.GetByID(ctx, "s1")
	require.NoError(t, err)
	assert.Equal(t, branch.Stored{BroughtIn: "c1"}, stored)
	unfinished, err = branches.ListUnfinished(ctx)
	require.NoError(t, err)
	assert.Empty(t, unfinished)
}

func TestSessionsWithoutAWorktree(t *testing.T) {
	d := openWithProject(t, t.TempDir())
	ctx, sessions, worktrees := t.Context(), NewSessionRepository(d), NewWorktreeRepository(d)
	_, err := sessions.Create(ctx, one)
	require.NoError(t, err)
	var want []session.Session
	for i, id := range []string{"s2", "s3"} {
		s := session.Session{ID: id, ProjectID: "p1", Name: "in the project " + id, CreatedAt: created.Add(time.Duration(i+1) * time.Hour), ProjectFolder: "/work"}
		got, err := sessions.Create(ctx, s)
		require.NoError(t, err, "any number of them can be without a branch")
		assert.Equal(t, s, got)
		assert.Equal(t, "/work", got.Folder())
		want = append(want, s)
	}
	all, err := sessions.List(ctx)
	require.NoError(t, err)
	assert.Equal(t, append([]session.Session{one}, want...), all)

	_, err = worktrees.GetByID(ctx, "s2")
	require.ErrorIs(t, err, worktree.ErrNoWorktree)
	_, err = worktrees.GetByID(ctx, "none")
	require.ErrorIs(t, err, worktree.ErrNotFound)
	listed, err := worktrees.List(ctx)
	require.NoError(t, err)
	assert.Equal(t, []worktree.Worktree{*one.Worktree}, listed)
	folders, err := worktrees.ListProjectFolders(ctx)
	require.NoError(t, err)
	assert.Equal(t, []worktree.ProjectFolder{{SessionID: "s2", Folder: "/work"}, {SessionID: "s3", Folder: "/work"}}, folders)
	_, err = sessions.Update(ctx, "s2", session.Changes{Archived: new(true)})
	require.NoError(t, err)
	stored, err := sessions.StartDeletion(ctx, "s3", session.DeletionRemoving, worktree.RemovalRemove)
	require.NoError(t, err)
	assert.True(t, stored)
	folders, err = worktrees.ListProjectFolders(ctx)
	require.NoError(t, err)
	assert.Empty(t, folders)

	for _, column := range []string{"worktree_state", "worktree_folder", "branch", "base_branch", "base_commit"} {
		_, err = d.Connection(ctx).ExecContext(ctx, "UPDATE sessions SET "+column+" = NULL WHERE id = 's1'") //nolint:gosec // One of these names.
		require.ErrorContains(t, err, "CHECK", "half a worktree: "+column)
	}
}
