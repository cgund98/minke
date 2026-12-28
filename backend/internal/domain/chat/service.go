// Package chat is what people do in the chats with the agents.
package chat

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/attachment"
	"github.com/cgund98/minke/backend/internal/domain/db"
	"github.com/cgund98/minke/backend/internal/domain/keyedlocks"
)

// Attachments is the attachment.Service.
type Attachments interface {
	Send(sessionID string, ids []string) ([]attachment.Attachment, error)
}

// Sessions is the session.Service.
type Sessions interface {
	// CheckExists also returns an error for a session that is being deleted.
	CheckExists(ctx context.Context, id string) error
	// CheckSkill returns an error for a name that is no skill of the session.
	CheckSkill(ctx context.Context, id, name string) error
}

// Service is what a person can do in a session's chat: read it, write to the
// agent, and answer it. What follows from a change is the business of the
// session's agent.Supervisor.
type Service struct {
	sessions     Sessions
	supervisors  *agent.SupervisorService
	runtime      agent.Runtime
	repository   Repository
	attachments  Attachments
	transactions db.TransactionManager
	logger       *slog.Logger

	withdrawn func(ctx context.Context, sessionID string, message agent.MessageID)

	sending keyedlocks.Locks // Keeps the order of messages, and of choices, per session.
}

// Options is what a Service needs.
type Options struct {
	Sessions     Sessions
	Supervisors  *agent.SupervisorService
	Runtime      agent.Runtime
	Repository   Repository
	Attachments  Attachments
	Transactions db.TransactionManager
	Logger       *slog.Logger
}

// NewService returns a Service. It is usable once its Supervisors started.
func NewService(opts Options) *Service {
	return &Service{
		sessions: opts.Sessions, supervisors: opts.Supervisors, runtime: opts.Runtime, repository: opts.Repository, attachments: opts.Attachments,
		transactions: opts.Transactions, logger: opts.Logger,
		withdrawn: func(context.Context, string, agent.MessageID) {},
	}
}

// WhenWithdrawn sets what to call when a message was taken back. Call it before the first.
func (s *Service) WhenWithdrawn(f func(ctx context.Context, sessionID string, message agent.MessageID)) {
	s.withdrawn = f
}

// Models returns what a person can choose from, in any session.
func (s *Service) Models() []agent.Model { return s.runtime.Models() }

// Chat returns the newest part of a session's chat. An event tells each change.
func (s *Service) Chat(ctx context.Context, id string) (agent.ListSnapshot[agent.ChatRow], error) {
	return s.supervisors.ChatRows(ctx, id)
}

// OlderItems returns the page of the chat that ends just before a cursor, and
// where the page before that ends.
func (s *Service) OlderItems(ctx context.Context, id string, before agent.PageCursor) ([]agent.ChatItem, *agent.PageCursor, error) {
	history, err := s.historyOf(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	return readOlderItems(ctx, history, before)
}

// FullItem returns one row of the chat with all of its output.
func (s *Service) FullItem(ctx context.Context, id, key string) (agent.ChatItem, error) {
	history, err := s.historyOf(ctx, id)
	if err != nil {
		return agent.ChatItem{}, err
	}
	return readFullItem(ctx, history, key)
}

// SubagentCalls returns the calls that the subagent of a call has made so far, and what
// it has said since the last one.
func (s *Service) SubagentCalls(ctx context.Context, id, callKey string) (calls []agent.ChatItem, said string, err error) {
	history, err := s.historyOf(ctx, id)
	if err != nil {
		return nil, "", err
	}
	return readSubagentCalls(ctx, history, callKey)
}

// FullSubagentCall returns one call of a subagent with all of its output.
func (s *Service) FullSubagentCall(ctx context.Context, id, callKey, key string) (agent.ChatItem, error) {
	history, err := s.historyOf(ctx, id)
	if err != nil {
		return agent.ChatItem{}, err
	}
	return readFullSubagentCall(ctx, history, callKey, key)
}

// FindCalls returns the calls of a session that have a text in what was sent or came
// back. It reads the whole conversation, so it does not use the history of the
// session's Supervisor, which would wait for it.
func (s *Service) FindCalls(ctx context.Context, id, text string) ([]agent.CallPlace, error) {
	stored, err := s.repository.GetBySessionID(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.runtime.NewHistory(id, stored.ConversationID).FindCalls(ctx, text)
}

func (s *Service) historyOf(ctx context.Context, id string) (history agent.ConversationHistory, err error) {
	err = s.supervisors.Do(ctx, id, func(supervisor *agent.Supervisor) error {
		history = supervisor.History()
		return nil
	})
	return history, err
}

// Search looks through every conversation, and starts no agent.
func (s *Service) Search(ctx context.Context, words []string, limit int) ([]SearchMatch, error) {
	return searchConversations(ctx, s.repository, s.runtime, s.logger, words, limit)
}

// Send accepts a message once it is stored. The same ID again changes nothing. A
// running turn is interrupted for it. Of the attachments, only the IDs count.
func (s *Service) Send(ctx context.Context, id string, m agent.Message) error {
	if err := checkMessageSize(m); err != nil {
		return err
	}
	if err := s.sessions.CheckExists(ctx, id); err != nil {
		return err
	}
	if m.Skill != "" {
		if err := s.sessions.CheckSkill(ctx, id, m.Skill); err != nil {
			return err
		}
	}
	defer s.sending.Lock(id)()
	known := false
	err := s.supervisors.Do(ctx, id, func(supervisor *agent.Supervisor) (err error) {
		known, err = supervisor.CheckNewMessage(m.ID)
		return err
	})
	if err != nil || known {
		return err
	}
	if len(m.Attachments) > 0 {
		ids := make([]string, len(m.Attachments))
		for i, a := range m.Attachments {
			ids[i] = a.ID
		}
		if m.Attachments, err = s.attachments.Send(id, ids); err != nil {
			return err
		}
	}
	if err := storeMessage(ctx, s.transactions, s.repository, id, m, time.Now()); err != nil {
		return err
	}
	// It is stored, so it is accepted, also when the page that sent it is gone.
	return s.supervisors.Do(context.WithoutCancel(ctx), id, func(supervisor *agent.Supervisor) error {
		supervisor.Accept(m)
		return nil
	})
}

// Release sends every waiting message, also those that failed.
func (s *Service) Release(ctx context.Context, id string) error {
	if err := s.sessions.CheckExists(ctx, id); err != nil {
		return err
	}
	defer s.sending.Lock(id)()
	if err := s.supervisors.Do(ctx, id, func(*agent.Supervisor) error { return nil }); err != nil {
		return err
	}
	if err := storeRelease(ctx, s.transactions, s.repository, id); err != nil {
		return err
	}
	return s.supervisors.Do(context.WithoutCancel(ctx), id, func(supervisor *agent.Supervisor) error {
		supervisor.ReleaseAll()
		return nil
	})
}

// Withdraw takes back a message that was not sent.
func (s *Service) Withdraw(ctx context.Context, id string, message agent.MessageID) error {
	if err := s.sessions.CheckExists(ctx, id); err != nil {
		return err
	}
	defer s.sending.Lock(id)()
	var withdrawn agent.WithdrawnMessage
	err := s.supervisors.Do(ctx, id, func(supervisor *agent.Supervisor) (err error) {
		withdrawn, err = supervisor.Withdraw(message)
		return err
	})
	if err != nil {
		return err
	}
	removeErr := s.repository.RemoveFromOutbox(context.WithoutCancel(ctx), message)
	if removeErr == nil {
		s.withdrawn(context.WithoutCancel(ctx), id, message)
		return nil
	}
	return errors.Join(removeErr, s.supervisors.Do(context.WithoutCancel(ctx), id, func(supervisor *agent.Supervisor) error {
		supervisor.PutBack(withdrawn)
		return nil
	}))
}

// StopTurn ends the turn and holds waiting messages.
func (s *Service) StopTurn(ctx context.Context, id string) error {
	if err := s.sessions.CheckExists(ctx, id); err != nil {
		return err
	}
	return s.supervisors.Do(ctx, id, func(supervisor *agent.Supervisor) error {
		supervisor.StopTurn(agent.HoldStopped)
		return nil
	})
}

// Answer decides who wins: it runs on the loop, so a second window gets an
// *agent.AlreadyAnsweredError with what the first one chose.
func (s *Service) Answer(ctx context.Context, id, requestID string, answer agent.Answer) error {
	if err := s.sessions.CheckExists(ctx, id); err != nil {
		return err
	}
	return s.supervisors.Do(ctx, id, func(supervisor *agent.Supervisor) error {
		return supervisor.Answer(requestID, answer)
	})
}

// SetModelAndEffort applies from the next message on. A nil field stays as it is. An effort
// that the model does not know is left to the model.
func (s *Service) SetModelAndEffort(ctx context.Context, id string, model, effort *string) error {
	if err := s.sessions.CheckExists(ctx, id); err != nil {
		return err
	}
	defer s.sending.Lock(id)()
	var chosen agent.ModelAndEffort
	err := s.supervisors.Do(ctx, id, func(supervisor *agent.Supervisor) error {
		chosen = supervisor.ModelAndEffort().With(model, effort)
		return nil
	})
	if err != nil {
		return err
	}
	for _, model := range s.Models() {
		if model.ID == chosen.Model && !slices.Contains(model.Efforts, chosen.Effort) {
			chosen.Effort = ""
		}
	}
	if err := s.repository.UpdateModelAndEffort(ctx, id, chosen); err != nil {
		return err
	}
	return s.supervisors.Do(context.WithoutCancel(ctx), id, func(supervisor *agent.Supervisor) error {
		supervisor.SetModelAndEffort(chosen)
		return nil
	})
}
