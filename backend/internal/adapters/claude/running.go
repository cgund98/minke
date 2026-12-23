package claude

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/cgund98/minke/backend/internal/adapters/agentprocess"
	"github.com/cgund98/minke/backend/internal/domain/agent"
)

const (
	eventBuffer = 256
	// How long Stop waits for a turn to end, and then for the CLI to save and exit.
	stopTurnWait = 500 * time.Millisecond
	stopWait     = time.Second
)

var errEnded = errors.New("the CLI has ended")

// running is one CLI process.
//
// One goroutine reads its output, and only that one touches the fields under
// "reader". It ends when the process does, and then closes events.
type running struct {
	id         agent.ConversationID
	process    agentprocess.Process
	logger     *slog.Logger
	events     chan agent.Event
	firstEvent chan agent.Event // Passed on by the reader. Holds one.
	turnEnded  chan struct{}    // Holds one. Tells Stop that a turn has ended.

	writing sync.Mutex // One line at a time.

	mu       sync.Mutex // Guards what follows.
	ended    bool
	waiting  map[string]chan controlResponse
	requests map[string]permissionRequest
	inTurn   bool
	current  agent.ModelAndEffort

	// Reader.
	problem *agent.Problem // Of the turn.
	resets  time.Time      // Of the usage limit, once the CLI has said so.
	message string         // The model message that is being written.
	settled int            // Its texts that have settled.
	partial strings.Builder
	skipped int
}

type permissionRequest struct {
	Subtype   string          `json:"subtype"`
	ToolName  string          `json:"tool_name"`
	ToolUseID string          `json:"tool_use_id"`
	Input     json.RawMessage `json:"input"`
}

type controlResponse struct {
	Subtype   string          `json:"subtype"`
	RequestID string          `json:"request_id"`
	Response  json.RawMessage `json:"response"`
	Error     string          `json:"error"`
}

// streamLine is what only the stream has.
type streamLine struct {
	State           string            `json:"state"`
	RequestID       string            `json:"request_id"`
	Request         permissionRequest `json:"request"`
	Response        controlResponse   `json:"response"`
	Attempt         int               `json:"attempt"`
	MaxRetries      int               `json:"max_retries"`
	RetryDelayMS    int64             `json:"retry_delay_ms"`
	Tasks           []json.RawMessage `json:"tasks"`
	ParentToolUseID string            `json:"parent_tool_use_id"`
	Event           struct {
		Type    string `json:"type"`
		Message struct {
			ID string `json:"id"`
		} `json:"message"`
		ContentBlock struct {
			Type string `json:"type"`
		} `json:"content_block"`
		Delta struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"delta"`
	} `json:"event"`
	RateLimitInfo struct {
		Status   string `json:"status"`
		ResetsAt int64  `json:"resetsAt"`
	} `json:"rate_limit_info"`
	IsError        bool   `json:"is_error"`
	Result         string `json:"result"`
	TerminalReason string `json:"terminal_reason"`
	APIErrorStatus int    `json:"api_error_status"`
	APIErrorType   string `json:"api_error_type"`
}

func newRunning(id agent.ConversationID, process agentprocess.Process, logger *slog.Logger) *running {
	return &running{
		id: id, process: process, logger: logger,
		events: make(chan agent.Event, eventBuffer), firstEvent: make(chan agent.Event, 1), turnEnded: make(chan struct{}, 1),
		waiting: map[string]chan controlResponse{}, requests: map[string]permissionRequest{},
	}
}

func (a *running) ConversationID() agent.ConversationID { return a.id }

func (a *running) Events() <-chan agent.Event { return a.events }

func (a *running) ErrorOutput() string { return a.process.ErrorOutput() }

func (a *running) read() {
	lines := make(chan []byte)
	go func() { // Ends with the process, whose output then ends.
		defer close(lines)
		reader := bufio.NewReaderSize(a.process.Stdout(), 256<<10)
		for {
			raw, _, err := readLine(reader)
			if err != nil {
				if !errors.Is(err, io.EOF) {
					a.logger.Warn("could not read the CLI's output", "error", err)
				}
				return
			}
			if raw != nil {
				lines <- raw
			}
		}
	}()
	for open := true; open; {
		select {
		case event := <-a.firstEvent:
			a.events <- event
		case raw, more := <-lines:
			if open = more; more {
				a.handle(raw)
			}
		}
	}
	<-a.process.Done()
	// What it has started goes with it, or it would work on without anybody.
	if err := a.process.Kill(context.Background()); err != nil {
		a.logger.Error("could not stop what the CLI had started", "error", err)
	}
	if a.skipped > 0 {
		a.logger.Info("the CLI wrote lines that Minke does not know", "count", a.skipped)
	}
	a.mu.Lock()
	a.ended = true
	for id, answer := range a.waiting {
		close(answer)
		delete(a.waiting, id)
	}
	a.mu.Unlock()
	close(a.events)
}

func (a *running) handle(raw []byte) {
	var l line
	var s streamLine
	if json.Unmarshal(raw, &l) != nil || json.Unmarshal(raw, &s) != nil {
		a.skipped++
		return
	}
	if s.ParentToolUseID != "" {
		return // Of a subagent. Its result is what counts.
	}
	if l.Timestamp.IsZero() {
		l.Timestamp = time.Now()
	}
	switch l.Type {
	case "control_response":
		a.mu.Lock()
		answer, ok := a.waiting[s.Response.RequestID]
		delete(a.waiting, s.Response.RequestID)
		a.mu.Unlock()
		if ok {
			answer <- s.Response
		}
	case "control_request":
		a.asked(s.RequestID, s.Request)
	case "control_cancel_request":
		a.mu.Lock()
		delete(a.requests, s.RequestID)
		a.mu.Unlock()
		a.events <- agent.Event{RequestWithdrawn: s.RequestID}
	case "command_lifecycle":
		if s.State == "started" {
			a.beginTurn()
		}
	case "stream_event":
		a.writes(s)
	case "assistant", "user":
		if l.Type == "assistant" {
			a.beginTurn()
			if problem := l.problem(); problem != nil {
				a.problem = a.withReset(problem)
			}
		}
		for _, entry := range l.entries(false) {
			if entry.Problem != nil {
				entry.Problem = a.problem
			}
			if entry.Kind == agent.EntryText && entry.ModelMessageID == a.message {
				a.settled++
			}
			a.events <- agent.Event{Entry: &entry}
		}
	case "rate_limit_event":
		if s.RateLimitInfo.Status == "rejected" && s.RateLimitInfo.ResetsAt > 0 {
			a.resets = time.Unix(s.RateLimitInfo.ResetsAt, 0)
		}
	case "system":
		a.system(&l, s)
	case "result":
		a.endTurn(l.Subtype, s)
	default:
		a.skipped++
	}
}

func (a *running) system(l *line, s streamLine) {
	switch l.Subtype {
	case "api_retry":
		at := time.Now().Add(time.Duration(s.RetryDelayMS) * time.Millisecond)
		retry := &agent.Retry{Attempt: s.Attempt, MaxAttempts: s.MaxRetries, At: at}
		if problem := l.problem(); problem != nil {
			retry.Kind = problem.Kind
		}
		a.events <- agent.Event{Retry: retry}
	case "background_tasks_changed":
		count := len(s.Tasks)
		a.events <- agent.Event{BackgroundTasks: &count}
	default:
		for _, entry := range l.entries(false) {
			a.events <- agent.Event{Entry: &entry}
		}
	}
}

// writes follows the text of a model message. Text settles as an entry of its own.
func (a *running) writes(s streamLine) {
	switch s.Event.Type {
	case "message_start":
		a.beginTurn()
		a.message, a.settled = s.Event.Message.ID, 0
	case "content_block_start":
		a.partial.Reset()
	case "content_block_delta":
		if s.Event.Delta.Type != "text_delta" {
			return
		}
		a.partial.WriteString(s.Event.Delta.Text)
		a.events <- agent.Event{Partial: &agent.PartialText{
			ModelMessageID: a.message, SettledBefore: a.settled, Text: a.partial.String(),
		}}
	}
}

func (a *running) beginTurn() {
	a.mu.Lock()
	began := !a.inTurn
	a.inTurn = true
	a.mu.Unlock()
	if began {
		a.problem = nil
		a.events <- agent.Event{TurnBegan: true}
	}
}

// endTurn trusts the error fields: a result can say "success" after a failure.
func (a *running) endTurn(subtype string, s streamLine) {
	end := agent.TurnEnd{Interrupted: strings.HasPrefix(s.TerminalReason, "aborted")}
	if !end.Interrupted {
		end.Problem = a.problem
		if end.Problem == nil && (s.IsError || s.TerminalReason == "api_error" || strings.HasPrefix(subtype, "error")) {
			end.Problem = a.withReset(problemOf(cmp.Or(s.APIErrorType, subtype), s.APIErrorStatus, s.Result))
		}
	}
	a.mu.Lock()
	a.inTurn = false
	clear(a.requests)
	a.mu.Unlock()
	a.problem = nil
	a.events <- agent.Event{TurnEnded: &end}
	select {
	case a.turnEnded <- struct{}{}:
	default:
	}
}

// withReset turns a refused request into a usage limit when its end is known.
func (a *running) withReset(problem *agent.Problem) *agent.Problem {
	if problem.Kind == agent.ProblemBusy && a.resets.After(time.Now()) {
		problem.Kind, problem.ResetsAt = agent.ProblemUsageLimit, a.resets
	}
	return problem
}

func (a *running) asked(id string, request permissionRequest) {
	if request.Subtype != "can_use_tool" {
		a.respond(id, map[string]any{"subtype": "error", "request_id": id, "error": "not supported"})
		return
	}
	call, in := toolCall(request.ToolUseID, request.ToolName, request.Input)
	asked := agent.Request{ID: id, Tool: call}
	if request.ToolName == questionTool {
		asked.Questions = questions(in)
	} else {
		asked.CallHash = callHash(request.ToolName, request.Input)
	}
	a.mu.Lock()
	a.requests[id] = request
	a.mu.Unlock()
	a.events <- agent.Event{Request: &asked}
}

// respond answers from the reader, which must not wait for the CLI to read.
func (a *running) respond(id string, response map[string]any) {
	go func() { // Ends when the CLI reads or ends.
		if err := a.write(context.Background(), map[string]any{"type": "control_response", "response": response}); err != nil {
			a.logger.Warn("could not answer the CLI", "request", id, "error", err)
		}
	}()
}

// write sends one line. When ctx ends first, the write goes on without the caller,
// who then has to stop the agent.
func (a *running) write(ctx context.Context, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { // Ends when the CLI reads, or with the process, which closes the pipe.
		a.writing.Lock()
		defer a.writing.Unlock()
		_, err := a.process.Stdin().Write(append(raw, '\n'))
		done <- err
	}()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// control sends a request to the CLI itself, and reads the answer into result.
func (a *running) control(ctx context.Context, request map[string]any, result any) error {
	id, answer := uuid.NewString(), make(chan controlResponse, 1)
	a.mu.Lock()
	if a.ended {
		a.mu.Unlock()
		return errEnded
	}
	a.waiting[id] = answer
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.waiting, id)
		a.mu.Unlock()
	}()
	writeErr := a.write(ctx, map[string]any{"type": "control_request", "request_id": id, "request": request})
	if writeErr != nil {
		return writeErr
	}
	select {
	case response, ok := <-answer:
		switch {
		case !ok:
			return errEnded
		case response.Subtype != "success":
			return errors.New(response.Error)
		case result == nil || len(response.Response) == 0:
			return nil
		}
		return json.Unmarshal(response.Response, result)
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (a *running) SendMessage(ctx context.Context, m agent.Message) error {
	return a.write(ctx, map[string]any{
		"type": "user", "uuid": m.ID, "parent_tool_use_id": nil,
		"message": map[string]any{"role": "user", "content": composeText(m)},
	})
}

func (a *running) InterruptTurn(ctx context.Context) error {
	return a.control(ctx, map[string]any{"subtype": "interrupt"}, nil)
}

func (a *running) AnswerRequest(ctx context.Context, id string, answer agent.Answer) error {
	a.mu.Lock()
	request, ok := a.requests[id]
	delete(a.requests, id)
	a.mu.Unlock()
	if !ok {
		return nil // Withdrawn meanwhile.
	}
	// The CLI's own proposals for lasting permission are never sent back: they
	// change its mode and write settings into the folder.
	response := map[string]any{"behavior": "deny", "message": "The user denied this."}
	if answer.Decision != agent.DecisionDeny {
		input, err := answeredInput(request.Input, answer.Answers)
		if err != nil {
			return err
		}
		response = map[string]any{"behavior": "allow", "updatedInput": input}
	}
	return a.write(ctx, map[string]any{"type": "control_response", "response": map[string]any{
		"subtype": "success", "request_id": id, "response": response,
	}})
}

func answeredInput(input json.RawMessage, answers map[string]string) (json.RawMessage, error) {
	if len(answers) == 0 {
		return input, nil
	}
	fields := map[string]json.RawMessage{}
	if err := json.Unmarshal(input, &fields); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(answers)
	if err != nil {
		return nil, err
	}
	fields["answers"] = raw
	return json.Marshal(fields)
}

func (a *running) SetModelAndEffort(ctx context.Context, m agent.ModelAndEffort) error {
	a.mu.Lock()
	current := a.current
	a.mu.Unlock()
	if m.Model != current.Model {
		request := map[string]any{"subtype": "set_model"}
		if m.Model != "" { // Without it, the CLI goes back to its own choice.
			request["model"] = m.Model
		}
		if err := a.control(ctx, request, nil); err != nil {
			return err
		}
		current.Model = m.Model
	}
	if m.Effort != current.Effort {
		var effort any
		if m.Effort != "" {
			effort = m.Effort
		}
		err := a.control(ctx, map[string]any{
			"subtype": "apply_flag_settings", "settings": map[string]any{"effortLevel": effort},
		}, nil)
		if err != nil {
			return err
		}
		current.Effort = m.Effort
	}
	a.mu.Lock()
	a.current = current
	a.mu.Unlock()
	return nil
}

func (a *running) ContextUsage(ctx context.Context) ([]agent.ContextUsagePart, error) {
	var usage struct {
		Categories []struct {
			ID     string `json:"id"`
			Name   string `json:"name"`
			Tokens int    `json:"tokens"`
			Kind   string `json:"kind"`
		} `json:"categories"`
	}
	if err := a.control(ctx, map[string]any{"subtype": "get_context_usage"}, &usage); err != nil {
		return nil, fmt.Errorf("asking the CLI for its context: %w", err)
	}
	parts := make([]agent.ContextUsagePart, len(usage.Categories))
	for i, c := range usage.Categories {
		parts[i] = agent.ContextUsagePart{ID: c.ID, Name: c.Name, Tokens: c.Tokens, Kind: c.Kind}
	}
	return parts, nil
}

// Stop ends the turn, so that the transcript says so, and closes the input, on
// which the CLI saves and exits. What is left then is killed.
func (a *running) Stop(ctx context.Context) error {
	a.mu.Lock()
	inTurn := a.inTurn
	a.mu.Unlock()
	if inTurn {
		select { // Of an earlier turn.
		case <-a.turnEnded:
		default:
		}
		turnCtx, cancel := context.WithTimeout(ctx, stopTurnWait)
		if err := a.InterruptTurn(turnCtx); err == nil {
			select {
			case <-a.turnEnded:
			case <-turnCtx.Done():
			}
		}
		cancel()
	}
	if err := a.process.Stdin().Close(); err != nil {
		a.logger.Debug("could not close the CLI's input", "error", err)
	}
	timer := time.NewTimer(stopWait)
	defer timer.Stop()
	select {
	case <-a.process.Done():
	case <-timer.C:
	case <-ctx.Done():
	}
	return a.process.Kill(ctx)
}
