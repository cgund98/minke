// Package fakeagent is an agent for the end-to-end tests. It runs no program and
// speaks no CLI's protocol: it does what the first word of a message says.
//
//	say …     answers with the rest
//	write …   has the rest as text that it is still writing, until it is interrupted
//	ask       asks for approval to run a command, then says "Done"
//	question  asks a question, then says what was chosen
//	work      reads, edits, runs tests that fail and then pass, asks a subagent, and says "Worked"
//	look      reads a file, and works until it is interrupted
//	hang      works until it is interrupted
//	busy      fails because the model's servers are busy
//	limit     fails because of a usage limit, which ends in an hour
//	retry     says that it tries a failed request again, and works until it is interrupted
//	crash     ends in the middle of its turn
//	Resolve … keeps both sides of each conflict in the files between backticks
//	Address … writes the file addressed.txt
//
// A message without words gets the number of its files.
//
// The last two begin messages that Minke itself writes.
//
// Only a build with the tag "fakeagent" contains it.
package fakeagent

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/cgund98/minke/backend/internal/domain/agent"
)

// Shell runs a script in the folder of a session.
type Shell func(ctx context.Context, sessionID, script string) error

// Runtime is an agent.Runtime without programs of its own.
type Runtime struct {
	folder    string
	installed bool
	shell     Shell
}

var _ agent.Runtime = (*Runtime)(nil)

// New returns a Runtime that keeps its conversations in folder. One that is not
// installed cannot start.
func New(folder string, installed bool, shell Shell) *Runtime {
	return &Runtime{folder: folder, installed: installed, shell: shell}
}

// Name returns the name that is stored with a session.
func (r *Runtime) Name() string { return "fake" }

// NewHistory returns a reader of the conversation's file.
func (r *Runtime) NewHistory(_ string, id agent.ConversationID) agent.ConversationHistory {
	return &history{path: r.path(id)}
}

func (r *Runtime) path(id agent.ConversationID) string {
	if id == "" {
		return ""
	}
	return filepath.Join(r.folder, string(id)+".jsonl")
}

// Models returns some that no real agent has.
func (r *Runtime) Models() []agent.Model {
	return []agent.Model{
		{ID: "", Name: "Default model", Efforts: []string{"low", "xhigh"}},
		{ID: "fake-large", Name: "Large", Efforts: []string{"low", "xhigh"}},
		{ID: "fake-small", Name: "Small"},
		{ID: "fake-old", Name: "Old", Older: true},
	}
}

// StopLeftoverProcesses has nothing to do: the agents are part of this program.
func (r *Runtime) StopLeftoverProcesses(context.Context, string) error { return nil }

// Ask answers every question with the same commit message. A text about a file called
// usage-limit gets a refusal.
func (r *Runtime) Ask(_ context.Context, q agent.OneOffQuestion) (string, error) {
	switch {
	case !r.installed:
		return "", fmt.Errorf("%w: the test wants no agent", agent.ErrNotInstalled)
	case strings.Contains(q.Text, "usage-limit"):
		return "", &agent.AnswerError{Message: "You've hit your limit"}
	}
	return "Written by the agent\n\nIt says why.", nil
}

// Start continues the conversation if it has a file, and otherwise begins a new one.
func (r *Runtime) Start(_ context.Context, options agent.StartOptions) (agent.RunningAgent, error) {
	if !r.installed {
		return nil, fmt.Errorf("%w: the test wants no agent", agent.ErrNotInstalled)
	}
	id := options.ConversationID
	if id != "" {
		_, err := os.Stat(r.path(id))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			id = ""
		case err != nil:
			return nil, err
		}
	}
	if id == "" {
		id = agent.ConversationID(rand.Text())
	}
	if err := os.MkdirAll(r.folder, 0o700); err != nil {
		return nil, err
	}
	a := &running{id: id, path: r.path(id), events: make(chan agent.Event, eventBuffer)}
	a.shell = func(ctx context.Context, script string) error { return r.shell(ctx, options.SessionID, script) }
	return a, nil
}
