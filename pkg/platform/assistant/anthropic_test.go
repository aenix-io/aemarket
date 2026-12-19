package assistant

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestClaudeRequestShape(t *testing.T) {
	c := NewClaude("test-key", "", "")
	p, err := c.Params(ModelRequest{
		System: "sys",
		Tools:  []ToolSpec{{Name: "deals", Description: "d", InputSchema: json.RawMessage(`{"type":"object","properties":{"q":{"type":"string"}},"required":["q"]}`)}},
		Messages: []Turn{
			{Role: "user", Blocks: []Block{{Type: "text", Text: "hi"}}},
			{Role: "assistant", Blocks: []Block{{Type: "thinking", Text: "", Signature: "sig"}, {Type: "tool_use", ID: "t1", Name: "deals", Input: json.RawMessage(`{"q":"x"}`)}}},
			{Role: "user", Blocks: []Block{{Type: "tool_result", ID: "t1", Text: "[]"}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(p)
	s := string(raw)
	for _, want := range []string{`"model":"claude-fable-5-2"`, `"fallbacks":"default"`, `"thinking":{"type":"adaptive"}`, `"effort":"high"`, `"eager_input_streaming":true`, `"cache_control":{"type":"ephemeral"}`, `"signature":"sig"`, `"tool_use_id":"t1"`, `"required":["q"]`} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %s in %s", want, s)
		}
	}
	if strings.Contains(s, "test-key") {
		t.Fatal("the key is not in the body")
	}
	if m, id := FromEnv(func(string) string { return "" }, "X"); m != nil || id != DefaultModel {
		t.Fatal("no key, no model")
	}
	env := map[string]string{"ANTHROPIC_API_KEY": "k", "X_ASSISTANT_MODEL": "claude-opus-5-5"}
	if m, id := FromEnv(func(k string) string { return env[k] }, "X"); m == nil || id != "claude-opus-5-5" {
		t.Fatal("the model comes from the environment")
	}
}
