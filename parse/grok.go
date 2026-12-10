package parse

import (
	"encoding/json"
	"strings"

	"github.com/poteto/noodle/internal/stringx"
)

// GrokAdapter parses grok CLI stream-json lines.
type GrokAdapter struct{}

type grokLine struct {
	Type     string          `json:"type"`
	Subtype  string          `json:"subtype"`
	IsError  bool            `json:"is_error"`
	Usage    grokUsage       `json:"usage"`
	Message  json.RawMessage `json:"message"`
	ToolCall grokToolCall    `json:"tool_call"`
}

type grokToolCall struct {
	Function struct {
		Name string `json:"name"`
	} `json:"function"`
}

type grokUsage struct {
	InputTokens  int `json:"inputTokens"`
	OutputTokens int `json:"outputTokens"`
}

func (GrokAdapter) Parse(line []byte) ([]CanonicalEvent, error) {
	var payload grokLine
	if err := json.Unmarshal(line, &payload); err != nil {
		return nil, err
	}

	switch payload.Type {
	case "system":
		if stringx.Normalize(payload.Subtype) != "init" {
			return nil, nil
		}
		return []CanonicalEvent{{
			Type:    EventInit,
			Message: "session started",
		}}, nil
	case "assistant":
		return grokAssistantEvents(payload.Message)
	case "tool_call":
		if stringx.Normalize(payload.Subtype) != "started" {
			return nil, nil
		}
		name := strings.TrimSpace(payload.ToolCall.Function.Name)
		if name == "" {
			return nil, nil
		}
		return []CanonicalEvent{{
			Type:    EventAction,
			Message: "tool:" + name,
		}}, nil
	case "result":
		event := CanonicalEvent{
			Type:      EventResult,
			Message:   "turn complete",
			TokensIn:  payload.Usage.InputTokens,
			TokensOut: payload.Usage.OutputTokens,
		}
		if payload.IsError || stringx.Normalize(payload.Subtype) == "error" {
			event.Type = EventError
			event.Message = "turn failed"
		}
		return []CanonicalEvent{event}, nil
	default:
		return nil, nil
	}
}

func grokAssistantEvents(raw json.RawMessage) ([]CanonicalEvent, error) {
	if strings.TrimSpace(string(raw)) == "" || string(raw) == "null" {
		return nil, nil
	}
	var message struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(raw, &message); err != nil {
		return nil, err
	}
	events := make([]CanonicalEvent, 0, len(message.Content))
	for _, content := range message.Content {
		if content.Type != "text" {
			continue
		}
		text := strings.TrimSpace(content.Text)
		if text == "" {
			continue
		}
		events = append(events, CanonicalEvent{
			Type:    EventAction,
			Message: "text:" + text,
		})
	}
	return events, nil
}
