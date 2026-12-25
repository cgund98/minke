package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/cgund98/minke/backend/internal/adapters/sqlite"
	"github.com/cgund98/minke/backend/internal/domain/branch"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

// BranchRepository is the branch.Repository. What it keeps is part of the session's row.
type BranchRepository struct{ database *sqlite.Database }

// NewBranchRepository returns a repository in database.
func NewBranchRepository(database *sqlite.Database) BranchRepository {
	return BranchRepository{database: database}
}

var _ branch.Repository = BranchRepository{}

// storedUndo and the others are the JSON of columns.
type storedUndo struct {
	What       string `json:"what"`
	Before     string `json:"before"`
	After      string `json:"after"`
	Place      int    `json:"place"`
	Origin     string `json:"origin,omitempty"`
	BaseBranch string `json:"baseBranch,omitempty"`
	BaseCommit string `json:"baseCommit,omitempty"`
	Carry      bool   `json:"carry,omitempty"`
}

type storedStep struct {
	Kind  string           `json:"kind"`
	Head  string           `json:"head"`
	Began time.Time        `json:"began"`
	Carry *storedCarry     `json:"carry,omitempty"`
	Then  *storedRewritten `json:"then,omitempty"`
}

type storedCarry struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Snapshot string `json:"snapshot"`
	Result   string `json:"result"`
}

type storedRewritten struct {
	Undo       storedUndo `json:"undo"`
	BaseBranch string     `json:"baseBranch,omitempty"`
	BaseCommit string     `json:"baseCommit,omitempty"`
	Retarget   bool       `json:"retarget,omitempty"`
}

type storedPaused struct {
	What       string         `json:"what"`
	Place      int            `json:"place"`
	Head       string         `json:"head"`
	Before     string         `json:"before"`
	Onto       string         `json:"onto"`
	BaseBranch string         `json:"baseBranch,omitempty"`
	Origin     string         `json:"origin,omitempty"`
	SetAside   string         `json:"setAside"`
	Files      []conflictFile `json:"files"`
	Looked     bool           `json:"looked,omitempty"`
}

type conflictFile struct {
	Path   string `json:"path"`
	Hash   string `json:"hash,omitempty"`
	Marked bool   `json:"marked,omitempty"`
}

func scanStored(row *sql.Rows) (stored branch.Stored, err error) {
	var undo, step, paused string
	if err := row.Scan(&stored.BroughtIn, &undo, &step, &paused, &stored.Merged); err != nil {
		return stored, err
	}
	var u storedUndo
	var s storedStep
	var p storedPaused
	for _, column := range []struct {
		name, value string
		into        any
	}{{"undo", undo, &u}, {"git_step", step, &s}, {"paused_rewrite", paused, &p}} {
		if column.value == "" {
			continue
		}
		if err := json.Unmarshal([]byte(column.value), column.into); err != nil {
			return stored, fmt.Errorf("read %s: %w", column.name, err)
		}
	}
	stored.Undo = branch.Undo(u)
	stored.Step = branch.UnfinishedStep{Kind: s.Kind, Head: s.Head, Began: s.Began}
	if s.Carry != nil {
		stored.Step.Carry = branch.Carry(*s.Carry)
	}
	if s.Then != nil {
		stored.Step.Then = branch.Rewritten{
			Undo: branch.Undo(s.Then.Undo), BaseBranch: s.Then.BaseBranch, BaseCommit: s.Then.BaseCommit, Retarget: s.Then.Retarget,
		}
	}
	if paused != "" {
		stored.Paused = &branch.Paused{
			What: p.What, Place: p.Place, Head: p.Head, Before: p.Before, Onto: p.Onto, BaseBranch: p.BaseBranch, Origin: p.Origin,
			SetAside: p.SetAside, Looked: p.Looked,
		}
		for _, file := range p.Files {
			stored.Paused.Files = append(stored.Paused.Files, branch.ConflictFile(file))
		}
	}
	return stored, nil
}

// GetByID returns what is stored about a session's branch, or worktree.ErrNotFound.
func (r BranchRepository) GetByID(ctx context.Context, sessionID string) (branch.Stored, error) {
	return queryOne(ctx, r.database, scanStored, worktree.ErrNotFound,
		"SELECT brought_in_commit, undo, git_step, paused_rewrite, code_review_status = 'merged' FROM sessions WHERE id = ?", sessionID)
}

// UpdateBroughtIn notes the commit that was copied.
func (r BranchRepository) UpdateBroughtIn(ctx context.Context, sessionID, commit string) error {
	return r.set(ctx, "UPDATE sessions SET brought_in_commit = ? WHERE id = ?", commit, sessionID)
}

// UpdateUndo notes what can be taken back. An empty one is nothing.
func (r BranchRepository) UpdateUndo(ctx context.Context, sessionID string, undo branch.Undo) error {
	value, err := undoColumn(undo)
	if err != nil {
		return err
	}
	return r.set(ctx, "UPDATE sessions SET undo = ? WHERE id = ?", value, sessionID)
}

func undoColumn(undo branch.Undo) (string, error) {
	if undo == (branch.Undo{}) {
		return "", nil
	}
	value, err := json.Marshal(storedUndo(undo))
	return string(value), err
}

// UpdateRewritten stores in one statement what a rewrite has changed. No rebase is paused
// after it.
func (r BranchRepository) UpdateRewritten(ctx context.Context, sessionID string, rewritten branch.Rewritten) error {
	undo, err := undoColumn(rewritten.Undo)
	if err != nil {
		return err
	}
	_, err = r.database.Connection(ctx).ExecContext(ctx, `UPDATE sessions SET undo = ?1, paused_rewrite = '',
		base_branch = CASE WHEN ?2 = '' THEN base_branch ELSE ?2 END,
		base_commit = CASE WHEN ?2 = '' THEN base_commit ELSE ?3 END,
		code_review_retarget = CASE WHEN ?4 THEN 1 ELSE code_review_retarget END
		WHERE id = ?5`, undo, rewritten.BaseBranch, rewritten.BaseCommit, rewritten.Retarget, sessionID)
	return err
}

// UpdatePaused notes a rebase that waits for a person, or nil.
func (r BranchRepository) UpdatePaused(ctx context.Context, sessionID string, paused *branch.Paused) error {
	if paused == nil {
		return r.set(ctx, "UPDATE sessions SET paused_rewrite = ? WHERE id = ?", "", sessionID)
	}
	value, err := pausedColumn(*paused)
	if err != nil {
		return err
	}
	return r.set(ctx, "UPDATE sessions SET paused_rewrite = ? WHERE id = ?", value, sessionID)
}

// UpdateLooked notes that the agent has had a turn. Nothing happens if the rebase has gone on
// or ended since paused was read.
func (r BranchRepository) UpdateLooked(ctx context.Context, sessionID string, paused branch.Paused) error {
	before, err := pausedColumn(paused)
	if err != nil {
		return err
	}
	paused.Looked = true
	after, err := pausedColumn(paused)
	if err != nil {
		return err
	}
	_, err = r.database.Connection(ctx).ExecContext(ctx, "UPDATE sessions SET paused_rewrite = ? WHERE id = ? AND paused_rewrite = ?", after, sessionID, before)
	return err
}

func pausedColumn(paused branch.Paused) (string, error) {
	p := storedPaused{
		What: paused.What, Place: paused.Place, Head: paused.Head, Before: paused.Before, Onto: paused.Onto, BaseBranch: paused.BaseBranch,
		Origin: paused.Origin, SetAside: paused.SetAside, Looked: paused.Looked, Files: make([]conflictFile, len(paused.Files)),
	}
	for i, file := range paused.Files {
		p.Files[i] = conflictFile(file)
	}
	value, err := json.Marshal(p)
	return string(value), err
}

// UpdateStep notes the step under way. An empty one is none.
func (r BranchRepository) UpdateStep(ctx context.Context, sessionID string, step branch.UnfinishedStep) error {
	if step == (branch.UnfinishedStep{}) {
		return r.set(ctx, "UPDATE sessions SET git_step = ? WHERE id = ?", "", sessionID)
	}
	s := storedStep{Kind: step.Kind, Head: step.Head, Began: step.Began}
	if step.Carry != (branch.Carry{}) {
		carry := storedCarry(step.Carry)
		s.Carry = &carry
		s.Then = &storedRewritten{
			Undo: storedUndo(step.Then.Undo), BaseBranch: step.Then.BaseBranch, BaseCommit: step.Then.BaseCommit, Retarget: step.Then.Retarget,
		}
	}
	value, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return r.set(ctx, "UPDATE sessions SET git_step = ? WHERE id = ?", string(value), sessionID)
}

func (r BranchRepository) set(ctx context.Context, statement, value, sessionID string) error {
	_, err := r.database.Connection(ctx).ExecContext(ctx, statement, value, sessionID)
	return err
}

// ListUnfinished returns the sessions with a step.
func (r BranchRepository) ListUnfinished(ctx context.Context) ([]string, error) {
	return query(ctx, r.database, func(row *sql.Rows) (id string, err error) {
		err = row.Scan(&id)
		return id, err
	}, "SELECT id FROM sessions WHERE git_step <> '' AND deletion_phase = '' ORDER BY created_at, id")
}
