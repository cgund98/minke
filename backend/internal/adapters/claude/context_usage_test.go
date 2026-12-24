package claude

import (
	"strings"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/agent"
)

func TestContextUsage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// As version 2.1.357 answers, without the fields that nobody reads.
		answer := `{"maxTokens":200000,"totalTokens":41190,"categories":[
			{"id":"system_prompt","name":"System prompt","tokens":7149,"kind":"used"},
			{"id":"system_tools","name":"System tools","tokens":23776,"kind":"used"},
			{"id":"mcp_instructions","name":"MCP instructions","tokens":1440,"kind":"used"},
			{"id":"mcp_tools","name":"MCP tools","tokens":1000,"kind":"used"},
			{"id":"mcp_tools_deferred","name":"MCP tools (deferred)","tokens":196458,"kind":"deferred"},
			{"id":"memory_files","name":"Memory files","tokens":86,"kind":"used"},
			{"id":"skills","name":"Skills","tokens":2308,"kind":"used"},
			{"id":"custom_agents","name":"Custom agents","tokens":0,"kind":"used"},
			{"id":"messages","name":"Messages","tokens":5431,"kind":"used"},
			{"id":"autocompact_buffer","name":"Autocompact buffer","tokens":33000,"kind":"buffer"},
			{"id":"free_space","name":"Free space","tokens":125810,"kind":"free"}]}`
		var asked object
		a, events := start(t, answering(func(p *fakeProcess, got object) {
			asked = got["request"].(object)
			p.reply(got, strings.ReplaceAll(answer, "\n", "")) // One line.
		}))
		usage, err := a.ContextUsage(t.Context())
		require.NoError(t, err)
		assert.Equal(t, object{"subtype": "get_context_usage", "detail": "summary"}, asked)
		assert.Equal(t, agent.ContextUsage{Limit: 200_000, Parts: []agent.ContextUsagePart{
			{Name: "Messages", Tokens: 5431}, {Name: "Tools", Tokens: 26_216}, {Name: "System prompt", Tokens: 7149},
			{Name: "Memory files", Tokens: 86}, {Name: "Skills", Tokens: 2308},
		}}, usage)

		answer = `{}`
		_, err = a.ContextUsage(t.Context())
		require.Error(t, err, "no numbers are not an empty context")
		require.NoError(t, a.Stop(t.Context()))
		events()
	})
}
