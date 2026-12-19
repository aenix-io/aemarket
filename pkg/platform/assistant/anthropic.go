package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// DefaultModel is the most capable model; <PRODUCT>_ASSISTANT_MODEL
// overrides it.
const DefaultModel = "claude-fable-5-2"

// DefaultEffort is the effort of every request unless configured.
const DefaultEffort = "high"

// maxTokens is the ceiling of one turn; the request streams, so a long
// answer does not hit a timeout.
const maxTokens = 32000

// Claude is the Model backed by the Claude API through the official SDK.
type Claude struct {
	client anthropic.Client
	model  string
	effort string
}

// NewClaude makes the model from an API key, a model id and an effort
// (low, medium, high, xhigh, max). An empty model or effort takes the
// default. The key is never logged.
func NewClaude(apiKey, model, effort string, opts ...option.RequestOption) *Claude {
	if model == "" {
		model = DefaultModel
	}
	if effort == "" {
		effort = DefaultEffort
	}
	opts = append([]option.RequestOption{option.WithAPIKey(apiKey)}, opts...)
	return &Claude{client: anthropic.NewClient(opts...), model: model, effort: effort}
}

// ModelID is the configured model.
func (c *Claude) ModelID() string { return c.model }

// Params builds the request; exported for tests that check its shape.
func (c *Claude) Params(req ModelRequest) (anthropic.BetaMessageNewParams, error) {
	msgs, err := toParams(req.Messages)
	if err != nil {
		return anthropic.BetaMessageNewParams{}, err
	}
	tools := make([]anthropic.BetaToolUnionParam, 0, len(req.Tools))
	for _, t := range req.Tools {
		var schema struct {
			Properties any      `json:"properties"`
			Required   []string `json:"required"`
		}
		if len(t.InputSchema) > 0 {
			if err := json.Unmarshal(t.InputSchema, &schema); err != nil {
				return anthropic.BetaMessageNewParams{}, fmt.Errorf("tool %s: input schema: %w", t.Name, err)
			}
		}
		if schema.Properties == nil {
			schema.Properties = map[string]any{}
		}
		tp := anthropic.BetaToolParam{
			Name:                t.Name,
			Description:         anthropic.String(t.Description),
			InputSchema:         anthropic.BetaToolInputSchemaParam{Properties: schema.Properties, Required: schema.Required},
			EagerInputStreaming: anthropic.Bool(true),
		}
		tools = append(tools, anthropic.BetaToolUnionParam{OfTool: &tp})
	}
	adaptive := anthropic.BetaThinkingConfigAdaptiveParam{}
	return anthropic.BetaMessageNewParams{
		Model:        c.model,
		MaxTokens:    maxTokens,
		System:       []anthropic.BetaTextBlockParam{{Text: req.System}},
		Messages:     msgs,
		Tools:        tools,
		Thinking:     anthropic.BetaThinkingConfigParamUnion{OfAdaptive: &adaptive},
		OutputConfig: anthropic.BetaOutputConfigParam{Effort: anthropic.BetaOutputConfigEffort(c.effort)},
		// Automatic caching: the tools, the system prompt and the history
		// are a stable prefix that grows by appending.
		CacheControl: anthropic.NewBetaCacheControlEphemeralParam(),
		// A refused request is answered by the fallback model the API picks.
		Fallbacks: anthropic.BetaFallbacksParamOfDefault(),
		Betas:     []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01},
	}, nil
}

// Turn implements Model with a streaming request.
func (c *Claude) Turn(ctx context.Context, req ModelRequest, onText func(string)) (ModelReply, error) {
	params, err := c.Params(req)
	if err != nil {
		return ModelReply{}, err
	}
	stream := c.client.Beta.Messages.NewStreaming(ctx, params)
	defer stream.Close()
	var msg anthropic.BetaMessage
	for stream.Next() {
		ev := stream.Current()
		if err := msg.Accumulate(ev); err != nil {
			return ModelReply{}, err
		}
		if ev.Type == "content_block_delta" && ev.Delta.Type == "text_delta" && onText != nil {
			onText(ev.Delta.Text)
		}
	}
	if err := stream.Err(); err != nil {
		return ModelReply{}, apiError(err)
	}
	out := ModelReply{StopReason: string(msg.StopReason)}
	for _, b := range msg.Content {
		switch b.Type {
		case "text":
			out.Blocks = append(out.Blocks, Block{Type: "text", Text: b.Text})
		case "tool_use":
			in := b.Input
			if len(in) == 0 {
				in = json.RawMessage("{}")
			}
			out.Blocks = append(out.Blocks, Block{Type: "tool_use", ID: b.ID, Name: b.Name, Input: in})
		case "thinking":
			out.Blocks = append(out.Blocks, Block{Type: "thinking", Text: b.Thinking, Signature: b.Signature})
		case "redacted_thinking":
			out.Blocks = append(out.Blocks, Block{Type: "redacted_thinking", Data: b.Data})
		}
	}
	return out, nil
}

// apiError says what went wrong in words a user reads, without the request
// or any header.
func apiError(err error) error {
	var ae *anthropic.Error
	if errors.As(err, &ae) {
		switch ae.StatusCode {
		case 401, 403:
			return errors.New("the Claude API refused the key: check the secret assistant")
		case 429:
			return errors.New("the Claude API is busy (rate limit): try again in a minute")
		case 529, 503:
			return errors.New("the Claude API is overloaded: try again in a minute")
		default:
			return fmt.Errorf("the Claude API answered %d", ae.StatusCode)
		}
	}
	return fmt.Errorf("the Claude API could not be reached: %s", strings.SplitN(err.Error(), "\n", 2)[0])
}

func toParams(turns []Turn) ([]anthropic.BetaMessageParam, error) {
	out := make([]anthropic.BetaMessageParam, 0, len(turns))
	for _, t := range turns {
		var blocks []anthropic.BetaContentBlockParamUnion
		for _, b := range t.Blocks {
			switch b.Type {
			case "text":
				blocks = append(blocks, anthropic.NewBetaTextBlock(b.Text))
			case "tool_use":
				var in any
				if err := json.Unmarshal(b.Input, &in); err != nil {
					in = map[string]any{}
				}
				blocks = append(blocks, anthropic.NewBetaToolUseBlock(b.ID, in, b.Name))
			case "tool_result":
				blocks = append(blocks, anthropic.NewBetaToolResultBlock(b.ID, b.Text, b.IsError))
			case "thinking":
				blocks = append(blocks, anthropic.NewBetaThinkingBlock(b.Signature, b.Text))
			case "redacted_thinking":
				blocks = append(blocks, anthropic.NewBetaRedactedThinkingBlock(b.Data))
			default:
				return nil, fmt.Errorf("unknown block type %q", b.Type)
			}
		}
		switch t.Role {
		case "user":
			out = append(out, anthropic.NewBetaUserMessage(blocks...))
		case "assistant":
			out = append(out, anthropic.BetaMessageParam{OfAssistant: &anthropic.BetaAssistantMessageParam{Content: blocks}})
		default:
			return nil, fmt.Errorf("unknown role %q", t.Role)
		}
	}
	return out, nil
}

// FromEnv makes the model from ANTHROPIC_API_KEY and the product's
// <PREFIX>_ASSISTANT_MODEL and <PREFIX>_ASSISTANT_EFFORT. Without a key it
// returns nil: the assistant then says it is not connected.
func FromEnv(getenv func(string) string, prefix string) (Model, string) {
	key := strings.TrimSpace(getenv("ANTHROPIC_API_KEY"))
	model := strings.TrimSpace(getenv(prefix + "_ASSISTANT_MODEL"))
	if model == "" {
		model = DefaultModel
	}
	if key == "" {
		return nil, model
	}
	return NewClaude(key, model, strings.TrimSpace(getenv(prefix+"_ASSISTANT_EFFORT"))), model
}
