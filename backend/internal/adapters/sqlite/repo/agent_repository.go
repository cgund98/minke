package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/cgund98/minke/backend/internal/adapters/sqlite"
	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/chat"
)

// AgentRepository is the agent.Repository and the chat.Repository. A session has a row in agent_sessions once there is
// something to remember about its agent.
type AgentRepository struct{ database *sqlite.Database }

// NewAgentRepository returns a repository in database.
func NewAgentRepository(database *sqlite.Database) AgentRepository {
	return AgentRepository{database: database}
}

var (
	_ agent.Repository = AgentRepository{}
	_ chat.Repository  = AgentRepository{}
)

// ListSessionIDs returns the IDs of all sessions.
func (r AgentRepository) ListSessionIDs(ctx context.Context) ([]string, error) {
	return query(ctx, r.database, scanText, "SELECT id FROM sessions ORDER BY created_at, id")
}

// GetBySessionID returns what is known about a session's agent, or agent.ErrNoSession.
func (r AgentRepository) GetBySessionID(ctx context.Context, id string) (stored agent.StoredSession, err error) {
	var lastActive int64
	var contextUsage string
	row := r.database.Connection(ctx).QueryRowContext(ctx, `
		SELECT coalesce(conversation_id, ''), coalesce(model, ''), coalesce(effort, ''), coalesce(hold_reason, ''), coalesce(run_id, ''),
			coalesce(context_usage, ''), coalesce(last_active_at, created_at)
		FROM sessions LEFT JOIN agent_sessions ON session_id = id WHERE id = ?`, id)
	err = row.Scan(&stored.ConversationID, &stored.ModelAndEffort.Model, &stored.ModelAndEffort.Effort, &stored.HoldReason, &stored.RunID,
		&contextUsage, &lastActive)
	if errors.Is(err, sql.ErrNoRows) {
		return stored, agent.ErrNoSession
	}
	if err != nil {
		return stored, err
	}
	var usage agent.ContextUsage
	// One that cannot be read is not known. The agent says it again, so it must not stop Minke.
	if json.Unmarshal([]byte(contextUsage), &usage) == nil && usage.Limit > 0 {
		stored.ContextUsage = &usage
	}
	stored.LastActiveAt = time.UnixMilli(lastActive).UTC()
	stored.AllowedCalls, err = query(ctx, r.database, scanText, "SELECT call_hash FROM session_allowed_calls WHERE session_id = ?", id)
	if err != nil {
		return stored, err
	}
	stored.Outbox, err = query(ctx, r.database, func(row *sql.Rows) (m agent.OutboxMessage, err error) {
		var body []byte
		var messageID agent.MessageID
		if err := row.Scan(&messageID, &body, &m.FailureReason); err != nil {
			return m, err
		}
		err = json.Unmarshal(body, &m.Message)
		m.ID = messageID
		return m, err
	}, "SELECT id, body, failure_reason FROM outbox WHERE session_id = ? ORDER BY position", id)
	return stored, err
}

// updateColumns sets columns of agent_sessions, which are never named by a caller
// from outside.
func (r AgentRepository) updateColumns(ctx context.Context, id string, columns []string, values ...any) error {
	sets := make([]string, len(columns))
	for i, column := range columns {
		sets[i] = column + " = excluded." + column
	}
	_, err := r.database.Connection(ctx).ExecContext(ctx, "INSERT INTO agent_sessions (session_id, "+strings.Join(columns, ", ")+") VALUES (?"+
		strings.Repeat(", ?", len(columns))+") ON CONFLICT (session_id) DO UPDATE SET "+strings.Join(sets, ", "),
		append([]any{id}, values...)...)
	return err
}

// UpdateConversationID stores the CLI's ID of the conversation. What filled the context of
// another one is forgotten.
func (r AgentRepository) UpdateConversationID(ctx context.Context, id string, conversation agent.ConversationID) error {
	_, err := r.database.Connection(ctx).ExecContext(ctx, `
		INSERT INTO agent_sessions (session_id, conversation_id) VALUES (?, ?)
		ON CONFLICT (session_id) DO UPDATE SET conversation_id = excluded.conversation_id,
			context_usage = CASE conversation_id WHEN excluded.conversation_id THEN context_usage ELSE '' END`, id, string(conversation))
	return err
}

// UpdateRunID stores the ID of the process that is about to start, or that none runs.
func (r AgentRepository) UpdateRunID(ctx context.Context, id, runID string) error {
	return r.updateColumns(ctx, id, []string{"run_id"}, runID)
}

// UpdateLastActiveAt stores when a person last wrote.
func (r AgentRepository) UpdateLastActiveAt(ctx context.Context, id string, at time.Time) error {
	return r.updateColumns(ctx, id, []string{"last_active_at"}, at.UnixMilli())
}

// UpdateHoldReason stores why messages wait.
func (r AgentRepository) UpdateHoldReason(ctx context.Context, id string, reason agent.HoldReason) error {
	return r.updateColumns(ctx, id, []string{"hold_reason"}, string(reason))
}

// UpdateModelAndEffort stores the choice for the session.
func (r AgentRepository) UpdateModelAndEffort(ctx context.Context, id string, m agent.ModelAndEffort) error {
	return r.updateColumns(ctx, id, []string{"model", "effort"}, m.Model, m.Effort)
}

// UpdateContextUsage stores what fills the model's context.
func (r AgentRepository) UpdateContextUsage(ctx context.Context, id string, usage agent.ContextUsage) error {
	value, err := json.Marshal(usage)
	if err != nil {
		return err
	}
	return r.updateColumns(ctx, id, []string{"context_usage"}, string(value))
}

// AddAllowedCall remembers a call that was allowed for the session.
func (r AgentRepository) AddAllowedCall(ctx context.Context, id, hash string) error {
	_, err := r.database.Connection(ctx).ExecContext(ctx, "INSERT OR IGNORE INTO session_allowed_calls (session_id, call_hash) VALUES (?, ?)", id, hash)
	return err
}

// AddToOutbox stores a message at the end.
func (r AgentRepository) AddToOutbox(ctx context.Context, id string, m agent.Message) error {
	body, err := json.Marshal(m)
	if err != nil {
		return err
	}
	_, err = r.database.Connection(ctx).ExecContext(ctx, `
		INSERT INTO outbox (id, session_id, position, body)
		SELECT ?, ?, coalesce(max(position), 0) + 1, ? FROM outbox WHERE session_id = ?
		ON CONFLICT (id) DO NOTHING`, string(m.ID), id, string(body), id)
	return err
}

// ClearMessageFailures lets failed messages be sent again.
func (r AgentRepository) ClearMessageFailures(ctx context.Context, id string) error {
	_, err := r.database.Connection(ctx).ExecContext(ctx, "UPDATE outbox SET failure_reason = '' WHERE session_id = ?", id)
	return err
}

// MarkMessageFailed stores why a message is not sent by itself.
func (r AgentRepository) MarkMessageFailed(ctx context.Context, id agent.MessageID, reason string) error {
	_, err := r.database.Connection(ctx).ExecContext(ctx, "UPDATE outbox SET failure_reason = ? WHERE id = ?", reason, string(id))
	return err
}

// RemoveFromOutbox deletes a message that was delivered or taken back.
func (r AgentRepository) RemoveFromOutbox(ctx context.Context, id agent.MessageID) error {
	_, err := r.database.Connection(ctx).ExecContext(ctx, "DELETE FROM outbox WHERE id = ?", string(id))
	return err
}
