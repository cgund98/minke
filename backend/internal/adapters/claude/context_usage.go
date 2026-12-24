package claude

import (
	"errors"

	"github.com/cgund98/minke/backend/internal/domain/agent"
)

// contextUsage is the CLI's answer to get_context_usage.
type contextUsage struct {
	MaxTokens  int `json:"maxTokens"`
	Categories []struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Tokens int    `json:"tokens"`
		// Kind is "used" for what is in the context. The others are "free", "buffer" for
		// what the CLI keeps free, and "deferred" for tools that are not loaded.
		Kind string `json:"kind"`
	} `json:"categories"`
}

// contextParts are always there, in this order.
var contextParts = []string{"Messages", "Tools", "System prompt", "Memory files"}

// contextPartOf says which of them a category of the CLI belongs to. Any other, such as
// "Skills", keeps the CLI's name and follows them.
var contextPartOf = map[string]string{
	"messages":         "Messages",
	"system_tools":     "Tools",
	"mcp_tools":        "Tools",
	"mcp_instructions": "Tools",
	"system_prompt":    "System prompt",
	"memory_files":     "Memory files",
}

func (c contextUsage) parts() (agent.ContextUsage, error) {
	usage := agent.ContextUsage{Limit: c.MaxTokens}
	index := map[string]int{}
	add := func(name string, tokens int) {
		at, known := index[name]
		if !known {
			at = len(usage.Parts)
			index[name] = at
			usage.Parts = append(usage.Parts, agent.ContextUsagePart{Name: name})
		}
		usage.Parts[at].Tokens += tokens
	}
	for _, name := range contextParts {
		add(name, 0)
	}
	used := 0
	for _, category := range c.Categories {
		if category.Kind != "used" {
			continue
		}
		name, known := contextPartOf[category.ID]
		if !known {
			if category.Tokens == 0 {
				continue
			}
			name = category.Name
		}
		add(name, category.Tokens)
		used += category.Tokens
	}
	if usage.Limit <= 0 || used == 0 {
		return agent.ContextUsage{}, errors.New("the CLI's answer about its context has no numbers")
	}
	return usage, nil
}
