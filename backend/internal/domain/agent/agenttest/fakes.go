package agenttest

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cgund98/minke/backend/internal/domain/agent"
)

// Repository is a Repository that outlives the services, as a database does.
type Repository struct {
	mu       sync.Mutex
	Sessions map[string]*agent.StoredSession
	Failing  bool
}

// NewRepository returns one with the session s1.
func NewRepository() *Repository {
	return &Repository{Sessions: map[string]*agent.StoredSession{"s1": {}}}
}

// ErrRepository is what a failing Repository returns.
var ErrRepository = errors.New("disk full")

func (m *Repository) change(id string, f func(*agent.StoredSession)) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case m.Failing:
		return ErrRepository
	case m.Sessions[id] == nil:
		return agent.ErrNoSession
	}
	f(m.Sessions[id])
	return nil
}

func (m *Repository) changeMessage(id agent.MessageID, f func(s *agent.StoredSession, i int)) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.Sessions {
		if i := slices.IndexFunc(s.Outbox, func(o agent.OutboxMessage) bool { return o.ID == id }); i >= 0 {
			f(s, i)
		}
	}
	return nil
}

func (m *Repository) ListSessionIDs(context.Context) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var ids []string
	for id := range m.Sessions {
		ids = append(ids, id)
	}
	return ids, nil
}

func (m *Repository) GetBySessionID(_ context.Context, id string) (stored agent.StoredSession, err error) {
	err = m.change(id, func(s *agent.StoredSession) {
		stored = *s
		stored.Outbox, stored.AllowedCalls = slices.Clone(s.Outbox), slices.Clone(s.AllowedCalls)
	})
	return stored, err
}

func (m *Repository) UpdateConversationID(_ context.Context, id string, c agent.ConversationID) error {
	return m.change(id, func(s *agent.StoredSession) {
		if s.ConversationID != c {
			s.ConversationID, s.ContextUsage = c, nil
		}
	})
}

func (m *Repository) UpdateRunID(_ context.Context, id, runID string) error {
	return m.change(id, func(s *agent.StoredSession) { s.RunID = runID })
}

func (m *Repository) UpdateLastActiveAt(_ context.Context, id string, at time.Time) error {
	return m.change(id, func(s *agent.StoredSession) { s.LastActiveAt = at })
}

func (m *Repository) UpdateHoldReason(_ context.Context, id string, r agent.HoldReason) error {
	return m.change(id, func(s *agent.StoredSession) { s.HoldReason = r })
}

func (m *Repository) UpdateModelAndEffort(_ context.Context, id string, c agent.ModelAndEffort) error {
	return m.change(id, func(s *agent.StoredSession) { s.ModelAndEffort = c })
}

func (m *Repository) UpdateContextUsage(_ context.Context, id string, usage agent.ContextUsage) error {
	return m.change(id, func(s *agent.StoredSession) { s.ContextUsage = &usage })
}

func (m *Repository) AddAllowedCall(_ context.Context, id, hash string) error {
	return m.change(id, func(s *agent.StoredSession) { s.AllowedCalls = append(s.AllowedCalls, hash) })
}

func (m *Repository) AddToOutbox(_ context.Context, id string, message agent.Message) error {
	return m.change(id, func(s *agent.StoredSession) {
		s.Outbox = append(s.Outbox, agent.OutboxMessage{Message: message})
	})
}

func (m *Repository) ClearMessageFailures(_ context.Context, id string) error {
	return m.change(id, func(s *agent.StoredSession) {
		for i := range s.Outbox {
			s.Outbox[i].FailureReason = ""
		}
	})
}

func (m *Repository) MarkMessageFailed(_ context.Context, id agent.MessageID, reason string) error {
	return m.changeMessage(id, func(s *agent.StoredSession, i int) { s.Outbox[i].FailureReason = reason })
}

func (m *Repository) RemoveFromOutbox(_ context.Context, id agent.MessageID) error {
	return m.changeMessage(id, func(s *agent.StoredSession, i int) { s.Outbox = slices.Delete(s.Outbox, i, i+1) })
}

// WithTransaction puts back what was there when fn fails.
func (m *Repository) WithTransaction(ctx context.Context, fn func(ctx context.Context) error) error {
	before := map[string]agent.StoredSession{}
	m.mu.Lock()
	for id, s := range m.Sessions {
		before[id] = *s
	}
	m.mu.Unlock()
	err := fn(ctx)
	if err != nil {
		m.mu.Lock()
		defer m.mu.Unlock()
		for id, s := range before {
			*m.Sessions[id] = s
		}
	}
	return err
}

// Add adds an empty session.
func (m *Repository) Add(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Sessions[id] = &agent.StoredSession{}
}

// Stored returns what is stored of s1.
func (m *Repository) Stored(t *testing.T) agent.StoredSession {
	t.Helper()
	s, err := m.GetBySessionID(context.Background(), "s1")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// Sandbox runs from the first EnsureRunning on.
type Sandbox struct {
	mu      sync.Mutex
	status  agent.SandboxStatus
	err     error
	changed func(string)
	Blocked bool // EnsureRunning waits for its context.
}

// NewSandbox returns one that is available and does not run.
func NewSandbox() *Sandbox { return &Sandbox{status: agent.SandboxStatus{Available: true}} }

// Fail makes EnsureRunning return err. Nil: it works.
func (f *Sandbox) Fail(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

func (f *Sandbox) EnsureRunning(ctx context.Context, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Blocked {
		f.mu.Unlock()
		<-ctx.Done()
		f.mu.Lock()
		return ctx.Err()
	}
	f.status.Running = f.err == nil
	return f.err
}

func (f *Sandbox) Status(string) agent.SandboxStatus {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.status
}

func (f *Sandbox) WatchChanges(ctx context.Context, changed func(string)) {
	f.mu.Lock()
	f.changed = changed
	f.mu.Unlock()
	<-ctx.Done()
}

func (f *Sandbox) Set(status agent.SandboxStatus) {
	f.mu.Lock()
	f.status = status
	f.mu.Unlock()
	f.changed("s1")
}

// CLI is the Runtime. Its conversation outlives its agents, as a file does.
type CLI struct {
	mu        sync.Mutex
	Saved     []agent.Entry
	unsaved   []agent.Entry // Lost if the agent dies.
	Delivered map[agent.MessageID]agent.DeliveryStatus
	agents    []*Agent
	Leftovers bool // An agent of an earlier Minke still runs.
	saveDelay time.Duration
	// DieAt ends the agent at one point of a message.
	DieAt      string
	Deaths     int // How often DieAt applies.
	StartErr   error
	Deaf       bool              // It ignores InterruptTurn.
	Hanging    bool              // InterruptTurn does not return before its context ends.
	Unread     bool              // It leaves its messages in its input.
	ReadsAtEnd bool              // It reads such a message when it is stopped.
	Messages   []agent.MessageID // What it was sent.
	NotesSent  []string          // The note of each, or "".
	Unfinished bool              // The conversation ends inside a turn.
	// HidesContext makes ContextUsage return only when its context or the agent ends.
	HidesContext     bool
	ContextQuestions int // How often ContextUsage was called.
	ExtraContext     int // Tokens besides those of the messages.
	// Conversation is the ID that its next agents say.
	Conversation agent.ConversationID
	// KnownModels is what people can choose.
	KnownModels []agent.Model
}

// Agent is one that the CLI has started.
type Agent struct {
	cli          *CLI
	conversation agent.ConversationID
	Reports      chan agent.Event // What it says, as the stream does.
	once         sync.Once
	Gone         chan struct{}
	Answers      map[string]agent.Answer
	Model        agent.ModelAndEffort
	unread       *agent.Message
}

// NewCLI returns a CLI that nobody has used.
func NewCLI() *CLI {
	return &CLI{Delivered: map[agent.MessageID]agent.DeliveryStatus{}, saveDelay: 100 * time.Millisecond, Deaths: 1, Conversation: "c1"}
}

func (c *CLI) Name() string { return "fake" }

func (c *CLI) NewHistory(_ string, id agent.ConversationID) agent.ConversationHistory {
	return &history{cli: c, empty: id == ""}
}

func (c *CLI) Start(_ context.Context, _ agent.StartOptions) (agent.RunningAgent, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.StartErr != nil {
		return nil, c.StartErr
	}
	if c.Leftovers {
		return nil, errors.New("two agents at a time")
	}
	for _, a := range c.agents {
		select {
		case <-a.Gone:
		default:
			return nil, errors.New("two agents at a time")
		}
	}
	a := &Agent{cli: c, conversation: c.Conversation, Reports: make(chan agent.Event, 256), Gone: make(chan struct{}), Answers: map[string]agent.Answer{}}
	c.agents = append(c.agents, a)
	return a, nil
}

// Models are not for the runner.
func (c *CLI) Models() []agent.Model { return c.KnownModels }

// Ask is not for the runner.
func (c *CLI) Ask(context.Context, agent.OneOffQuestion) (string, error) { return "", nil }

func (c *CLI) StopLeftoverProcesses(context.Context, string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Leftovers = false
	return nil
}

// Change changes the fields while an agent runs.
func (c *CLI) Change(f func(c *CLI)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	f(c)
}

func (c *CLI) Agent(t *testing.T) *Agent {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.agents) == 0 {
		t.Fatal("no agent has started")
	}
	return c.agents[len(c.agents)-1]
}

func (c *CLI) Starts() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.agents)
}

// save writes what the stream has shown, a little late, as the CLI does.
func (c *CLI) save() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, entry := range c.unsaved {
		entry.Position = int64(len(c.Saved) + 1)
		c.Saved = append(c.Saved, entry)
		if entry.Kind == agent.EntryUser {
			c.Delivered[agent.MessageID(entry.ID)] = agent.DeliveredUnanswered
		}
	}
	c.unsaved = nil
}

func (a *Agent) Say(entry agent.Entry) {
	a.cli.mu.Lock()
	a.cli.unsaved = append(a.cli.unsaved, entry)
	a.cli.mu.Unlock()
	a.Reports <- agent.Event{Entry: &entry}
	time.AfterFunc(a.cli.saveDelay, func() {
		select {
		case <-a.Gone:
		default:
			a.cli.save()
		}
	})
}

func (a *Agent) EndTurn(end agent.TurnEnd) {
	a.cli.mu.Lock()
	a.cli.Unfinished = false
	a.cli.mu.Unlock()
	a.Reports <- agent.Event{TurnEnded: &end}
}

// die ends the process without saving.
func (a *Agent) Die() {
	a.once.Do(func() {
		a.cli.mu.Lock()
		a.cli.unsaved = nil
		a.cli.mu.Unlock()
		close(a.Gone)
		close(a.Reports)
	})
}

func (a *Agent) diesAt(point string) bool {
	a.cli.mu.Lock()
	dies := a.cli.DieAt == point && a.cli.Deaths > 0
	if dies {
		a.cli.Deaths--
	}
	a.cli.mu.Unlock()
	if dies {
		a.Die()
	}
	return dies
}

func (a *Agent) ConversationID() agent.ConversationID { return a.conversation }
func (a *Agent) Events() <-chan agent.Event           { return a.Reports }
func (a *Agent) ErrorOutput() string                  { return "EIO: i/o error" }

func (a *Agent) SendMessage(_ context.Context, m agent.Message) error {
	a.cli.mu.Lock()
	a.cli.Messages = append(a.cli.Messages, m.ID)
	a.cli.NotesSent = append(a.cli.NotesSent, m.Note)
	unread := a.cli.Unread
	if unread {
		a.unread = &m
	}
	a.cli.mu.Unlock()
	if unread {
		return nil
	}
	if a.diesAt("before the message") {
		return errors.New("broken pipe")
	}
	if a.diesAt("after the write") {
		return nil
	}
	a.cli.mu.Lock()
	a.cli.Unfinished = true
	a.cli.mu.Unlock()
	a.Reports <- agent.Event{TurnBegan: true}
	a.Say(agent.Entry{ID: string(m.ID), Kind: agent.EntryUser, Message: &m})
	if a.cli.DieAt == "after it was saved" {
		a.cli.save()
		a.diesAt("after it was saved")
	}
	return nil
}

func (a *Agent) InterruptTurn(ctx context.Context) error {
	if a.cli.Hanging {
		<-ctx.Done()
		return ctx.Err()
	}
	if a.cli.Deaf {
		return nil
	}
	a.Say(agent.Entry{ID: fmt.Sprintf("interrupted-%p-%d", a, len(a.cli.Messages)), Kind: agent.EntryInterrupted})
	a.EndTurn(agent.TurnEnd{Interrupted: true})
	return nil
}

func (a *Agent) AnswerRequest(_ context.Context, id string, answer agent.Answer) error {
	a.cli.mu.Lock()
	defer a.cli.mu.Unlock()
	a.Answers[id] = answer
	return nil
}

func (a *Agent) SetModelAndEffort(_ context.Context, m agent.ModelAndEffort) error {
	a.cli.mu.Lock()
	defer a.cli.mu.Unlock()
	a.Model = m
	return nil
}

// ContextUsage grows by 10 with each message, unless the CLI hides it. A model that was
// chosen has twice the limit.
func (a *Agent) ContextUsage(ctx context.Context) (agent.ContextUsage, error) {
	a.cli.mu.Lock()
	a.cli.ContextQuestions++
	hangs, tokens := a.cli.HidesContext, 10*len(a.cli.Messages)+a.cli.ExtraContext
	limit := 100
	if a.Model.Model != "" {
		limit = 200
	}
	a.cli.mu.Unlock()
	if hangs {
		select {
		case <-ctx.Done():
			return agent.ContextUsage{}, ctx.Err()
		case <-a.Gone:
			return agent.ContextUsage{}, errors.New("the agent has ended")
		}
	}
	return agent.ContextUsage{Limit: limit, Parts: []agent.ContextUsagePart{{Name: "Messages", Tokens: tokens}}}, nil
}

func (a *Agent) Stop(context.Context) error {
	a.cli.mu.Lock()
	if a.unread != nil && a.cli.ReadsAtEnd {
		a.cli.unsaved = append(a.cli.unsaved, agent.Entry{ID: string(a.unread.ID), Kind: agent.EntryUser, Message: a.unread})
		a.cli.Unfinished = true
	}
	a.cli.mu.Unlock()
	a.cli.save()
	a.Die()
	return nil
}

type history struct {
	cli   *CLI
	empty bool
}

func (h *history) NewestPage(_ context.Context, limit int, sent []agent.MessageID) (agent.HistoryPage, map[agent.MessageID]agent.DeliveryStatus, error) {
	h.cli.mu.Lock()
	defer h.cli.mu.Unlock()
	deliveries := map[agent.MessageID]agent.DeliveryStatus{}
	for _, id := range sent {
		deliveries[id] = agent.NotDelivered
		if status, ok := h.cli.Delivered[id]; ok && !h.empty {
			deliveries[id] = status
		}
	}
	if h.empty || len(h.cli.Saved) == 0 {
		return agent.HistoryPage{}, deliveries, nil
	}
	first := max(0, len(h.cli.Saved)-limit)
	entries := slices.Clone(h.cli.Saved[first:])
	return agent.HistoryPage{
		Entries: entries, Start: agent.PageCursor{Position: entries[0].Position, EntryID: entries[0].ID},
		HasOlder: first > 0, TurnUnfinished: h.cli.Unfinished,
	}, deliveries, nil
}

func (h *history) PageFrom(ctx context.Context, cursor agent.PageCursor, sent []agent.MessageID) (agent.HistoryPage, map[agent.MessageID]agent.DeliveryStatus, error) {
	h.cli.mu.Lock()
	n := len(h.cli.Saved) - int(cursor.Position) + 1
	h.cli.mu.Unlock()
	return h.NewestPage(ctx, n, sent)
}

func (h *history) PageBefore(_ context.Context, cursor agent.PageCursor, limit int) (agent.HistoryPage, error) {
	h.cli.mu.Lock()
	defer h.cli.mu.Unlock()
	end := int(cursor.Position) - 1
	first := max(0, end-limit)
	entries := slices.Clone(h.cli.Saved[first:end])
	return agent.HistoryPage{Entries: entries, Start: agent.PageCursor{Position: int64(first + 1)}, HasOlder: first > 0}, nil
}

func (h *history) FullEntries(_ context.Context, key string) ([]agent.Entry, error) {
	h.cli.mu.Lock()
	defer h.cli.mu.Unlock()
	for _, entry := range h.cli.Saved {
		if entry.ID == key {
			return []agent.Entry{entry}, nil
		}
	}
	return nil, agent.ErrNoEntry
}

func (h *history) SubagentEntries(context.Context, string, bool) ([]agent.Entry, error) {
	return nil, nil
}

func (h *history) FindCalls(_ context.Context, text string) (places []agent.CallPlace, err error) {
	h.cli.mu.Lock()
	defer h.cli.mu.Unlock()
	for _, id := range agent.CallsContaining(h.cli.Saved, text) {
		places = append(places, agent.CallPlace{Key: id})
	}
	return places, nil
}

func (h *history) Search(_ context.Context, words []string, limit int) (found []agent.Entry, err error) {
	h.cli.mu.Lock()
	defer h.cli.mu.Unlock()
	for _, entry := range h.cli.Saved {
		if strings.Contains(entry.Text, words[0]) && len(found) < limit {
			found = append(found, entry)
		}
	}
	return found, nil
}
