// Package assistant is the personal assistant the products share: a user
// asks about their data in plain language, and the assistant answers
// through the product's own read tools, builds personal dashboards and
// views, and changes the user's preferences. Writes are only proposed; the
// user applies them. See docs/design/assistant.md.
package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
)

// Caller is the signed-in user the assistant acts for. The product's tools
// see the same user, so the assistant can read and do only what they can.
type Caller struct {
	Login string
	Name  string
	Read  bool
	Write bool
	Admin bool
}

// Block is one piece of a turn: text, a tool call, a tool's result or a
// thinking block the model wrote. Blocks are stored as they were sent and
// replayed unchanged.
type Block struct {
	Type string `json:"type"` // text, tool_use, tool_result, thinking, redacted_thinking
	Text string `json:"text,omitempty"`
	// ID is the tool call's id (tool_use) or the call a result answers
	// (tool_result).
	ID    string          `json:"id,omitempty"`
	Name  string          `json:"name,omitempty"`
	Input json.RawMessage `json:"input,omitempty"`
	// IsError marks a tool result that failed.
	IsError bool `json:"is_error,omitempty"`
	// Signature (thinking) and Data (redacted_thinking) are the model's.
	Signature string `json:"signature,omitempty"`
	Data      string `json:"data,omitempty"`
}

// Turn is one message of a conversation: the user's or the assistant's.
// Tool results go back in a user turn.
type Turn struct {
	Role   string  `json:"role"` // user or assistant
	Blocks []Block `json:"blocks"`
}

// ToolSpec is a tool as the model sees it.
type ToolSpec struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
}

// ModelRequest is one call to the model.
type ModelRequest struct {
	System   string
	Tools    []ToolSpec
	Messages []Turn
}

// ModelReply is the model's turn and why it stopped (end_turn, tool_use,
// max_tokens, refusal, pause_turn).
type ModelReply struct {
	Blocks     []Block
	StopReason string
}

// Model is a language model. Turn streams the text as it is written to
// onText and returns the whole turn.
type Model interface {
	Turn(ctx context.Context, req ModelRequest, onText func(string)) (ModelReply, error)
}

// ErrNotConnected is returned when no model is configured (no API key).
var ErrNotConnected = errors.New("the assistant is not connected: ANTHROPIC_API_KEY is not set")

// FakeModel is a scripted model for tests and the loopback dev mode. Reply
// decides the next turn from the request; the text blocks it returns are
// streamed word by word.
type FakeModel struct {
	Reply func(req ModelRequest) ModelReply
	// Requests records every request, for tests.
	Requests []ModelRequest
	mu       sync.Mutex
}

// Turn implements Model.
func (f *FakeModel) Turn(ctx context.Context, req ModelRequest, onText func(string)) (ModelReply, error) {
	f.mu.Lock()
	f.Requests = append(f.Requests, req)
	r := f.Reply(req)
	f.mu.Unlock()
	for _, b := range r.Blocks {
		if b.Type != "text" || onText == nil {
			continue
		}
		word := ""
		for _, ch := range b.Text {
			word += string(ch)
			if ch == ' ' {
				onText(word)
				word = ""
			}
		}
		if word != "" {
			onText(word)
		}
		if err := ctx.Err(); err != nil {
			return ModelReply{}, err
		}
	}
	if r.StopReason == "" {
		r.StopReason = "end_turn"
		for _, b := range r.Blocks {
			if b.Type == "tool_use" {
				r.StopReason = "tool_use"
			}
		}
	}
	return r, nil
}

// LastUserText is the text of the last user turn that carries text, for a
// fake model's script.
func LastUserText(req ModelRequest) string {
	for i := len(req.Messages) - 1; i >= 0; i-- {
		m := req.Messages[i]
		if m.Role != "user" {
			continue
		}
		for _, b := range m.Blocks {
			if b.Type == "text" {
				return b.Text
			}
		}
	}
	return ""
}

// LastToolResults are the tool results of the last user turn, by tool call
// id, for a fake model's script.
func LastToolResults(req ModelRequest) []Block {
	if len(req.Messages) == 0 {
		return nil
	}
	m := req.Messages[len(req.Messages)-1]
	var out []Block
	for _, b := range m.Blocks {
		if b.Type == "tool_result" {
			out = append(out, b)
		}
	}
	return out
}
