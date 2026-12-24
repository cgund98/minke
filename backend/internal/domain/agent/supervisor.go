package agent

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"
)

const (
	// maxHistoryRows is when the oldest rows leave memory. The window keeps them.
	maxHistoryRows   = 1000
	maxLiveEntries   = 512
	firstReadDelay   = 120 * time.Millisecond // The CLI saves about 100 ms late.
	maxReadDelay     = 2 * time.Second
	publishInterval  = 50 * time.Millisecond
	slowPublish      = 200 * time.Millisecond // For long texts.
	slowPublishBytes = 32 << 10
	retryDelay       = 2 * time.Second // After an action failed for no reason of the session.
	maxClockCheck    = 30 * time.Second
	// contextUsageInterval is how often a turn may ask what fills the context.
	contextUsageInterval = 5 * time.Second
	contextUsageTimeout  = 5 * time.Second
	// maxContextFailures is how often in a row an agent may fail to answer in a turn, or after it.
	maxContextFailures = 3
)

// errSupervisorEnded means that the caller has to find the session's new one.
var errSupervisorEnded = errors.New("the supervisor has ended")

// supervisorDependencies is what every Supervisor shares.
type supervisorDependencies struct {
	runtime    Runtime
	repository Repository
	sandbox    SessionSandbox
	turns      WorktreeTurns
	notes      WorktreeNotes
	overview   *OverviewService
	chats      ChatPublisher
	logger     *slog.Logger
}

// Supervisor owns one session's agent. Its loop owns every field below "state" and
// takes one request, event, or result at a time, so nothing there needs a lock.
//
// The loop does no slow work. Beside it run at most one action, one history read, and
// one question about the context, and each sends its result back. So Stop is heard
// while a sandbox starts.
type Supervisor struct {
	supervisorDependencies
	id   string
	list *RevisionedList[ChatRow]

	requests chan func()   // Unbuffered: received means that it will run.
	results  chan func()   // Holds three, one per goroutine beside the loop.
	wake     chan struct{} // Holds one: "look again".
	loaded   chan struct{} // Closed when the chat was read for the first time, or could not be.
	ended    chan struct{} // Closed when the loop has returned and s is forgotten.

	// State, owned by the loop.
	requested      RequestedState
	observed       ObservedState
	history        ConversationHistory
	conversationID ConversationID
	page           HistoryPage
	live           LiveActivity
	liveEntries    int64 // How many the stream has shown, for their order.
	answers        map[string]Answer
	allowed        map[string]bool
	agent          RunningAgent
	problem        *Problem // Why the last turn, or bringing the agent up, failed.
	status         SessionStatus
	since          time.Time

	doing        ActionKind // Empty while no action runs.
	cancelAction context.CancelFunc
	retryAt      time.Time // After a failed action.

	reading    bool
	shownOnce  bool      // The history was read before leftovers were stopped.
	readAt     time.Time // When to read next. Zero: not needed.
	readDelay  time.Duration
	missingFor time.Time // Since when a settled entry waits for the history.
	// agentGeneration counts ended agents, so that a read begun before the end is
	// not taken for the last one.
	agentGeneration int
	agentRan        bool   // At least one of ours has ended.
	lastOutput      string // The error output of the last one that ended.
	recovering      bool   // An earlier Minke left a run.
	stopExpected    bool   // We ended the agent ourselves.
	removed         bool   // The session is being deleted. Its summary changes no more.
	agentStartedAt  int64  // The last position in the history when the agent started.
	sentMessages    map[MessageID]bool

	contextUsage   *ContextUsage // Replaced, never changed.
	askingContext  bool
	askContextAt   time.Time // When to ask next. Zero: not needed.
	contextAskedAt time.Time
	// contextFailures counts the questions without an answer since the last answer or turn.
	contextFailures int

	publishedAt  time.Time
	publishAfter time.Time // Text that is being written waits until then.
	readOnce     bool      // Whatever came of it.
	quietSince   time.Time // Since when nobody needs this Supervisor.
}

func newSupervisor(dependencies supervisorDependencies, id string, stored StoredSession) *Supervisor {
	allowed := make(map[string]bool, len(stored.AllowedCalls))
	for _, hash := range stored.AllowedCalls {
		allowed[hash] = true
	}
	dependencies.logger = dependencies.logger.With("session", id)
	return &Supervisor{
		supervisorDependencies: dependencies, id: id, list: NewRevisionedList[ChatRow](),
		requests: make(chan func()), results: make(chan func(), 3),
		wake: make(chan struct{}, 1), ended: make(chan struct{}), loaded: make(chan struct{}),
		requested: restoreRequested(stored), observed: restoreObserved(stored),
		history: dependencies.runtime.NewHistory(id, stored.ConversationID), conversationID: stored.ConversationID,
		answers: map[string]Answer{}, allowed: allowed, sentMessages: map[MessageID]bool{}, recovering: stored.RunID != "",
		contextUsage: stored.ContextUsage,
		status:       StatusStopped, since: stored.LastActiveAt, quietSince: wallClock(),
	}
}

// wallClock leaves out the monotonic clock, which stops while the computer sleeps.
func wallClock() time.Time { return time.Now().Round(0) }

// loop runs until ctx ends and the agent is gone, or until nobody needs it.
func (s *Supervisor) loop(ctx context.Context) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	closing := ctx.Done()
	for {
		var events <-chan Event
		if s.agent != nil {
			events = s.agent.Events()
		}
		select {
		case request := <-s.requests:
			request()
		case result := <-s.results:
			result()
		case event, open := <-events:
			if open {
				s.apply(event)
			} else {
				s.agentEnded()
			}
		case <-s.wake:
		case <-timer.C:
		case <-closing:
			closing = nil
			s.close()
		}
		next, finished := s.step(context.WithoutCancel(ctx))
		if finished {
			return
		}
		timer.Reset(next)
	}
}

func (s *Supervisor) dropFromOutbox(id MessageID) {
	s.requested.Outbox = withoutMessage(s.requested.Outbox, id)
	delete(s.observed.AgentsDied, id)
	delete(s.observed.Released, id)
	if s.observed.Sent == id {
		s.observed.Sent = ""
	}
	if s.observed.NotTaken == id {
		s.observed.NotTaken = ""
	}
}

// close records why messages will wait, before the agent is stopped.
func (s *Supervisor) close() {
	s.requested.Closing = true
	s.retryAt = time.Time{}
	_, waiting := firstWaiting(s.requested.Outbox)
	if s.requested.Hold == HoldNone && (s.observed.TurnRunning || waiting) {
		s.requested.Hold = HoldMinkeQuit
	}
	switch s.doing {
	case ActionStartSandbox, ActionStartAgent, ActionStopLeftoverProcesses,
		ActionInterruptTurn, ActionAnswerRequest, ActionSetModelAndEffort, ActionSendMessage:
		s.cancelAction() // An agent that hangs would use up the time to stop it.
	}
}

// step does what follows from the present state, and returns when to look again.
func (s *Supervisor) step(ctx context.Context) (next time.Duration, finished bool) {
	now := wallClock()
	s.observe(now)
	s.keepTurn()
	next = maxClockCheck
	again := func(at time.Time) { next = min(next, max(at.Sub(now), time.Millisecond)) }

	if !s.readAt.IsZero() && !s.reading && !s.requested.Closing {
		if now.Before(s.readAt) {
			again(s.readAt)
		} else {
			s.startReading(ctx)
		}
	}

	if s.observed.LeftoversPossible && !s.reading && s.readAt.IsZero() && len(s.page.Entries) == 0 && !s.shownOnce {
		s.shownOnce = true // Old chats are readable while the sandbox's runtime is away.
		s.startReading(ctx)
	}

	if !s.askContextAt.IsZero() && s.agent != nil && !s.askingContext && !s.requested.Closing {
		if now.Before(s.askContextAt) {
			again(s.askContextAt)
		} else {
			s.askContextUsage(ctx, now)
		}
	}

	if s.doing == "" && now.Before(s.retryAt) {
		again(s.retryAt)
	} else if s.doing == "" {
		action := DecideNextAction(s.requested, s.observed)
		switch {
		case action.Kind == ActionReadHistory:
			if !s.reading {
				s.startReading(ctx)
			}
		case action.Kind == ActionSendMessage && !s.turns.TakeForAgent(s.id):
			// A Git step runs. Its end makes this loop look again.
		case action.Kind != ActionRest:
			s.perform(ctx, action)
		case action.LookAgain > 0:
			again(now.Add(action.LookAgain))
		}
	}
	// After the action, because the status may say what is being done.
	if now.Before(s.publishAfter) {
		again(s.publishAfter)
	} else {
		s.publish(now)
	}
	if s.doing == "" && !s.reading && !s.askingContext && s.agent == nil {
		if s.requested.Closing {
			return 0, true
		}
		if s.idleFor(now) >= idleTimeout {
			return 0, true
		}
	}
	return next, false
}

// keepTurn holds the worktree while the agent may change files in it. A turn can also
// begin without a message, when a background task ends.
func (s *Supervisor) keepTurn() {
	o := &s.observed
	switch {
	case o.AgentRunning && (o.TurnRunning || o.BackgroundTasks > 0):
		s.turns.TakeForAgent(s.id)
	case !o.AgentRunning || o.Sent == "":
		s.turns.EndForAgent(s.id)
	}
}

// observe fills in what others own, and what follows from the state itself.
func (s *Supervisor) observe(now time.Time) {
	o := &s.observed
	sandbox := s.sandbox.Status(s.id)
	o.Now, o.SandboxAvailable, o.SandboxRunning = now, sandbox.Available, sandbox.Running
	o.AppWideIssue = s.overview.hasIssue()
	o.AgentRunning = s.agent != nil
	if s.requested.Hold == HoldSetupFailed && sandbox.Running {
		s.requested.Hold, s.problem = HoldNone, nil // Somebody has tried again.
	}
	if s.requested.StopRequested && !o.TurnRunning && o.Sent == "" {
		s.requested.StopRequested, o.InterruptedAt = false, time.Time{}
	}
	s.requested.AnsweredRequests = s.requested.AnsweredRequests[:0]
	for _, request := range s.live.Requests {
		if _, answered := s.answers[request.ID]; answered {
			s.requested.AnsweredRequests = append(s.requested.AnsweredRequests, request.ID)
		} else if s.allowed[request.CallHash] && request.CallHash != "" {
			// The same call was allowed for this session.
			s.answers[request.ID] = Answer{Decision: DecisionAllowOnce}
			s.requested.AnsweredRequests = append(s.requested.AnsweredRequests, request.ID)
		}
	}
}

func (s *Supervisor) idleFor(now time.Time) time.Duration {
	// The outbox keeps it alive: an app-wide issue may end at any time.
	if len(s.requested.Outbox) > 0 && s.requested.Hold == HoldNone {
		s.quietSince = now
	}
	return now.Sub(s.quietSince)
}

// apply only records. What follows from it is DecideNextAction's business.
func (s *Supervisor) apply(event Event) {
	now := wallClock()
	live := &s.live
	s.publishAfter = time.Time{}
	switch {
	case event.Entry != nil:
		if len(live.Settled) >= maxLiveEntries {
			s.problem = &Problem{Kind: ProblemHistoryUnreadable, Message: "The agent's conversation does not appear in its history."}
			s.requested.StopRequested = true
			s.requested.Hold = HoldTurnFailed
			return
		}
		entry := *event.Entry
		entry.Position = liveOrder + s.liveEntries
		s.liveEntries++
		live.Settled = append(live.Settled, entry)
		live.Retry = nil
		s.readSoon(now)
		if s.askContextAt.IsZero() && s.contextFailures < maxContextFailures {
			s.askContextAt = s.contextAskedAt.Add(contextUsageInterval)
		}
	case event.Partial != nil:
		live.Partial, live.Retry = event.Partial, nil
		// Text comes in many small pieces, and each is sent whole.
		interval := publishInterval
		if len(event.Partial.Text) > slowPublishBytes {
			interval = slowPublish
		}
		s.publishAfter = s.publishedAt.Add(interval)
	case event.TurnBegan:
		s.observed.TurnRunning, live.TurnRunning = true, true
		s.contextFailures = 0
		s.problem = nil
	case event.TurnEnded != nil:
		s.turnEnded(now, *event.TurnEnded)
	case event.Request != nil:
		live.Requests = append(slices.Clone(live.Requests), *event.Request)
	case event.RequestWithdrawn != "":
		live.Requests = withoutRequest(live.Requests, event.RequestWithdrawn)
	case event.Retry != nil:
		live.Retry = event.Retry
	case event.BackgroundTasks != nil:
		live.BackgroundTasks, s.observed.BackgroundTasks = *event.BackgroundTasks, *event.BackgroundTasks
		s.observed.QuietSince = now
	}
}

func (s *Supervisor) turnEnded(now time.Time, end TurnEnd) {
	s.observed.TurnRunning, s.live.TurnRunning = false, false
	s.observed.QuietSince, s.observed.InterruptedAt = now, time.Time{}
	s.requested.StopRequested = false
	s.askContextAt, s.contextFailures = now, 0
	s.live.Partial, s.live.Requests, s.live.Retry = nil, nil, nil
	s.problem = end.Problem
	switch {
	case end.Interrupted:
	case end.Problem == nil:
		s.overview.solveIssue()
	case end.Problem.AppWide():
		// Held by the issue and not by this session, so that solving it once is enough.
		s.overview.reportIssue(*end.Problem)
	default:
		s.hold(HoldTurnFailed)
	}
	s.readSoon(now)
}

// hold keeps an earlier reason, except that opening elsewhere beats all.
func (s *Supervisor) hold(reason HoldReason) {
	if s.requested.Hold == HoldNone || reason == HoldOpenElsewhere {
		s.requested.Hold = reason
	}
}

// agentEnded runs once the process is gone and will write no more. Settled entries
// stay on screen until the last read, so nothing flickers.
func (s *Supervisor) agentEnded() {
	now := wallClock()
	s.lastOutput = s.agent.ErrorOutput()
	s.agent = nil
	s.agentGeneration++
	s.observed.HistoryRead, s.observed.TurnRunning, s.observed.BackgroundTasks = false, false, 0
	s.observed.QuietSince, s.observed.InterruptedAt = now, time.Time{}
	s.observed.Model = ModelAndEffort{}
	s.askContextAt = time.Time{}
	s.live.TurnRunning, s.live.BackgroundTasks = false, 0
	s.live.Partial, s.live.Requests, s.live.Retry = nil, nil, nil
	clear(s.answers)
	s.quietSince, s.agentRan = now, true
}

// askContextUsage asks the agent what fills its context, and stores the answer. So it is
// known while no agent runs, and none has to start for it.
func (s *Supervisor) askContextUsage(ctx context.Context, now time.Time) {
	s.askingContext, s.askContextAt, s.contextAskedAt = true, time.Time{}, now
	id, runningAgent, history := s.id, s.agent, s.history
	go func() { // Ends with the timeout or the agent, and always sends: results has room.
		askCtx, cancel := context.WithTimeout(ctx, contextUsageTimeout)
		usage, err := runningAgent.ContextUsage(askCtx)
		cancel()
		if err == nil {
			if storeErr := s.repository.UpdateContextUsage(ctx, id, usage); storeErr != nil {
				s.logger.Warn("could not store what fills the context", "error", storeErr)
			}
		}
		s.results <- func() {
			s.askingContext = false
			if err != nil {
				s.contextNotSaid(err)
				return
			}
			s.contextFailures = 0
			if history == s.history { // Not of a conversation that was replaced meanwhile.
				s.contextUsage = &usage
			}
		}
	}()
}

// contextNotSaid asks again later, but not forever: a turn asks anew.
func (s *Supervisor) contextNotSaid(err error) {
	if s.agent == nil {
		return // It has ended, which is no failure.
	}
	s.contextFailures++
	if s.contextFailures == 1 { // One line for all of them.
		s.logger.Info("the agent did not say what fills its context", "error", err)
	}
	switch {
	case s.contextFailures >= maxContextFailures:
		s.askContextAt = time.Time{} // Also what an entry has asked for meanwhile.
	case s.askContextAt.IsZero():
		s.askContextAt = wallClock().Add(contextUsageInterval)
	}
}

// readSoon asks for a read when the CLI has probably saved what it said.
func (s *Supervisor) readSoon(now time.Time) {
	s.readDelay = firstReadDelay
	s.readAt = now.Add(s.readDelay)
}

func (s *Supervisor) startReading(ctx context.Context) {
	s.reading, s.readAt = true, time.Time{}
	history, start, generation := s.history, s.page.Start, s.agentGeneration
	fresh := len(s.page.Entries) == 0
	limit := pageSize
	if len(s.page.Entries) > maxHistoryRows {
		fresh, limit = true, maxHistoryRows/2
	}
	sent := make([]MessageID, len(s.requested.Outbox))
	for i, m := range s.requested.Outbox {
		sent[i] = m.ID
	}
	go func() { // Reads a local file, and always sends: results has room.
		var page HistoryPage
		var deliveries map[MessageID]DeliveryStatus
		err := ErrBranchChanged
		if !fresh {
			page, deliveries, err = history.PageFrom(ctx, start, sent)
		}
		if errors.Is(err, ErrBranchChanged) {
			page, deliveries, err = history.NewestPage(ctx, limit, sent)
		}
		s.results <- func() { s.finishReading(history, page, deliveries, err, generation) }
	}()
}

func (s *Supervisor) finishReading(history ConversationHistory, page HistoryPage, deliveries map[MessageID]DeliveryStatus, err error, generation int) {
	now := wallClock()
	s.reading, s.readOnce = false, true
	if history != s.history {
		return // Of a conversation that was replaced meanwhile.
	}
	if err != nil {
		s.logger.Warn("could not read the conversation", "error", err)
		s.problem = &Problem{Kind: ProblemHistoryUnreadable, Message: "The agent's conversation cannot be read."}
		s.readDelay = maxReadDelay
		s.readAt, s.retryAt = now.Add(s.readDelay), now.Add(s.readDelay)
		return
	}
	if s.problem != nil && s.problem.Kind == ProblemHistoryUnreadable {
		s.problem = nil
	}
	if page.Start.Position > s.page.Start.Position && len(s.page.Entries) > 0 {
		s.list.ForgetBefore(page.Start.Position)
	}
	s.page = page
	s.observed.Deliveries = deliveries
	s.live.Settled = s.live.withoutSaved(page)
	if s.observed.Sent != "" && deliveries[s.observed.Sent] >= DeliveredUnanswered {
		s.observed.Sent = ""
	}
	if s.agent != nil && writtenElsewhere(page.Entries, s.agentStartedAt, s.sentMessages) {
		s.hold(HoldOpenElsewhere)
	}
	if s.agent == nil && generation == s.agentGeneration && !s.observed.LeftoversPossible {
		s.finishRun()
	}
	s.scheduleNextRead(now)
}

// scheduleNextRead reads again, less and less often, while something is missing.
func (s *Supervisor) scheduleNextRead(now time.Time) {
	if len(s.live.Settled) == 0 && s.observed.Sent == "" {
		s.missingFor = time.Time{}
		return
	}
	if s.missingFor.IsZero() {
		s.missingFor = now
	}
	if !s.observed.TurnRunning && len(s.live.Settled) > 0 && now.Sub(s.missingFor) > deliveryTimeout && s.problem == nil {
		s.problem = &Problem{Kind: ProblemHistoryUnreadable, Message: "The agent's conversation does not appear in its history."}
	}
	s.readDelay = min(max(s.readDelay, firstReadDelay)*2, maxReadDelay)
	s.readAt = now.Add(s.readDelay)
}

// finishRun is the last read of an ended agent, or the first read of all. It finds
// a crash from the conversation, not from a flag that a crash would not have set.
func (s *Supervisor) finishRun() {
	s.live = LiveActivity{} // The CLI does not remember the rest either.
	s.missingFor = time.Time{}
	if s.observed.HistoryRead {
		return
	}
	s.observed.HistoryRead = true
	sent, ranBefore := s.observed.Sent, s.agentRan || s.recovering
	s.observed.Sent = ""
	// An agent that seemed not to take its message may have begun with it at the end.
	expected := s.stopExpected && s.observed.NotTaken == ""
	s.stopExpected, s.recovering = false, false
	if !ranBefore || expected || s.requested.Closing {
		return
	}
	if next, waiting := firstWaiting(s.requested.Outbox); waiting && s.agentRan {
		s.observed.AgentsDied[cmp.Or(sent, next.ID)]++ // It is sent again, but not forever.
	}
	sandbox := s.sandbox.Status(s.id)
	switch {
	case s.agentRan && sandbox.Available && !sandbox.Running && !sandbox.Restarting:
		s.hold(HoldSandboxStopped)
	case s.page.TurnUnfinished && !sandbox.Restarting:
		s.problem = &Problem{Kind: ProblemCrashed, Message: "The agent ended in the middle of its turn.", Output: s.lastOutput}
		s.hold(HoldTurnFailed)
	}
}

// publish shows the present state to the windows.
func (s *Supervisor) publish(now time.Time) {
	s.publishedAt, s.publishAfter = now, time.Time{}
	status := ComputeSessionStatus(s.requested, s.observed, s.live, s.doing)
	if status != s.status {
		s.status, s.since = status, now
	}
	items := BuildChatItems(s.page, s.live, describeOutbox(s.requested.Outbox, s.requested.Hold, s.observed.Sent))
	head := Head{
		Status: status, Since: s.since, Activity: describeProgress(status, s.doing, items, s.sandbox.Status(s.id).Stage),
		Requests: unansweredRequests(s.live.Requests, s.answers), Retry: s.live.Retry,
		Hold: s.requested.Hold, Problem: s.problem, CanContinue: canContinue(s.observed, s.page, s.problem),
		ModelAndEffort: s.requested.Model, ContextUsage: s.contextUsage, Older: s.page.Older(),
	}
	if change, changed := s.list.ReplaceRows(buildChatRows(items, head)); changed {
		s.chats.PublishChatChange(s.id, change)
	}
	if s.readOnce {
		select {
		case <-s.loaded:
		default:
			close(s.loaded)
		}
	}
	if s.removed {
		return
	}
	s.overview.setSummary(SessionSummary{
		ID: s.id, Status: status, Since: s.since, Activity: head.Activity, Hold: head.Hold,
		WaitingMessages: len(s.requested.Outbox), OpenRequests: len(head.Requests),
		BackgroundTasks: s.observed.BackgroundTasks,
		Problem:         kindOf(s.problem), Retrying: head.Retry != nil,
	})
}

// do runs f on the loop and waits for it. When ctx ends before the loop took f, it
// never runs.
func (s *Supervisor) do(ctx context.Context, f func() error) error {
	result := make(chan error, 1)
	request := func() {
		s.quietSince = wallClock()
		result <- f()
	}
	select {
	case s.requests <- request:
		return <-result // f does no I/O.
	case <-s.ended:
		return errSupervisorEnded
	case <-ctx.Done():
		return ctx.Err()
	}
}

// look makes the loop decide again. It never waits.
func (s *Supervisor) look() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}
