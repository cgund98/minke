package fakeagent

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/cgund98/minke/backend/internal/domain/agent"
)

// call is a tool call that has ended.
type call struct {
	tool   agent.ToolCall
	input  map[string]any
	result agent.ToolResult
	inside []call // Of a subagent.
	says   string // By a subagent, after its calls.
}

func command(text, output string, exitCode int) call {
	result := agent.ToolResult{Output: output}
	if exitCode != 0 {
		result.Failed, result.ExitCode = true, &exitCode
	}
	return call{
		tool:  agent.ToolCall{Kind: agent.ToolCommand, Name: "Shell", Title: text},
		input: map[string]any{"command": text}, result: result,
	}
}

func read(path, text string) call {
	return call{
		tool:  agent.ToolCall{Kind: agent.ToolRead, Name: "Read", Title: path},
		input: map[string]any{"path": path},
		result: agent.ToolResult{
			Output: text, Lines: strings.Count(text, "\n") + 1, Excerpt: &agent.FileExcerpt{First: 1, Text: text},
		},
	}
}

func edit(path string, result agent.ToolResult) call {
	result.Output = "saved"
	return call{
		tool:  agent.ToolCall{Kind: agent.ToolEdit, Name: "Edit", Title: path},
		input: map[string]any{"path": path}, result: result,
	}
}

// sampleWork has one call of each look. The row of the failed tests does not carry
// their last line.
func sampleWork() []call {
	var tests strings.Builder
	for i := range 200 {
		fmt.Fprintf(&tests, "test %d passed in no time at all\n", i+1)
	}
	return []call{
		read("src/a.ts", "export const a = 1"),
		edit("src/b.ts", agent.ToolResult{
			Added: 1, Created: true, Patch: []agent.PatchHunk{{Before: 1, After: 1, Lines: []string{"+export const b = 2"}}},
		}),
		command("make test", tests.String()+"the needle is missing", 2),
		edit("src/a.ts", agent.ToolResult{
			Added: 1, Removed: 1,
			Patch: []agent.PatchHunk{{Before: 1, After: 1, Lines: []string{"-export const a = 1", "+export const a = 3"}}},
		}),
		command("make test", "all passed", 0),
		{
			tool:   agent.ToolCall{Kind: agent.ToolAgent, Name: "Agent", Title: "Look around"},
			input:  map[string]any{"description": "Look around", "prompt": "Find everything."},
			result: agent.ToolResult{Output: "There is nothing else.", Calls: 1},
			inside: []call{read("src/c.ts", "export const hidden = 4")},
		},
	}
}

// backgroundWork has a subagent whose call ends when it starts.
func backgroundWork() []call {
	return []call{{
		tool:   agent.ToolCall{Kind: agent.ToolAgent, Name: "Agent", Title: "Look later"},
		input:  map[string]any{"description": "Look later", "prompt": "Find everything."},
		result: agent.ToolResult{Output: "It was started.", Background: true},
		inside: []call{read("src/c.ts", "export const hidden = 4")},
		says:   "Found one file.",
	}}
}

func (a *running) work(calls []call) error {
	if err := a.run(calls); err != nil {
		return err
	}
	return a.answer("Worked")
}

// run makes the calls, and leaves the turn open.
func (a *running) run(calls []call) error {
	for _, c := range calls {
		started, ended := c.entries()
		var inside []agent.Entry
		for _, inner := range c.inside {
			first, last := inner.entries()
			inside = append(inside, first, last)
		}
		if c.says != "" {
			inside = append(inside, agent.Entry{
				ID: rand.Text(), Kind: agent.EntryText, ModelMessageID: rand.Text(), Text: c.says,
			})
		}
		for _, entry := range inside {
			entry.At = time.Now()
			if err := save(subagentPath(a.path, started.Tool.ID), entry); err != nil {
				return err
			}
		}
		if err := a.add(started); err != nil {
			return err
		}
		if err := a.add(ended); err != nil {
			return err
		}
	}
	return nil
}

func (c call) entries() (started, ended agent.Entry) {
	input, err := json.Marshal(c.input)
	if err != nil {
		panic(err) // They are texts.
	}
	tool, result := c.tool, c.result
	tool.ID, tool.Input = rand.Text(), string(input)
	result.CallID = tool.ID
	return agent.Entry{ID: rand.Text(), Kind: agent.EntryToolCall, ModelMessageID: rand.Text(), Tool: &tool},
		agent.Entry{ID: rand.Text(), Kind: agent.EntryToolResult, Result: &result}
}
