package dispatcher

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/poteto/noodle/config"
)

func TestAgentArgvMatchesKnownAgents(t *testing.T) {
	known := make(map[string]struct{}, len(config.KnownAgents()))
	for _, agent := range config.KnownAgents() {
		known[agent.Name] = struct{}{}
		if _, ok := agentArgvFuncs[agent.Name]; !ok {
			t.Errorf("no argv func for %q", agent.Name)
		}
	}
	for name := range agentArgvFuncs {
		if _, ok := known[name]; !ok {
			t.Errorf("argv func %q is not a known agent", name)
		}
	}
}

func TestBuildCmdDefaultArgv(t *testing.T) {
	d := NewProcessDispatcher(ProcessDispatcherConfig{})
	cases := []struct {
		provider string
		want     []string
	}{
		{
			provider: "claude",
			want: []string{
				"claude",
				"--output-format", "stream-json",
				"--verbose",
				"--permission-mode", "bypassPermissions",
				"--input-format", "stream-json",
			},
		},
		{
			provider: "codex",
			want: []string{
				"codex",
				"exec",
				"--dangerously-bypass-approvals-and-sandbox",
				"--skip-git-repo-check",
				"--json",
			},
		},
		{
			provider: "grok",
			want: []string{
				"grok",
				"-p",
				"--output-format", "stream-json",
				"--no-memory",
				"--no-plan",
				"--permission-mode", "bypassPermissions",
				"--always-approve",
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.provider, func(t *testing.T) {
			cmd, err := d.buildCmd(DispatchRequest{Provider: tc.provider}, "")
			if err != nil {
				t.Fatalf("buildCmd: %v", err)
			}
			if !slices.Equal(cmd.Args, tc.want) {
				t.Fatalf("args = %#v, want %#v", cmd.Args, tc.want)
			}
		})
	}
}

func TestBuildCmdOptionalArgv(t *testing.T) {
	d := NewProcessDispatcher(ProcessDispatcherConfig{
		ProviderConfigs: ProviderConfigs{
			Claude: ProviderConfig{Args: []string{"--claude-extra"}},
			Codex:  ProviderConfig{Args: []string{"--codex-extra"}},
			Grok:   ProviderConfig{Args: []string{"--grok-extra"}},
		},
	})

	claude, err := d.buildCmd(DispatchRequest{
		Provider:       "claude",
		Model:          "m",
		MaxTurns:       4,
		BudgetCap:      1.25,
		ReasoningLevel: "high",
	}, "sys")
	if err != nil {
		t.Fatalf("claude buildCmd: %v", err)
	}
	wantClaude := []string{
		"claude",
		"--output-format", "stream-json",
		"--verbose",
		"--permission-mode", "bypassPermissions",
		"--max-turns", "4",
		"--max-budget-usd", "1.25",
		"--model", "m",
		"--effort", "high",
		"--append-system-prompt", "sys",
		"--input-format", "stream-json",
		"--claude-extra",
	}
	if !slices.Equal(claude.Args, wantClaude) {
		t.Fatalf("claude args = %#v, want %#v", claude.Args, wantClaude)
	}

	codex, err := d.buildCmd(DispatchRequest{
		Provider:       "codex",
		Model:          "m",
		MaxTurns:       4,
		BudgetCap:      9,
		ReasoningLevel: "high",
	}, "sys")
	if err != nil {
		t.Fatalf("codex buildCmd: %v", err)
	}
	wantCodex := []string{
		"codex",
		"exec",
		"--dangerously-bypass-approvals-and-sandbox",
		"--skip-git-repo-check",
		"--json",
		"--model", "m",
		"--codex-extra",
	}
	if !slices.Equal(codex.Args, wantCodex) {
		t.Fatalf("codex args = %#v, want %#v", codex.Args, wantCodex)
	}

	grok, err := d.buildCmd(DispatchRequest{
		Provider:       "grok",
		Model:          "m",
		MaxTurns:       4,
		BudgetCap:      9,
		ReasoningLevel: "high",
	}, "sys")
	if err != nil {
		t.Fatalf("grok buildCmd: %v", err)
	}
	wantGrok := []string{
		"grok",
		"-p",
		"--output-format", "stream-json",
		"--no-memory",
		"--no-plan",
		"--permission-mode", "bypassPermissions",
		"--always-approve",
		"--max-turns", "4",
		"--model", "m",
		"--effort", "high",
		"--rules", "sys",
		"--grok-extra",
	}
	if !slices.Equal(grok.Args, wantGrok) {
		t.Fatalf("grok args = %#v, want %#v", grok.Args, wantGrok)
	}
}

func TestResolveAgentBinary(t *testing.T) {
	dir := t.TempDir()
	claudePath := filepath.Join(dir, "claude")
	if err := os.WriteFile(claudePath, []byte("x"), 0o644); err != nil {
		t.Fatalf("write claude: %v", err)
	}
	d := NewProcessDispatcher(ProcessDispatcherConfig{
		ProviderConfigs: ProviderConfigs{
			Claude: ProviderConfig{Path: dir},
			Codex:  ProviderConfig{Path: filepath.Join(dir, "missing")},
		},
	})
	if got := d.resolveAgentBinary("claude"); got != claudePath {
		t.Fatalf("claude = %q, want %q", got, claudePath)
	}
	if got := d.resolveAgentBinary("codex"); got != "codex" {
		t.Fatalf("codex = %q, want codex", got)
	}
	if got := d.resolveAgentBinary("grok"); got != "grok" {
		t.Fatalf("grok = %q, want grok", got)
	}
	if got := d.resolveAgentBinary("nope"); got != claudePath {
		t.Fatalf("nope = %q, want %q", got, claudePath)
	}
}

func TestComposePrompts(t *testing.T) {
	const request = "do the thing"
	const preamble = "pre"
	const skill = "skill"

	system, user := composePrompts("claude", request, preamble, skill)
	if system != "pre\n\nskill" || user != request {
		t.Fatalf("claude system=%q user=%q", system, user)
	}

	system, user = composePrompts("codex", request, preamble, skill)
	if system != "" || user != request+"\n\n---\n\n"+preamble {
		t.Fatalf("codex system=%q user=%q", system, user)
	}

	system, user = composePrompts("codex", request, "  ", skill)
	if system != "" || user != request {
		t.Fatalf("codex blank preamble system=%q user=%q", system, user)
	}

	system, user = composePrompts("grok", request, preamble, skill)
	if system != "pre\n\nskill" || user != request {
		t.Fatalf("grok system=%q user=%q", system, user)
	}
}

func TestProviderConfigsFor(t *testing.T) {
	cfgs := ProviderConfigs{
		Claude: ProviderConfig{Path: "c", Args: []string{"--c"}},
		Codex:  ProviderConfig{Path: "x", Args: []string{"--x"}},
		Grok:   ProviderConfig{Path: "g", Args: []string{"--g"}},
	}
	if got := cfgs.For("claude"); got.Path != "c" || !slices.Equal(got.Args, []string{"--c"}) {
		t.Fatalf("claude = %+v", got)
	}
	if got := cfgs.For("CODEX"); got.Path != "x" || !slices.Equal(got.Args, []string{"--x"}) {
		t.Fatalf("codex = %+v", got)
	}
	if got := cfgs.For("grok"); got.Path != "g" || !slices.Equal(got.Args, []string{"--g"}) {
		t.Fatalf("grok = %+v", got)
	}
	if got := cfgs.For("nope"); got.Path != "" || got.Args != nil {
		t.Fatalf("nope = %+v", got)
	}
}
