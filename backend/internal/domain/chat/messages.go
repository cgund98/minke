package chat

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/db"
)

const maxMessageBytes = 1 << 20

// ErrMessageTooLarge means that a message has more than 1 MB.
var ErrMessageTooLarge = errors.New("the message is too large")

func checkMessageSize(m agent.Message) error {
	if body, err := json.Marshal(m); err != nil || len(body) > maxMessageBytes {
		return ErrMessageTooLarge
	}
	return nil
}

// storeMessage stores a message, when it came, and that nothing is held any more.
// Together, or a crash in between would store a message that stays held.
func storeMessage(ctx context.Context, transactions db.TransactionManager, repository Repository, sessionID string, m agent.Message, at time.Time) error {
	return transactions.WithTransaction(ctx, func(ctx context.Context) error {
		if err := repository.AddToOutbox(ctx, sessionID, m); err != nil {
			return err
		}
		if err := repository.UpdateLastActiveAt(ctx, sessionID, at); err != nil {
			return err
		}
		return repository.UpdateHoldReason(ctx, sessionID, agent.HoldNone)
	})
}

// storeRelease stores that every message of the session may go out.
func storeRelease(ctx context.Context, transactions db.TransactionManager, repository Repository, sessionID string) error {
	return transactions.WithTransaction(ctx, func(ctx context.Context) error {
		if err := repository.ClearMessageFailures(ctx, sessionID); err != nil {
			return err
		}
		return repository.UpdateHoldReason(ctx, sessionID, agent.HoldNone)
	})
}
