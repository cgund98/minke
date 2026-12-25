package api

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

// fakeClaudeVariable makes the test binary act as Claude's CLI.
const fakeClaudeVariable = "FAKE_CLAUDE"

// fakeClaude speaks as much of the CLI's protocol as the tests need, and writes a
// transcript as the CLI does. The first word of a message says what to do:
//
//	say …  answers with the rest
//	ask    asks for approval to run a command, unless it need not, then says "Done"
//	delegate  has a subagent run a command, then says "Done"
//	sh …   runs the rest in a shell, and answers with the output
//	hang   starts a program and works until it is interrupted
//	deaf   the same, but it does not answer an interruption
//	crash  ends in the middle of its turn
type fakeClaude struct {
	run        string // Not the PID, which containers use again.
	transcript string
	parent     string
	count      int
	asked      string // The call that waits for an approval.
	deaf       bool
}

type fields = map[string]any

// answerOnce is the CLI with one question on its input: the changes to describe.
// It copies the headings of a template in its instructions.
func answerOnce() {
	question, err := io.ReadAll(os.Stdin)
	if err != nil {
		panic(err)
	}
	result, refused := "", strings.Contains(string(question), "+signed out")
	_, file, hangs := strings.Cut(string(question), "+hang ")
	switch {
	case refused:
		result = "Not logged in"
	case hangs:
		file, _, _ = strings.Cut(file, "\n")
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			panic(err)
		}
		time.Sleep(time.Hour)
	default:
		for line := range strings.Lines(string(question)) {
			if strings.HasPrefix(line, "+") {
				result += "Add " + line[1:]
			}
		}
		result += "\nBecause it was missing.\n"
		for line := range strings.Lines(os.Args[slices.Index(os.Args, "--system-prompt")+1]) {
			if strings.HasPrefix(line, "## ") {
				result += line
			}
		}
	}
	line, err := json.Marshal(fields{"type": "result", "result": result, "is_error": refused})
	if err != nil {
		panic(err)
	}
	fmt.Println(string(line))
	if refused {
		os.Exit(1)
	}
}

func runFakeClaude() {
	if slices.Contains(os.Args, "--version") {
		fmt.Println("1.0.0 (Fake Claude)")
		return
	}
	if slices.Contains(os.Args, "--no-session-persistence") {
		answerOnce()
		return
	}
	id := os.Args[len(os.Args)-1]
	folder := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", "-some-folder")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		panic(err)
	}
	c := &fakeClaude{run: uuid.NewString(), transcript: filepath.Join(folder, id+".jsonl")}
	c.parent = lastEntry(c.transcript)
	lines := bufio.NewScanner(os.Stdin)
	lines.Buffer(nil, 8<<20)
	for lines.Scan() {
		var line struct {
			Type      string
			UUID      string
			RequestID string `json:"request_id"`
			Message   struct{ Content string }
			Request   struct{ Subtype string }
			Response  struct{ Response struct{ Behavior string } }
		}
		if err := json.Unmarshal(lines.Bytes(), &line); err != nil {
			panic(err)
		}
		switch line.Type {
		case "control_request":
			if c.deaf {
				continue
			}
			response := fields{}
			if line.Request.Subtype == "get_context_usage" {
				response = fields{"maxTokens": 200_000, "categories": []fields{
					{"id": "system_prompt", "name": "System prompt", "tokens": 4_000, "kind": "used"},
					{"id": "system_tools_deferred", "name": "System tools (deferred)", "tokens": 25_000, "kind": "deferred"},
					{"id": "messages", "name": "Messages", "tokens": 94_000, "kind": "used"},
					{"id": "free_space", "name": "Free space", "tokens": 102_000, "kind": "free"},
				}}
			}
			c.say(fields{"type": "control_response", "response": fields{
				"subtype": "success", "request_id": line.RequestID,
				"response": response,
			}})
			if line.Request.Subtype == "interrupt" {
				c.settle("user", fields{"content": "[Request interrupted by user]"})
				c.end("aborted_streaming")
			}
		case "control_response":
			output := "ran"
			if line.Response.Response.Behavior != "allow" {
				output = "denied"
			}
			c.settle("user", fields{"content": []fields{{"type": "tool_result", "tool_use_id": c.asked, "content": output}}})
			c.text("Done")
			c.end("completed")
		case "user":
			c.message(line.UUID, line.Message.Content)
		}
	}
}

// lastEntry returns the ID of the transcript's newest entry, which a resumed
// conversation continues. Without a transcript it is empty.
func lastEntry(transcript string) string {
	raw, err := os.ReadFile(transcript)
	if errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	if err != nil {
		panic(err)
	}
	lines := bytes.Split(bytes.TrimSpace(raw), []byte("\n"))
	var entry struct{ UUID string }
	if err := json.Unmarshal(lines[len(lines)-1], &entry); err != nil {
		panic(err)
	}
	return entry.UUID
}

func (c *fakeClaude) message(id, text string) {
	c.say(fields{"type": "command_lifecycle", "state": "started"})
	c.write("user", id, fields{"content": text})
	word, rest, _ := strings.Cut(text, " ")
	switch word {
	case "ask":
		c.asked = "tool-" + id
		c.settle("assistant", fields{"id": "ask-" + id, "stop_reason": "tool_use", "content": []fields{{
			"type": "tool_use", "id": c.asked, "name": "Bash", "input": fields{"command": "make"},
		}}})
		if slices.Contains(os.Args, "bypassPermissions") {
			c.settle("user", fields{"content": []fields{{"type": "tool_result", "tool_use_id": c.asked, "content": "ran"}}})
			c.text("Done")
			c.end("completed")
			return
		}
		c.say(fields{"type": "control_request", "request_id": "request-" + id, "request": fields{
			"subtype": "can_use_tool", "tool_name": "Bash", "tool_use_id": c.asked, "input": fields{"command": "make"},
		}})
	case "delegate":
		c.settle("assistant", fields{"id": "delegate-" + id, "stop_reason": "tool_use", "content": []fields{{
			"type": "tool_use", "id": "agent-call", "name": "Agent", "input": fields{"description": "Look", "prompt": "Look around"},
		}}})
		c.subagent("agent-call")
		c.settle("user", fields{"content": []fields{{"type": "tool_result", "tool_use_id": "agent-call", "content": "Nothing"}}})
		c.text("Done")
		c.end("completed")
	case "sh":
		output, err := exec.Command("/bin/sh", "-c", rest).CombinedOutput()
		if err != nil {
			output = append(output, err.Error()...)
		}
		c.text(strings.TrimSpace(string(output)))
		c.end("completed")
	case "hang", "deaf":
		c.deaf = word == "deaf"
		child := exec.Command("sleep", "300")
		if err := child.Start(); err != nil {
			panic(err)
		}
		pids := fmt.Sprintf("%d %d", os.Getpid(), child.Process.Pid)
		if err := os.WriteFile(rest, []byte(pids), 0o600); err != nil {
			panic(err)
		}
	case "crash":
		fmt.Fprintln(os.Stderr, "Error: EIO: i/o error, read")
		os.Exit(1)
	default:
		c.text(rest)
		c.end("completed")
	}
}

// subagent writes what a subagent has done: it ran one command.
func (c *fakeClaude) subagent(startedBy string) {
	folder := filepath.Join(strings.TrimSuffix(c.transcript, ".jsonl"), "subagents")
	lines := []fields{
		{"type": "assistant", "uuid": "inner-1", "isSidechain": true, "message": fields{"id": "inner", "content": []fields{{
			"type": "tool_use", "id": "inner-call", "name": "Bash", "input": fields{"command": "ls"},
		}}}},
		{"type": "user", "uuid": "inner-2", "isSidechain": true, "message": fields{"content": []fields{{
			"type": "tool_result", "tool_use_id": "inner-call", "content": strings.Repeat("x", 5000) + "needle",
		}}}},
		{"type": "assistant", "uuid": "inner-3", "isSidechain": true, "message": fields{"id": "inner-answer", "content": []fields{{
			"type": "text", "text": "Only a needle",
		}}}},
	}
	var transcript bytes.Buffer
	for _, line := range lines {
		if err := json.NewEncoder(&transcript).Encode(line); err != nil {
			panic(err)
		}
	}
	note, err := json.Marshal(fields{"toolUseId": startedBy})
	err = errors.Join(
		err, os.MkdirAll(folder, 0o700),
		os.WriteFile(filepath.Join(folder, "agent-1.meta.json"), note, 0o600),
		os.WriteFile(filepath.Join(folder, "agent-1.jsonl"), transcript.Bytes(), 0o600),
	)
	if err != nil {
		panic(err)
	}
}

func (c *fakeClaude) text(text string) {
	id := fmt.Sprintf("answer-%s-%d", c.run, c.count)
	c.say(fields{"type": "stream_event", "event": fields{"type": "message_start", "message": fields{"id": id}}})
	c.settle("assistant", fields{"id": id, "stop_reason": "end_turn", "content": []fields{{"type": "text", "text": text}}})
}

func (c *fakeClaude) end(reason string) {
	c.say(fields{"type": "result", "subtype": "success", "terminal_reason": reason})
}

func (c *fakeClaude) settle(kind string, message fields) {
	c.count++
	c.write(kind, fmt.Sprintf("entry-%s-%d", c.run, c.count), message)
}

// write puts an entry into the stream and the transcript.
func (c *fakeClaude) write(kind, id string, message fields) {
	entry := fields{"type": kind, "uuid": id, "message": message, "timestamp": time.Now().UTC(), "parentUuid": c.parent}
	c.parent = id
	c.say(entry)
	raw, err := json.Marshal(entry)
	if err != nil {
		panic(err)
	}
	file, err := os.OpenFile(c.transcript, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		panic(err)
	}
	if _, err := file.Write(append(raw, '\n')); err != nil {
		panic(err)
	}
	if err := file.Close(); err != nil {
		panic(err)
	}
}

func (c *fakeClaude) say(line fields) {
	if err := json.NewEncoder(os.Stdout).Encode(line); err != nil {
		os.Exit(1)
	}
}
