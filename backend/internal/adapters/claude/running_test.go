package claude

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/adapters/agentprocess"
	"github.com/cgund98/minke/backend/internal/domain/agent"
)

// fakeProcess is a CLI made of pipes. answer handles each line that it gets.
type fakeProcess struct {
	args        []string
	env         []string
	stdin       *io.PipeWriter
	stdout      *io.PipeReader
	output      *io.PipeWriter
	done        chan struct{}
	once        sync.Once
	errorOutput string
	killed      bool // Before it had ended by itself.
}

func (p *fakeProcess) Stdin() io.WriteCloser { return p.stdin }
func (p *fakeProcess) Stdout() io.Reader     { return p.stdout }
func (p *fakeProcess) ErrorOutput() string   { return p.errorOutput }
func (p *fakeProcess) Done() <-chan struct{} { return p.done }

func (p *fakeProcess) exit() { p.end(false) }

func (p *fakeProcess) end(killed bool) {
	p.once.Do(func() {
		p.killed = killed
		close(p.done)
		_ = p.output.Close()
	})
}

func (p *fakeProcess) Kill(context.Context) error {
	p.end(true)
	return nil
}

func (p *fakeProcess) say(raw string) { _, _ = io.WriteString(p.output, raw+"\n") }

func (p *fakeProcess) reply(got object, response string) {
	p.say(fmt.Sprintf(`{"type":"control_response","response":{"subtype":"success","request_id":%q,"response":%s}}`, got["request_id"], response))
}

type fakeStarter struct {
	processes []*fakeProcess
	answer    func(p *fakeProcess, got object)
}

func (s *fakeStarter) StopLeftovers(context.Context, string) error { return nil }

func (s *fakeStarter) Start(_ context.Context, _, _ string, command agentprocess.Command) (agentprocess.Process, error) {
	input, stdin := io.Pipe()
	stdout, output := io.Pipe()
	p := &fakeProcess{args: command.Args, env: command.Env, stdin: stdin, stdout: stdout, output: output, done: make(chan struct{})}
	s.processes = append(s.processes, p)
	go func() {
		lines := bufio.NewScanner(input)
		for lines.Scan() {
			var got object
			if json.Unmarshal(lines.Bytes(), &got) == nil {
				s.answer(p, got)
			}
		}
		if s.answer != nil {
			s.answer(p, nil) // The input has ended.
		}
	}()
	return p, nil
}

func subtype(got object) any {
	request, _ := got["request"].(object)
	return request["subtype"]
}

// answering replies to initialize, exits when told to, and passes the rest on.
func answering(rest func(p *fakeProcess, got object)) *fakeStarter {
	return &fakeStarter{answer: func(p *fakeProcess, got object) {
		switch {
		case got == nil:
			p.exit()
		case subtype(got) == "initialize":
			p.reply(got, `{"models":[{"value":"opus","displayName":"Opus","supportedEffortLevels":["low"]}]}`)
		default:
			rest(p, got)
		}
	}}
}

func claudeWith(transcripts string) func(string) Installation {
	return func(string) Installation {
		return Installation{Command: []string{"claude"}, Transcripts: transcripts, Attachments: filepath.Join(transcripts, "attachments")}
	}
}

func start(t *testing.T, starter *fakeStarter) (*running, func() []agent.Event) {
	t.Helper()
	runtime := New(claudeWith(t.TempDir()), starter, slog.New(slog.DiscardHandler))
	started, err := runtime.Start(t.Context(), agent.StartOptions{SessionID: "s", RunID: "r"})
	require.NoError(t, err)
	a := started.(*running)
	return a, func() (events []agent.Event) {
		synctest.Wait()
		for {
			select {
			case event, ok := <-a.Events():
				if !ok {
					return events
				}
				events = append(events, event)
				synctest.Wait()
			default:
				return events
			}
		}
	}
}

func TestRunningTurn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var answered object
		starter := answering(func(p *fakeProcess, got object) {
			if got["type"] == "control_response" {
				answered = got["response"].(object)["response"].(object)
				return
			}
			for _, raw := range []string{
				`{"type":"command_lifecycle","state":"started"}`,
				`{"type":"user","uuid":"m1","isReplay":true,"message":{"content":"hello"}}`,
				`{"type":"stream_event","event":{"type":"message_start","message":{"id":"a"}}}`,
				`{"type":"stream_event","event":{"type":"content_block_start","content_block":{"type":"text"}}}`,
				`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"Hel"}}}`,
				`{"type":"stream_event","parent_tool_use_id":"sub","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"NO"}}}`,
				`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"lo"}}}`,
				`{"type":"assistant","uuid":"e1","message":{"id":"a","content":[{"type":"text","text":"Hello"}]}}`,
				`{"type":"system","subtype":"background_tasks_changed","tasks":[{}]}`,
				`{"type":"control_request","request_id":"q","request":{"subtype":"can_use_tool","tool_name":"AskUserQuestion","tool_use_id":"t","input":{"n":1,"questions":[{"question":"Tea?","options":[{"label":"Yes"}]}]}}}`,
				`{"type":"something_new"}`,
			} {
				p.say(raw)
			}
		})
		a, events := start(t, starter)
		assert.Contains(t, starter.processes[0].args, "--session-id")

		require.NoError(t, a.SendMessage(t.Context(), agent.Message{ID: "m1", Text: "hello"}))
		got := events()
		require.Len(t, got, 7)
		assert.True(t, got[0].TurnBegan)
		assert.Equal(t, "hello", got[1].Entry.Message.Text)
		assert.Equal(t, "Hel", got[2].Partial.Text)
		assert.Equal(t, &agent.PartialText{ModelMessageID: "a", Text: "Hello"}, got[3].Partial)
		assert.Equal(t, "e1", got[4].Entry.ID)
		assert.Equal(t, 1, *got[5].BackgroundTasks)
		assert.Equal(t, "Tea?", got[6].Request.Questions[0].Text)
		assert.Empty(t, got[6].Request.CallHash, "a question is asked each time")

		require.NoError(t, a.AnswerRequest(t.Context(), "q", agent.Answer{Decision: agent.DecisionAllowOnce, Answers: map[string]string{"Tea?": "Yes"}}))
		synctest.Wait()
		assert.Equal(t, "allow", answered["behavior"])
		assert.Equal(t, object{"Tea?": "Yes"}, answered["updatedInput"].(object)["answers"])
		assert.InDelta(t, 1, answered["updatedInput"].(object)["n"], 0)

		starter.processes[0].say(`{"type":"result","subtype":"success","terminal_reason":"completed"}`)
		assert.Equal(t, []agent.Event{{TurnEnded: &agent.TurnEnd{}}}, events())
		require.NoError(t, a.Stop(t.Context()))
		events()
		assert.False(t, starter.processes[0].killed, "it left when its input ended")
		assert.ErrorIs(t, a.InterruptTurn(t.Context()), errEnded)
	})
}

func TestRunningTurnEnds(t *testing.T) {
	reset := time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC).Unix()
	failed := `{"type":"assistant","uuid":"x","error":"rate_limit","message":{"content":"Limit reached"}}`
	tests := map[string]struct {
		lines []string
		want  agent.TurnEnd
	}{
		"interrupted": {
			[]string{`{"type":"result","subtype":"error_during_execution","is_error":true,"terminal_reason":"aborted_tools"}`},
			agent.TurnEnd{Interrupted: true},
		},
		"a failure that says success": {
			[]string{failed, `{"type":"result","subtype":"success","is_error":true,"terminal_reason":"api_error"}`},
			agent.TurnEnd{Problem: &agent.Problem{Kind: agent.ProblemBusy, Message: "Limit reached"}},
		},
		"a usage limit": {
			[]string{
				fmt.Sprintf(`{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","resetsAt":%d}}`, reset),
				failed, `{"type":"result","subtype":"success","is_error":true}`,
			},
			agent.TurnEnd{Problem: &agent.Problem{Kind: agent.ProblemUsageLimit, Message: "Limit reached", ResetsAt: time.Unix(reset, 0)}},
		},
		"only the result says why": {
			[]string{`{"type":"result","subtype":"error_max_turns","is_error":true,"result":"Too many turns"}`},
			agent.TurnEnd{Problem: &agent.Problem{Kind: agent.ProblemOther, Message: "Too many turns"}},
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				starter := answering(func(p *fakeProcess, _ object) {
					for _, raw := range test.lines {
						p.say(raw)
					}
				})
				a, events := start(t, starter)
				require.NoError(t, a.SendMessage(t.Context(), agent.Message{ID: "m", Text: "x"}))
				got := events()
				assert.Equal(t, &test.want, got[len(got)-1].TurnEnded)
				require.NoError(t, a.Stop(t.Context()))
				events()
			})
		})
	}
}

func TestStopEndsAnAgentThatHangs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		starter := &fakeStarter{answer: func(p *fakeProcess, got object) {
			switch {
			case subtype(got) == "initialize":
				p.reply(got, `{}`)
			case got["type"] == "user":
				p.say(`{"type":"command_lifecycle","state":"started"}`)
			}
		}}
		a, events := start(t, starter)
		require.NoError(t, a.SendMessage(t.Context(), agent.Message{ID: "m"}))
		events()
		began := time.Now()
		require.NoError(t, a.Stop(t.Context()))
		assert.LessOrEqual(t, time.Since(began), 2*time.Second)
		assert.True(t, starter.processes[0].killed)
		events()
		_, open := <-a.Events()
		assert.False(t, open)
	})
}

func TestSetModelAndEffort(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var requests []object
		starter := answering(func(p *fakeProcess, got object) {
			requests = append(requests, got["request"].(object))
			p.reply(got, `{}`)
		})
		a, events := start(t, starter)
		require.NoError(t, a.SetModelAndEffort(t.Context(), agent.ModelAndEffort{Model: "opus", Effort: "low"}))
		require.NoError(t, a.SetModelAndEffort(t.Context(), agent.ModelAndEffort{Effort: "low"}))
		assert.Equal(t, []object{
			{"subtype": "set_model", "model": "opus"},
			{"subtype": "apply_flag_settings", "settings": object{"effortLevel": "low"}},
			{"subtype": "set_model"},
		}, requests)
		require.NoError(t, a.Stop(t.Context()))
		events()
	})
}

func TestStartOfAConversation(t *testing.T) {
	begin := func(t *testing.T, id agent.ConversationID, starter *fakeStarter) (agent.RunningAgent, error) {
		t.Helper()
		w := newTranscript(t)
		w.turn(0)
		return New(claudeWith(w.projects), starter, slog.New(slog.DiscardHandler)).Start(t.Context(), agent.StartOptions{ConversationID: id})
	}
	ends := func(output string) func(p *fakeProcess, got object) {
		return func(p *fakeProcess, _ object) { p.errorOutput = output; p.exit() }
	}
	t.Run("goes on", func(t *testing.T) {
		starter := answering(nil)
		a, err := begin(t, testConversation, starter)
		require.NoError(t, err)
		assert.Equal(t, agent.ConversationID(testConversation), a.ConversationID())
		assert.Contains(t, strings.Join(starter.processes[0].args, " "), "--resume "+testConversation)
		require.NoError(t, a.Stop(t.Context()))
	})
	t.Run("without a transcript begins anew", func(t *testing.T) {
		starter := answering(nil)
		a, err := begin(t, "99999999-2222-3333-4444-555555555555", starter)
		require.NoError(t, err)
		assert.NotEqual(t, agent.ConversationID("99999999-2222-3333-4444-555555555555"), a.ConversationID())
		assert.NotContains(t, starter.processes[0].args, "--resume")
		require.NoError(t, a.Stop(t.Context()))
	})
	t.Run("that the CLI does not know begins anew", func(t *testing.T) {
		starter := answering(nil)
		initialize := starter.answer
		starter.answer = func(p *fakeProcess, got object) {
			if len(starter.processes) == 1 {
				ends("No conversation found with session ID: x")(p, got)
				return
			}
			initialize(p, got)
		}
		a, err := begin(t, testConversation, starter)
		require.NoError(t, err)
		assert.Len(t, starter.processes, 2)
		require.NoError(t, a.Stop(t.Context()))
	})
	t.Run("fails with what the CLI says", func(t *testing.T) {
		_, err := begin(t, "", &fakeStarter{answer: ends("Unknown option")})
		require.EqualError(t, err, "Unknown option")
	})
	t.Run("is given up when nobody waits", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		starter := &fakeStarter{answer: func(*fakeProcess, object) { cancel() }}
		_, err := New(claudeWith(t.TempDir()), starter, slog.New(slog.DiscardHandler)).Start(ctx, agent.StartOptions{})
		require.ErrorIs(t, err, context.Canceled)
		assert.True(t, starter.processes[0].killed)
	})
}

func TestClaudeIsToldThatItWorksInTheUsersOwnFolder(t *testing.T) {
	starter := answering(nil)
	runtime := New(func(string) Installation {
		return Installation{Command: []string{"claude"}, Transcripts: t.TempDir(), Attachments: t.TempDir()}
	}, starter, slog.New(slog.DiscardHandler))
	runtime.InProject(func(_ context.Context, sessionID string) (bool, error) { return sessionID == "s1", nil })
	for i, about := range []string{aboutTheProject, aboutMinke} {
		a, err := runtime.Start(t.Context(), agent.StartOptions{SessionID: []string{"s1", "s2"}[i]})
		require.NoError(t, err)
		args := starter.processes[i].args
		assert.Equal(t, about, args[slices.Index(args, "--append-system-prompt")+1])
		require.NoError(t, a.Stop(t.Context()))
	}
}

func TestOnlyAnIsolatedAgentUsesToolsWithoutAsking(t *testing.T) {
	for isolated, mode := range map[bool]string{false: "manual", true: "bypassPermissions"} {
		starter, attachments := answering(nil), filepath.Join(t.TempDir(), "s1", "attachments")
		installed := func(string) Installation {
			return Installation{Command: []string{"claude"}, Transcripts: t.TempDir(), Attachments: attachments, Isolated: isolated}
		}
		a, err := New(installed, starter, slog.New(slog.DiscardHandler)).Start(t.Context(), agent.StartOptions{})
		require.NoError(t, err)
		assert.Contains(t, strings.Join(starter.processes[0].args, " "), "--permission-prompt-tool stdio --permission-mode "+mode+" ")
		assert.Subset(t, starter.processes[0].args, []string{"--append-system-prompt", aboutMinke})
		// In a container nobody is asked, and the folder is mounted.
		if isolated {
			assert.NotContains(t, starter.processes[0].args, "--add-dir")
			assert.NotContains(t, starter.processes[0].args, "--settings")
		} else {
			// The user's or the project's own rules cannot skip the question.
			assert.Contains(t, strings.Join(starter.processes[0].args, " "),
				` --settings {"permissions":{"ask":["Bash","Monitor","PowerShell"]},"sandbox":{"autoAllowBashIfSandboxed":false}} `)
			assert.Contains(t, strings.Join(starter.processes[0].args, " "), " --add-dir "+attachments+" ")
			assert.DirExists(t, attachments)
		}
		require.NoError(t, a.Stop(t.Context()))
	}
}

func TestClaudeRunsNoBackgroundTasks(t *testing.T) {
	for _, isolated := range []bool{false, true} {
		starter := answering(nil)
		installed := func(string) Installation {
			return Installation{Command: []string{"claude"}, Transcripts: t.TempDir(), Attachments: t.TempDir(), Isolated: isolated}
		}
		a, err := New(installed, starter, slog.New(slog.DiscardHandler)).Start(t.Context(), agent.StartOptions{})
		require.NoError(t, err)
		assert.Contains(t, starter.processes[0].env, "CLAUDE_CODE_DISABLE_BACKGROUND_TASKS=1")
		require.NoError(t, a.Stop(t.Context()))
	}
}

type missingProgram struct{ fakeStarter }

func (*missingProgram) Start(context.Context, string, string, agentprocess.Command) (agentprocess.Process, error) {
	return nil, fmt.Errorf("start claude: %w", exec.ErrNotFound)
}

func TestStartWithoutTheCLI(t *testing.T) {
	runtime := New(claudeWith(t.TempDir()), &missingProgram{}, slog.New(slog.DiscardHandler))
	_, err := runtime.Start(t.Context(), agent.StartOptions{})
	require.ErrorIs(t, err, agent.ErrNotInstalled)
	assert.ErrorContains(t, err, `"claude"`)
}

func TestRetryNamesItsReason(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, events := start(t, answering(nil))
		events()
		a.handle([]byte(`{"type":"system","subtype":"api_retry","attempt":3,"max_retries":10,"retry_delay_ms":1000,"error":"overloaded"}`))
		got := events()
		require.Len(t, got, 1)
		assert.Equal(t, agent.Retry{Attempt: 3, MaxAttempts: 10, Kind: agent.ProblemBusy, At: time.Now().Add(time.Second)}, *got[0].Retry)
		require.NoError(t, a.Stop(t.Context()))
	})
}
