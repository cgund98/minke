package agent

// What people ask of a session's agent. Call these methods only from a function
// that SupervisorService.Do runs: they work on the state that the loop owns.

// History returns the conversation as the CLI keeps it. It may be read outside Do.
func (s *Supervisor) History() ConversationHistory { return s.history }

// CheckNewMessage says whether a message was accepted before, and if not, whether
// there is room for it.
func (s *Supervisor) CheckNewMessage(id MessageID) (known bool, err error) {
	return checkNewMessage(s.requested.Outbox, s.sentMessages, id)
}

// Accept takes a message that was stored, and lets everything that waits go out.
func (s *Supervisor) Accept(m Message) {
	s.requested.Outbox = withMessage(s.requested.Outbox, m)
	s.requested.Hold, s.problem = HoldNone, nil
}

// ReleaseAll lets every message go out, also those that failed. The caller has
// stored that.
func (s *Supervisor) ReleaseAll() {
	outbox, failed := withoutFailures(s.requested.Outbox)
	for _, id := range failed {
		s.observed.Released[id] = true
	}
	clear(s.observed.AgentsDied)
	s.observed.NotTaken = ""
	s.requested.Outbox = outbox
	s.requested.Hold, s.problem = HoldNone, nil
}

// StopTurn ends the turn, and the start of a sandbox or agent for one.
func (s *Supervisor) StopTurn(reason HoldReason) {
	_, waiting := firstWaiting(s.requested.Outbox)
	if s.observed.TurnRunning || waiting || reason != HoldStopped {
		s.hold(reason)
	}
	s.requested.StopRequested = true
	if s.doing == ActionStartSandbox || s.doing == ActionStartAgent {
		s.cancelAction()
	}
}

// Withdraw takes a waiting message out of the outbox. PutBack undoes that.
func (s *Supervisor) Withdraw(id MessageID) (WithdrawnMessage, error) {
	index, err := findWithdrawable(s.requested.Outbox, s.observed.Sent, id)
	if err != nil {
		return WithdrawnMessage{}, err
	}
	withdrawn := WithdrawnMessage{message: s.requested.Outbox[index], index: index}
	s.dropFromOutbox(id)
	return withdrawn, nil
}

// WithdrawnMessage is a message that was taken out of the outbox, and its place.
type WithdrawnMessage struct {
	message OutboxMessage
	index   int
}

// PutBack returns a message to its place in the outbox.
func (s *Supervisor) PutBack(m WithdrawnMessage) {
	s.requested.Outbox = withMessageAt(s.requested.Outbox, m.index, m.message)
}

// Answer answers an open request. Only the first answer counts: the next gets an
// *AlreadyAnsweredError with what the first one chose.
func (s *Supervisor) Answer(requestID string, answer Answer) error {
	if err := checkAnswerable(s.live.Requests, s.answers, requestID); err != nil {
		return err
	}
	s.answers[requestID] = answer
	return nil
}

// ModelAndEffort returns the choice for the session.
func (s *Supervisor) ModelAndEffort() ModelAndEffort { return s.requested.Model }

// SetModelAndEffort applies from the next message on. The caller has stored it.
func (s *Supervisor) SetModelAndEffort(chosen ModelAndEffort) { s.requested.Model = chosen }

// IdleAgent returns the agent, or ErrAgentNotIdle when none runs or it is busy.
func (s *Supervisor) IdleAgent() (RunningAgent, error) {
	if s.agent == nil || s.observed.TurnRunning {
		return nil, ErrAgentNotIdle
	}
	return s.agent, nil
}
