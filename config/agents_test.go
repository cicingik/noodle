package config

import "testing"

func TestKnownAgents(t *testing.T) {
	agents := KnownAgents()
	if len(agents) != 3 {
		t.Fatalf("len(KnownAgents()) = %d, want 3", len(agents))
	}

	claude := agents[0]
	if claude.Name != "claude" || claude.Binary != "claude" || claude.RepairModel != "claude-opus-4-6" || claude.HistoryDir != "`.claude/`" || claude.StdinClose || claude.PromptInline {
		t.Fatalf("claude = %+v", claude)
	}

	codex := agents[1]
	if codex.Name != "codex" || codex.Binary != "codex" || codex.RepairModel != "gpt-5.4" || codex.HistoryDir != "`.codex/`" || !codex.StdinClose || !codex.PromptInline {
		t.Fatalf("codex = %+v", codex)
	}

	grok := agents[2]
	if grok.Name != "grok" || grok.Binary != "grok" || grok.RepairModel != "" || grok.HistoryDir != "`.grok/`" || !grok.StdinClose || grok.PromptInline {
		t.Fatalf("grok = %+v", grok)
	}
}

func TestLookupAgent(t *testing.T) {
	cases := []struct {
		in   string
		name string
	}{
		{in: "claude", name: "claude"},
		{in: "Claude", name: "claude"},
		{in: " codex ", name: "codex"},
		{in: " grok ", name: "grok"},
	}
	for _, tc := range cases {
		agent, ok := LookupAgent(tc.in)
		if !ok {
			t.Fatalf("LookupAgent(%q) ok = false", tc.in)
		}
		if agent.Name != tc.name {
			t.Fatalf("LookupAgent(%q).Name = %q, want %q", tc.in, agent.Name, tc.name)
		}
	}

	for _, name := range []string{"nope", "", "  "} {
		if _, ok := LookupAgent(name); ok {
			t.Fatalf("LookupAgent(%q) ok = true", name)
		}
	}
}
