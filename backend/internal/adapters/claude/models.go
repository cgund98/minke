package claude

import "github.com/cgund98/minke/backend/internal/domain/agent"

// Models returns the models that people can choose, and how much effort each can make.
//
// They are written down here, so that there is a choice before Claude Code has ever run.
// The IDs name one version each. An alias such as "opus" would mean another model in a
// sandbox with an older Claude Code, and the name shown would be wrong.
//
// Older ones are listed as long as Anthropic calls them active:
// https://platform.claude.com/docs/en/about-claude/model-deprecations.
func (r *Runtime) Models() []agent.Model {
	efforts := []string{"low", "medium", "high", "xhigh", "max"}
	withoutExtraHigh := []string{"low", "medium", "high", "max"}
	return []agent.Model{
		// Without a model of its own, a session has what Claude Code itself is set to.
		{ID: "", Name: "Default model", Efforts: efforts},
		{ID: "claude-opus-5-6", Name: "Opus 5.6", Description: "For complex work and everyday tasks", Efforts: efforts},
		{ID: "claude-fable-5-2", Name: "Fable 5.2", Description: "For your toughest challenges", Efforts: efforts},
		{ID: "claude-sonnet-5-6", Name: "Sonnet 5.6", Description: "Most efficient for simpler tasks", Efforts: efforts},
		{ID: "claude-haiku-5-5", Name: "Haiku 5.5", Description: "Fastest for quick answers", Efforts: efforts},
		{ID: "claude-opus-5-5", Name: "Opus 5.5", Efforts: efforts, Older: true},
		{ID: "claude-opus-5", Name: "Opus 5", Efforts: efforts, Older: true},
		{ID: "claude-opus-4-8", Name: "Opus 4.8", Efforts: efforts, Older: true},
		{ID: "claude-opus-4-7", Name: "Opus 4.7", Efforts: efforts, Older: true},
		{ID: "claude-opus-4-6", Name: "Opus 4.6", Efforts: withoutExtraHigh, Older: true},
		{ID: "claude-fable-5-1", Name: "Fable 5.1", Efforts: efforts, Older: true},
		{ID: "claude-fable-5", Name: "Fable 5", Efforts: efforts, Older: true},
		{ID: "claude-sonnet-5-5", Name: "Sonnet 5.5", Efforts: efforts, Older: true},
		{ID: "claude-sonnet-5", Name: "Sonnet 5", Efforts: efforts, Older: true},
		{ID: "claude-sonnet-4-6", Name: "Sonnet 4.6", Efforts: withoutExtraHigh, Older: true},
		{ID: "claude-haiku-4-5-20251001", Name: "Haiku 4.5", Older: true}, // Knows no effort.
	}
}
