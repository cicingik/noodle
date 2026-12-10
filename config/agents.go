package config

import "github.com/poteto/noodle/internal/stringx"

// Agent is one process-runtime provider.
type Agent struct {
	Name         string
	Binary       string
	RepairModel  string
	HistoryDir   string
	StdinClose   bool // write the prompt and close stdin
	PromptInline bool // append the preamble to the user prompt and leave the system prompt empty
}

// KnownAgents returns claude, then codex, then grok.
func KnownAgents() []Agent {
	return []Agent{
		{
			Name:         "claude",
			Binary:       "claude",
			RepairModel:  "claude-opus-4-6",
			HistoryDir:   "`.claude/`",
			StdinClose:   false,
			PromptInline: false,
		},
		{
			Name:         "codex",
			Binary:       "codex",
			RepairModel:  "gpt-5.4",
			HistoryDir:   "`.codex/`",
			StdinClose:   true,
			PromptInline: true,
		},
		{
			Name:         "grok",
			Binary:       "grok",
			RepairModel:  "",
			HistoryDir:   "`.grok/`",
			StdinClose:   true,
			PromptInline: false,
		},
	}
}

// LookupAgent reports the provider for name.
// name is trimmed and lowercased. Unknown names, including empty, return false.
func LookupAgent(name string) (Agent, bool) {
	name = stringx.Normalize(name)
	for _, agent := range KnownAgents() {
		if agent.Name == name {
			return agent, true
		}
	}
	return Agent{}, false
}
