package assistant

import (
	"encoding/json"
	"strings"
)

// DemoRule is one scripted exchange of the demo model: a question that
// contains any of Match makes the model call Calls in one round, and the
// answer is Answer of the tool results (each result's text, in call order)
// followed by the question itself, so an answer can read numbers from it.
type DemoRule struct {
	Match  []string
	Calls  []DemoCall
	Answer func(results []string) string
}

// DemoCall is one tool call of a scripted round.
type DemoCall struct {
	Tool  string
	Input any
}

// NewDemoModel is the model a local demo runs on (the --dev-assistant-fake
// flag, loopback only): it answers by a script over the product's real
// tools, so the panel, the tools, the proposals and the dashboards can be
// shown and tested without the Claude API. A question no rule matches gets
// Fallback.
func NewDemoModel(rules []DemoRule, fallback string) *FakeModel {
	return &FakeModel{Reply: func(req ModelRequest) ModelReply {
		q := strings.ToLower(LastUserText(req))
		var rule *DemoRule
		for i := range rules {
			for _, m := range rules[i].Match {
				if strings.Contains(q, strings.ToLower(m)) {
					rule = &rules[i]
					break
				}
			}
			if rule != nil {
				break
			}
		}
		if rule == nil {
			return ModelReply{Blocks: []Block{{Type: "text", Text: fallback}}}
		}
		if results := LastToolResults(req); len(results) > 0 {
			texts := make([]string, len(results))
			for i, b := range results {
				texts[i] = b.Text
			}
			texts = append(texts, LastUserText(req))
			return ModelReply{Blocks: []Block{{Type: "text", Text: rule.Answer(texts)}}}
		}
		var blocks []Block
		for i, c := range rule.Calls {
			in, _ := json.Marshal(c.Input)
			blocks = append(blocks, Block{Type: "tool_use", ID: "demo_" + string(rune('a'+i)) + newID()[:8], Name: c.Tool, Input: in})
		}
		return ModelReply{Blocks: blocks}
	}}
}

// DemoValue decodes one tool result of a demo round; nil when it is not
// JSON.
func DemoValue(result string) any {
	var v any
	if json.Unmarshal([]byte(result), &v) != nil {
		return nil
	}
	return v
}
