package agent

import (
	"context"
	"crypto/rand"
	"errors"
	"time"
)

// perform runs one action beside the loop. Each action changes the state only
// before it starts, and in the function that it returns to the loop.
func (s *Supervisor) perform(ctx context.Context, action Action) {
	ctx, cancel := context.WithCancel(ctx)
	s.doing, s.cancelAction = action.Kind, cancel
	work := s.prepare(action)
	go func() { // Ends with the action, which cancelAction or its own timeout ends.
		finish := work(ctx)
		cancel()
		s.results <- func() {
			s.doing, s.cancelAction = "", nil
			finish()
		}
	}()
}

// prepare returns the slow part of an action, which returns what the loop is to do
// with the result.
func (s *Supervisor) prepare(action Action) func(context.Context) func() {
	id, runningAgent := s.id, s.agent
	s.logger.Info("agent action", "action", action.Kind, "message", action.MessageID, "reason", action.Reason)

	// try is an action that is simply tried again later when it fails.
	try := func(work func(context.Context) error, done func()) func(context.Context) func() {
		return func(ctx context.Context) func() {
			err := work(ctx)
			return func() {
				if err == nil {
					done()
					return
				}
				s.logger.Warn("agent action failed", "action", action.Kind, "error", err)
				s.retryAt = wallClock().Add(retryDelay)
				if s.requested.Closing { // There is no later. The next start repairs it.
					s.retryAt = wallClock().Add(publishInterval)
					s.observed.StoredHold, s.observed.RunIDStored = s.requested.Hold, false
				}
			}
		}
	}
	// ask is an action on the running agent. One that fails ends the agent: what it
	// got is then in the history, or it is not.
	ask := func(work func(context.Context) error, done func()) func(context.Context) func() {
		return func(ctx context.Context) func() {
			askCtx, cancel := context.WithTimeout(ctx, interruptTimeout)
			err := work(askCtx)
			cancel()
			if ctx.Err() != nil {
				return func() {} // Closing, which stops the agent next.
			}
			if err != nil {
				s.logger.Warn("the agent did not answer", "action", action.Kind, "error", err)
				if stopErr := runningAgent.Stop(ctx); stopErr != nil {
					s.logger.Error("could not stop the agent", "error", stopErr)
				}
				return func() {}
			}
			return done
		}
	}

	switch action.Kind {
	case ActionSaveHoldReason:
		hold := s.requested.Hold
		return try(func(ctx context.Context) error { return s.repository.UpdateHoldReason(ctx, id, hold) },
			func() { s.observed.StoredHold = hold })

	case ActionClearRunID:
		return try(func(ctx context.Context) error { return s.repository.UpdateRunID(ctx, id, "") },
			func() { s.observed.RunIDStored = false })

	case ActionStopLeftoverProcesses:
		return try(func(ctx context.Context) error { return s.runtime.StopLeftoverProcesses(ctx, id) }, func() {
			s.observed.LeftoversPossible = false
			s.agentGeneration++ // What is being read may not be the end.
		})

	case ActionRemoveFromOutbox:
		return try(func(ctx context.Context) error { return s.repository.RemoveFromOutbox(ctx, action.MessageID) },
			func() { s.dropFromOutbox(action.MessageID) })

	case ActionMarkMessageFailed:
		return try(func(ctx context.Context) error {
			return s.repository.MarkMessageFailed(ctx, action.MessageID, action.Reason)
		}, func() {
			s.requested.Outbox = withFailure(s.requested.Outbox, action.MessageID, action.Reason)
			s.observed.NotTaken = ""
			s.hold(HoldTurnFailed) // Or a later message would overtake it.
		})

	case ActionStartSandbox:
		return func(ctx context.Context) func() {
			err := s.sandbox.EnsureRunning(ctx, id)
			return func() { s.sandboxStarted(err) }
		}

	case ActionStartAgent:
		return s.startAgent()

	case ActionStopAgent:
		s.stopExpected, s.observed.NotTaken = true, action.MessageID
		return try(runningAgent.Stop, func() {})

	case ActionInterruptTurn:
		s.observed.InterruptedAt = wallClock()
		return func(ctx context.Context) func() {
			askCtx, cancel := context.WithTimeout(ctx, interruptTimeout)
			defer cancel()
			if err := runningAgent.InterruptTurn(askCtx); err != nil {
				s.logger.Warn("could not interrupt the turn", "error", err)
			}
			return func() {} // The end of the turn is what counts.
		}

	case ActionAnswerRequest:
		answer := s.answers[action.RequestID]
		var request Request
		for _, open := range s.live.Requests {
			if open.ID == action.RequestID {
				request = open
			}
		}
		return ask(func(ctx context.Context) error {
			if answer.Decision == DecisionAllowForSession {
				if err := s.repository.AddAllowedCall(ctx, id, request.CallHash); err != nil {
					s.logger.Error("could not store what is allowed for the session", "error", err)
				}
			}
			return runningAgent.AnswerRequest(ctx, action.RequestID, answer)
		}, func() {
			if answer.Decision == DecisionAllowForSession {
				s.allowed[request.CallHash] = true
			}
			s.live.Decisions = withDecision(s.live.Decisions, request.Tool.ID, answer.Decision)
			s.live.Requests = withoutRequest(s.live.Requests, action.RequestID)
		})

	case ActionSetModelAndEffort:
		model := s.requested.Model
		return func(ctx context.Context) func() {
			askCtx, cancel := context.WithTimeout(ctx, interruptTimeout)
			defer cancel()
			err := runningAgent.SetModelAndEffort(askCtx, model)
			if ctx.Err() != nil {
				return func() {} // Closing, which says nothing about the model.
			}
			return func() {
				if err != nil { // Such as a model that no longer exists.
					s.problem = &Problem{Kind: ProblemOther, Message: "The agent did not accept the model or effort: " + err.Error()}
					s.hold(HoldTurnFailed)
					return
				}
				s.observed.Model = model
				s.askContextAt, s.contextFailures = wallClock(), 0 // Another model can have another limit.
			}
		}

	case ActionSendMessage:
		message, _ := firstWaiting(s.requested.Outbox)
		// Before the write: the agent's answer may be faster than ours.
		s.observed.Sent, s.observed.QuietSince, s.observed.InterruptedAt = message.ID, wallClock(), time.Time{}
		s.sentMessages[message.ID] = true
		s.problem = nil
		return ask(func(ctx context.Context) error {
			note, err := s.notes.Note(ctx, id)
			if err != nil {
				s.logger.Error("could not read what to tell the agent about its worktree", "error", err)
			}
			message.Note = note
			if err := runningAgent.SendMessage(ctx, message.Message); err != nil || note == "" {
				return err
			}
			if err := s.notes.NoteDelivered(ctx, id); err != nil { // It is told again, which does no harm.
				s.logger.Error("could not store what the agent was told", "error", err)
			}
			return nil
		}, func() { s.readSoon(wallClock()) })
	}
	panic("agent: no such action: " + string(action.Kind))
}

func (s *Supervisor) sandboxStarted(err error) {
	switch {
	case err == nil, errors.Is(err, context.Canceled):
	case errors.Is(err, ErrSandboxStopped):
		s.hold(HoldSandboxStopped)
	case errors.Is(err, ErrSandboxUnavailable):
		s.retryAt = wallClock().Add(retryDelay) // The runtime's status says so, for all.
	default:
		s.problem = &Problem{Kind: ProblemSetup, Message: err.Error()}
		s.hold(HoldSetupFailed)
	}
}

func (s *Supervisor) startAgent() func(context.Context) func() {
	id, conversation := s.id, s.conversationID
	return func(ctx context.Context) func() {
		// Also when it runs: the project's settings may have changed since.
		if err := s.sandbox.EnsureRunning(ctx, id); err != nil {
			return func() { s.sandboxStarted(err) }
		}
		// First the run's ID, so that a crash leaves a trace; then the process; then
		// the conversation's ID, before any message can be in it.
		runID := rand.Text()
		if err := s.repository.UpdateRunID(ctx, id, runID); err != nil {
			return func() { s.agentNotStarted(err) }
		}
		started, err := s.runtime.Start(ctx, StartOptions{SessionID: id, ConversationID: conversation, RunID: runID})
		if err != nil {
			return func() { s.observed.RunIDStored = true; s.agentNotStarted(err) }
		}
		saveErr := s.repository.UpdateConversationID(ctx, id, started.ConversationID())
		return func() {
			s.observed.RunIDStored = true
			s.agent = started // Also after an error, so that its events are read to the end.
			s.agentStartedAt = -1
			if n := len(s.page.Entries); n > 0 {
				s.agentStartedAt = s.page.Entries[n-1].Position
			}
			s.observed.QuietSince, s.observed.Model = wallClock(), ModelAndEffort{}
			if started.ConversationID() != conversation {
				s.conversationID, s.history = started.ConversationID(), s.runtime.NewHistory(id, started.ConversationID())
				s.page, s.agentStartedAt = HistoryPage{}, -1
				s.contextUsage = nil
			}
			if saveErr != nil { // Its messages could not be found again.
				s.agentNotStarted(saveErr)
				s.perform(context.Background(), Action{Kind: ActionStopAgent, Reason: "its conversation ID was not saved"})
			}
		}
	}
}

func (s *Supervisor) agentNotStarted(err error) {
	if errors.Is(err, context.Canceled) {
		return
	}
	s.logger.Error("could not start the agent", "error", err)
	kind := ProblemSetup
	if errors.Is(err, ErrNotInstalled) {
		kind = ProblemNotInstalled
	}
	s.problem = &Problem{Kind: kind, Message: err.Error()}
	s.hold(HoldStartFailed)
}
