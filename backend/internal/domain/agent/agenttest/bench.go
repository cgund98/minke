// Package agenttest runs the services for tests, with a scripted agent CLI, a
// sandbox that does nothing, and a repository in memory.
package agenttest

import (
	"context"
	"log/slog"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/chat"
	"github.com/cgund98/minke/backend/internal/domain/events"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
)

// Bench is one Minke with fakes around it. It runs inside a synctest bubble.
type Bench struct {
	T          *testing.T
	Repository *Repository
	Sandbox    *Sandbox
	CLI        *CLI
	Events     *events.Bus
	Turns      *worktree.Turns
	Notes      *Notes
	Deleting   bool // The session.
	*chat.Service
	*agent.OverviewService
	*agent.SupervisorService
}

// NewBench returns a Bench that has started. Call CloseMinke at the end.
func NewBench(t *testing.T) *Bench {
	t.Helper()
	b := &Bench{T: t, Repository: NewRepository(), Sandbox: NewSandbox(), CLI: NewCLI()}
	b.StartMinke()
	return b
}

// InBench runs a test in a Bench of its own.
func InBench(t *testing.T, test func(b *Bench)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		b := NewBench(t)
		test(b)
		b.CloseMinke()
	})
}

// StartMinke starts the services on what the fakes hold.
func (b *Bench) StartMinke() {
	logger := slog.New(slog.DiscardHandler)
	b.Events = events.NewBus()
	b.Turns = worktree.NewTurns()
	if b.Notes == nil {
		b.Notes = &Notes{}
	}
	b.OverviewService = agent.NewOverviewService(b.Events)
	b.SupervisorService = agent.NewSupervisorService(agent.SupervisorOptions{
		Runtime: b.CLI, Repository: b.Repository, Sandbox: b.Sandbox, Turns: b.Turns, Notes: b.Notes, Overview: b.OverviewService, Chats: chat.NewEventPublisher(b.Events), Logger: logger,
	})
	b.Turns.WhenEnded(b.Look, func(string) {})
	b.Service = chat.NewService(chat.Options{
		Sessions: sessions{b}, Supervisors: b.SupervisorService, Runtime: b.CLI, Repository: b.Repository, Transactions: b.Repository, Logger: logger,
	})
	b.succeed(b.Start(b.T.Context()))
	synctest.Wait()
}

type sessions struct{ *Bench }

func (sessions) CheckSkill(context.Context, string, string) error { return nil }

func (s sessions) CheckExists(context.Context, string) error {
	if s.Deleting {
		return worktree.ErrDeleting
	}
	return nil
}

// CloseMinke stops them. StartMinke may follow.
func (b *Bench) CloseMinke() {
	b.T.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	b.succeed(b.Close(ctx))
}

// SendAndSettle sends a message to s1, and lets time pass.
func (b *Bench) SendAndSettle(id string) {
	b.T.Helper()
	b.succeed(b.Send(b.T.Context(), "s1", agent.Message{ID: agent.MessageID(id), Text: "do " + id}))
	b.Settle()
}

// Settle lets the time pass that saving and reading take.
func (b *Bench) Settle() {
	time.Sleep(3 * time.Second)
	synctest.Wait()
}

// ReadChat returns the rows of s1 and its state.
func (b *Bench) ReadChat() (rows []agent.ChatItem, head agent.Head) {
	b.T.Helper()
	synctest.Wait()
	all, err := b.Chat(b.T.Context(), "s1")
	b.succeed(err)
	for _, row := range all.Rows {
		if row.Value.Head != nil {
			head = *row.Value.Head
		} else {
			rows = append(rows, *row.Value.Item)
		}
	}
	return rows, head
}

// Summary returns the only session on the list.
func (b *Bench) Summary() agent.SessionSummary {
	b.T.Helper()
	for _, row := range b.Overview().Rows {
		if row.Value.Session != nil {
			return *row.Value.Session
		}
	}
	return agent.SessionSummary{}
}

// Issue returns what stops every session, or nil.
func (b *Bench) Issue() *agent.AppWideIssue {
	b.T.Helper()
	for _, row := range b.Overview().Rows {
		if row.Value.Issue != nil {
			return row.Value.Issue
		}
	}
	return nil
}

func (b *Bench) succeed(err error) {
	b.T.Helper()
	if err != nil {
		b.T.Fatal(err)
	}
}

// Notes is what the agent is to be told about its worktree.
type Notes struct {
	mu   sync.Mutex
	note string
	// Without is returned for a session that has no worktree.
}

// Set stores a note.
func (n *Notes) Set(note string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.note = note
}

func (n *Notes) Note(context.Context, string) (string, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.note, nil
}

func (n *Notes) NoteDelivered(context.Context, string) error {
	n.Set("")
	return nil
}
