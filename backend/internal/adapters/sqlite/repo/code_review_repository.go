package repo

import (
	"context"
	"database/sql"
	"time"

	"github.com/cgund98/minke/backend/internal/adapters/sqlite"
	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/codereview"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

// CodeReviewRepository is the codereview.Repository.
type CodeReviewRepository struct{ database *sqlite.Database }

// NewCodeReviewRepository returns a repository in database.
func NewCodeReviewRepository(database *sqlite.Database) CodeReviewRepository {
	return CodeReviewRepository{database: database}
}

var _ codereview.Repository = CodeReviewRepository{}

// GetByID returns what is remembered about a session's code review, or
// worktree.ErrNotFound.
func (r CodeReviewRepository) GetByID(ctx context.Context, sessionID string) (codereview.Stored, error) {
	stored, err := queryOne(ctx, r.database, func(row *sql.Rows) (s codereview.Stored, err error) {
		err = row.Scan(&s.Number, &s.Status, &s.Retarget)
		return s, err
	}, worktree.ErrNotFound, "SELECT code_review_number, code_review_status, code_review_retarget FROM sessions WHERE id = ?", sessionID)
	if err != nil {
		return stored, err
	}
	stored.Sent = map[string]agent.MessageID{}
	_, err = query(ctx, r.database, func(row *sql.Rows) (struct{}, error) {
		var item, message string
		err := row.Scan(&item, &message)
		stored.Sent[item] = agent.MessageID(message)
		return struct{}{}, err
	}, "SELECT item_id, message_id FROM sent_feedback WHERE session_id = ?", sessionID)
	return stored, err
}

// UpdateReview notes which code review a session has, and whether it is over.
func (r CodeReviewRepository) UpdateReview(ctx context.Context, sessionID string, number int, status codereview.Status) error {
	return r.execute(ctx, "UPDATE sessions SET code_review_number = ?, code_review_status = ? WHERE id = ?", number, status, sessionID)
}

// ClearRetarget notes that the code review goes into the source branch.
func (r CodeReviewRepository) ClearRetarget(ctx context.Context, sessionID string) error {
	return r.execute(ctx, "UPDATE sessions SET code_review_retarget = 0 WHERE id = ?", sessionID)
}

// AddSent notes items that a message carries. What was sent before stays with its message.
func (r CodeReviewRepository) AddSent(ctx context.Context, sessionID string, message agent.MessageID, items []string) error {
	for _, item := range items {
		if err := r.execute(ctx, "INSERT INTO sent_feedback (session_id, item_id, message_id, sent_at) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING",
			sessionID, item, string(message), time.Now().UnixMilli()); err != nil {
			return err
		}
	}
	return nil
}

// RemoveSent forgets the items of a message that was taken back.
func (r CodeReviewRepository) RemoveSent(ctx context.Context, sessionID string, message agent.MessageID) error {
	return r.execute(ctx, "DELETE FROM sent_feedback WHERE session_id = ? AND message_id = ?", sessionID, string(message))
}

func (r CodeReviewRepository) execute(ctx context.Context, statement string, values ...any) error {
	_, err := r.database.Connection(ctx).ExecContext(ctx, statement, values...)
	return err
}
