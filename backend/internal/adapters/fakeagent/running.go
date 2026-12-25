package fakeagent

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/cgund98/minke/backend/internal/domain/agent"
)

const (
	eventBuffer = 256
	question    = "Tea or coffee?"
)

var (
	errEnded  = errors.New("the agent has ended")
	errInTurn = errors.New("a turn is running")
)

// running is one started agent. It has no goroutine: each call does all that
// follows from it.
type running struct {
	id     agent.ConversationID
	path   string
	shell  func(ctx context.Context, script string) error
	events chan agent.Event // Read all the time, so a send under the lock goes on.

	mu     sync.Mutex // Guards what follows, and the order of the events.
	ended  bool
	inTurn bool
	// messages counts what it was sent.
	messages int
	open     *agent.Request     // What it waits for.
	writes   *agent.PartialText // What it is writing.
	output   string
}

func (a *running) ConversationID() agent.ConversationID { return a.id }

func (a *running) Events() <-chan agent.Event { return a.events }

func (a *running) ErrorOutput() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.output
}

func (a *running) SendMessage(ctx context.Context, m agent.Message) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch {
	case a.ended:
		return errEnded
	case a.inTurn:
		return errInTurn
	}
	a.inTurn = true
	a.messages++
	a.events <- agent.Event{TurnBegan: true}
	if err := a.add(agent.Entry{ID: string(m.ID), Kind: agent.EntryUser, Message: &m}); err != nil {
		return err
	}
	if m.Continue {
		return a.answer("Went on")
	}
	word, rest, _ := strings.Cut(m.Text, " ")
	switch word {
	case "":
		return a.answer(fmt.Sprintf("Got %d files", len(m.Attachments)))
	case "say":
		return a.answer(rest)
	case "write":
		a.writes = &agent.PartialText{ModelMessageID: rand.Text(), Text: rest}
		a.events <- agent.Event{Partial: a.writes}
	case "ask":
		return a.ask(agent.Request{
			Tool:     agent.ToolCall{Kind: agent.ToolCommand, Name: "Shell", Title: "make"},
			CallHash: "make",
		})
	case "question":
		return a.ask(agent.Request{
			Tool: agent.ToolCall{Kind: agent.ToolQuestion, Name: "Question", Title: question},
			Questions: []agent.Question{{
				Text: question, Header: "Drink",
				Options: []agent.QuestionOption{{Label: "Tea", Description: "Green"}, {Label: "Coffee", Description: "Black"}},
			}},
		})
	case "work":
		return a.work(sampleWork())
	case "look":
		return a.run(sampleWork()[:1])
	case "background":
		return a.work(backgroundWork())
	case "hang":
	case "busy":
		return a.fail(agent.Problem{Kind: agent.ProblemBusy, Message: "Repeated 529 Overloaded errors."})
	case "limit":
		return a.fail(agent.Problem{
			Kind: agent.ProblemUsageLimit, Message: "You've hit your limit.", ResetsAt: time.Now().Add(time.Hour),
		})
	case "retry":
		a.events <- agent.Event{Retry: &agent.Retry{
			Attempt: 3, MaxAttempts: 10, Kind: agent.ProblemBusy, At: time.Now().Add(time.Minute),
		}}
	case "crash":
		a.output = "Error: EIO: i/o error, read"
		a.end()
	case "Resolve":
		script := ""
		for i, path := range strings.Split(rest, "`") {
			if i%2 == 1 {
				script += fmt.Sprintf("sed -E '/^(<{7} |={7}$|>{7} )/d' '%s' > .resolved && mv .resolved '%s' || exit 1\n", path, path)
			}
		}
		if err := a.shell(ctx, script); err != nil {
			return err
		}
		return a.answer("Kept both sides")
	case "Address":
		if err := a.shell(ctx, "echo addressed > addressed.txt"); err != nil {
			return err
		}
		return a.answer("Addressed it")
	default:
		return a.fail(agent.Problem{Kind: agent.ProblemOther, Message: fmt.Sprintf("the fake agent does not know %q", word)})
	}
	return nil
}

// InterruptTurn ends the turn, and leaves nothing open.
func (a *running) InterruptTurn(context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ended {
		return errEnded
	}
	return a.interrupt()
}

func (a *running) interrupt() error {
	if !a.inTurn {
		return nil
	}
	if request := a.open; request != nil {
		a.open = nil
		a.events <- agent.Event{RequestWithdrawn: request.ID}
		result := &agent.ToolResult{CallID: request.Tool.ID, Output: "interrupted", Failed: true}
		if err := a.add(agent.Entry{Kind: agent.EntryToolResult, Result: result}); err != nil {
			return err
		}
	}
	if written := a.writes; written != nil {
		a.writes = nil
		if err := a.add(agent.Entry{Kind: agent.EntryText, ModelMessageID: written.ModelMessageID, Text: written.Text}); err != nil {
			return err
		}
	}
	if err := a.add(agent.Entry{Kind: agent.EntryInterrupted}); err != nil {
		return err
	}
	a.endTurn(agent.TurnEnd{Interrupted: true})
	return nil
}

func (a *running) AnswerRequest(_ context.Context, id string, answer agent.Answer) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ended {
		return errEnded
	}
	request := a.open
	if request == nil || request.ID != id {
		return nil // Withdrawn meanwhile.
	}
	a.open = nil
	denied := answer.Decision == agent.DecisionDeny
	result := &agent.ToolResult{CallID: request.Tool.ID, Output: "ran", Decision: answer.Decision}
	text := "Done"
	switch {
	case denied:
		result.Output, result.Failed = "denied", true
	case len(request.Questions) > 0:
		result.Output = answer.Answers[question]
		text = "You chose " + result.Output
	}
	if err := a.add(agent.Entry{Kind: agent.EntryToolResult, Result: result}); err != nil {
		return err
	}
	return a.answer(text)
}

func (a *running) SetModelAndEffort(context.Context, agent.ModelAndEffort) error { return nil }

// ContextUsage grows with each message that this agent got.
func (a *running) ContextUsage(context.Context) (agent.ContextUsage, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ended {
		return agent.ContextUsage{}, errEnded
	}
	return agent.ContextUsage{Limit: 200_000, Parts: []agent.ContextUsagePart{
		{Name: "Messages", Tokens: 60_000 * a.messages},
		{Name: "Tools", Tokens: 17_000},
		{Name: "System prompt", Tokens: 2_600},
		{Name: "Memory files", Tokens: 400},
	}}, nil
}

// Stop interrupts the turn, as a CLI that may save does.
func (a *running) Stop(context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ended {
		return nil
	}
	err := a.interrupt()
	a.end()
	return err
}

// The functions below need the lock.

// add saves an entry before it reports it, so that the history is never behind.
func (a *running) add(entry agent.Entry) error {
	if entry.ID == "" {
		entry.ID = rand.Text()
	}
	entry.At = time.Now()
	if err := save(a.path, entry); err != nil {
		return err
	}
	shown := brief(entry)
	a.events <- agent.Event{Entry: &shown}
	return nil
}

func (a *running) answer(text string) error {
	if err := a.add(agent.Entry{Kind: agent.EntryText, ModelMessageID: rand.Text(), Text: text}); err != nil {
		return err
	}
	a.endTurn(agent.TurnEnd{})
	return nil
}

func (a *running) fail(problem agent.Problem) error {
	if err := a.add(agent.Entry{Kind: agent.EntryError, Text: problem.Message, Problem: &problem}); err != nil {
		return err
	}
	a.endTurn(agent.TurnEnd{Problem: &problem})
	return nil
}

func (a *running) ask(request agent.Request) error {
	request.ID, request.Tool.ID = rand.Text(), rand.Text()
	if err := a.add(agent.Entry{Kind: agent.EntryToolCall, ModelMessageID: rand.Text(), Tool: &request.Tool}); err != nil {
		return err
	}
	a.open = &request
	a.events <- agent.Event{Request: &request}
	return nil
}

func (a *running) endTurn(end agent.TurnEnd) {
	a.inTurn = false
	a.events <- agent.Event{TurnEnded: &end}
}

func (a *running) end() {
	a.ended = true
	close(a.events)
}
