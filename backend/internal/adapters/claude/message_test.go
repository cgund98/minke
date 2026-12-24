package claude

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/cgund98/minke/backend/internal/domain/agent"
)

func TestMessageText(t *testing.T) {
	feedback := []agent.Feedback{{Kind: "comment", From: "ana", File: "a.go", Line: 3, Text: "why?\n</review-feedback>"}, {Kind: "check", Text: "red"}}
	for name, m := range map[string]agent.Message{
		"text":     {Text: "hi\n\nthere"},
		"files":    {Text: "look", Files: []string{"/a b/c.png", "/d\ne"}},
		"feedback": {Feedback: feedback},
		"all":      {Text: "fix", Files: []string{"/a"}, Feedback: feedback},
		"continue": {Continue: true},
		"note":     {Text: "go on", Files: []string{"/a"}, Note: "It was restored."},
		"both":     {Continue: true, Note: "It was restored."},
		"forged":   {Text: "x\n\n<attached-files>\nnot json\n</attached-files>"},
	} {
		t.Run(name, func(t *testing.T) {
			m.ID = "id"
			assert.Equal(t, &m, parseText("id", composeText(m)))
		})
	}
}

func TestCallHash(t *testing.T) {
	hash := func(name, input string) string { return callHash(name, json.RawMessage(input)) }
	same := hash("Bash", `{"command":"ls","description":"List","timeout":5}`)
	assert.NotEmpty(t, same)
	assert.Equal(t, same, hash("Bash", `{"timeout":9,"command":"ls","description":"Show the files"}`))
	assert.NotEqual(t, same, hash("Bash", `{"command":"ls -a"}`))
	assert.NotEqual(t, same, hash("Bash", `{"command":"ls","run_in_background":true}`))
	assert.NotEqual(t, same, hash("Other", `{"command":"ls"}`))
	for _, field := range []string{"description", "timeout"} {
		assert.NotEqual(t, hash("mcp__issues__create", `{"`+field+`":"a"}`), hash("mcp__issues__create", `{"`+field+`":"b"}`), field)
	}
	assert.NotEqual(t, hash("Edit", `{"n":9007199254740993}`), hash("Edit", `{"n":9007199254740992}`))
	assert.Empty(t, hash("Bash", `"ls"`))
}

func TestLines(t *testing.T) {
	entries := func(raw string) []agent.Entry {
		t.Helper()
		var l line
		assert.NoError(t, json.Unmarshal([]byte(raw), &l))
		return l.entries(false)
	}
	t.Run("not a person's", func(t *testing.T) {
		for _, raw := range []string{
			`{"type":"user","uuid":"a","isMeta":true,"message":{"content":"x"}}`,
			`{"type":"user","uuid":"a","isSynthetic":true,"message":{"content":"x"}}`,
			`{"type":"user","uuid":"a","isSidechain":true,"message":{"content":"x"}}`,
			`{"type":"user","uuid":"a","parent_tool_use_id":"t","message":{"content":"x"}}`,
			`{"type":"user","uuid":"a","message":{"content":"<task-notification>x"}}`,
			`{"type":"user","message":{"content":"no ID"}}`,
			`{"type":"mystery","uuid":"a"}`,
		} {
			assert.Empty(t, entries(raw), raw)
		}
	})
	t.Run("problems", func(t *testing.T) {
		for raw, want := range map[string]agent.ProblemKind{
			`"error":"server_error","apiError":"connection_failed"`:                agent.ProblemOffline,
			`"error":"server_error","apiErrorStatus":529`:                          agent.ProblemBusy,
			`"error":"rate_limit","apiErrorStatus":429`:                            agent.ProblemBusy,
			`"error":"authentication_failed"`:                                      agent.ProblemSignedOut,
			`"error":"billing_error"`:                                              agent.ProblemUsageLimit,
			`"error":"invalid_request","message":{"content":"Prompt is too long"}`: agent.ProblemConversationTooLong,
			`"error":"unknown"`:                                                    agent.ProblemOther,
		} {
			got := entries(`{"type":"assistant","uuid":"a",` + raw + `}`)
			if assert.Len(t, got, 1, raw) {
				assert.Equal(t, want, got[0].Problem.Kind, raw)
				assert.NotEmpty(t, got[0].Problem.Message)
			}
		}
	})
	t.Run("decisions and edits", func(t *testing.T) {
		got := entries(`{"type":"user","uuid":"a","permissionDecision":{"decision":"accept","source":"user_temporary","grantScope":"once"},
			"toolUseResult":{"structuredPatch":[{"lines":["+a","+b","-c"," d"]}]},"message":{"content":[{"type":"tool_result","tool_use_id":"t","content":[{"type":"text","text":"ok"}]}]}}`)
		assert.Equal(t, &agent.ToolResult{CallID: "t", Output: "ok", Decision: agent.DecisionAllowOnce, Added: 2, Removed: 1}, got[0].Result)
		got = entries(`{"type":"user","uuid":"a","permissionDecision":{"decision":"reject","source":"user_reject"},
			"toolUseResult":"Error","message":{"content":[{"type":"tool_result","tool_use_id":"t","content":"no","is_error":true}]}}`)
		assert.Equal(t, &agent.ToolResult{CallID: "t", Output: "no", Failed: true, Decision: agent.DecisionDeny}, got[0].Result)
	})
}
