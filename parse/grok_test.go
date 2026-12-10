package parse

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestGrokAdapterFixture(t *testing.T) {
	adapter, ok := NewRegistry().AdapterForProvider("grok")
	if !ok {
		t.Fatal("grok adapter not registered")
	}

	lines := []string{
		`{"type":"system","subtype":"init","session_id":"4710f86a-ad36-4372-aa6e-5133964c3402","model":"grok-4.7","permissionMode":"default"}`,
		`{"type":"user","message":{"role":"user","content":[{"type":"text","text":"Reply with the single word pong."}]}}`,
		`{"type":"thinking","subtype":"delta","text":"The"}`,
		`{"type":"thinking","subtype":"completed"}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"pong"}]}}`,
		`{"type":"result","subtype":"success","is_error":false,"result":"pong","usage":{"inputTokens":19436,"outputTokens":31,"reasoningTokens":30}}`,
	}

	start := time.Now()
	events := make([]CanonicalEvent, 0)
	for _, line := range lines {
		got, err := adapter.Parse([]byte(line))
		if err != nil {
			t.Fatalf("parse %s: %v", line, err)
		}
		events = append(events, got...)
	}
	if elapsed := time.Since(start); elapsed >= 50*time.Millisecond {
		t.Fatalf("parse took %s, want < 50ms", elapsed)
	}

	if len(events) != 3 {
		t.Fatalf("events = %#v, want init, action, result", events)
	}
	if events[0].Type != EventInit || events[0].Message != "session started" {
		t.Fatalf("init = %+v", events[0])
	}
	if events[1].Type != EventAction || events[1].Message != "text:pong" {
		t.Fatalf("action = %+v", events[1])
	}
	if events[2].Type != EventResult || events[2].TokensIn != 19436 || events[2].TokensOut != 31 {
		t.Fatalf("result = %+v", events[2])
	}
	if events[2].TokensIn == 0 || events[2].TokensOut == 0 {
		t.Fatalf("result tokens are zero: %+v", events[2])
	}
}

func TestGrokPongFixtureUnder50ms(t *testing.T) {
	data, err := os.ReadFile("testdata/grok-pong/state-01/input.ndjson")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	adapter := GrokAdapter{}
	start := time.Now()
	var toolWrites int
	var tokensIn, tokensOut int
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		events, err := adapter.Parse([]byte(line))
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		for _, event := range events {
			if event.Type == EventAction && event.Message == "tool:write" {
				toolWrites++
			}
			if event.Type == EventResult {
				tokensIn = event.TokensIn
				tokensOut = event.TokensOut
			}
		}
	}
	if elapsed := time.Since(start); elapsed >= 50*time.Millisecond {
		t.Fatalf("parse took %s, want < 50ms", elapsed)
	}
	if toolWrites != 1 {
		t.Fatalf("tool:write count = %d", toolWrites)
	}
	if tokensIn == 0 || tokensOut == 0 {
		t.Fatalf("result tokens in=%d out=%d", tokensIn, tokensOut)
	}
}

func TestGrokAdapterToolCallStarted(t *testing.T) {
	adapter := GrokAdapter{}
	line := `{"type":"tool_call","subtype":"started","tool_call":{"function":{"name":"write","arguments":"{\"file_path\":\"/tmp/grok-pong-cook/pong.txt\",\"content\":\"pong\\n\"}"}}}`
	events, err := adapter.Parse([]byte(line))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(events) != 1 || events[0].Type != EventAction || events[0].Message != "tool:write" {
		t.Fatalf("events = %#v", events)
	}
}

func TestGrokAdapterToolCallEmitsNothing(t *testing.T) {
	adapter, ok := NewRegistry().AdapterForProvider("grok")
	if !ok {
		t.Fatal("grok adapter not registered")
	}
	for _, line := range []string{
		`{"type":"tool_call","name":"write"}`,
		`{"type":"tool_call","subtype":"completed","tool_call":{"function":{"name":"write","arguments":"{}"}}}`,
		`{"type":"tool_call","subtype":"started","tool_call":{"function":{}}}`,
		`{"type":"retry"}`,
	} {
		events, err := adapter.Parse([]byte(line))
		if err != nil {
			t.Fatalf("parse %s: %v", line, err)
		}
		if len(events) != 0 {
			t.Fatalf("parse %s events = %#v", line, events)
		}
	}
}

func TestGrokAdapterEmptyTextEmitsNothing(t *testing.T) {
	adapter := GrokAdapter{}
	events, err := adapter.Parse([]byte(`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"  "}]}}`))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(events) != 0 {
		t.Fatalf("events = %#v", events)
	}
}

func TestGrokAdapterResultError(t *testing.T) {
	adapter := GrokAdapter{}
	lines := []string{
		`{"type":"result","subtype":"success","is_error":true,"result":"nope"}`,
		`{"type":"result","subtype":"error","is_error":false,"result":"nope"}`,
	}
	for _, line := range lines {
		events, err := adapter.Parse([]byte(line))
		if err != nil {
			t.Fatalf("parse %s: %v", line, err)
		}
		if len(events) != 1 || events[0].Type != EventError {
			t.Fatalf("parse %s events = %#v", line, events)
		}
	}
}
