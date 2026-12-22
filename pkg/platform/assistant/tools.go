package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Tool is a read tool of the product or one of the assistant's own MCP
// tools. Run gets the input as the caller wrote it and returns a
// JSON-encodable result.
type Tool struct {
	Name        string
	Description string
	InputSchema json.RawMessage
	// ReadOnly marks a tool that changes nothing (an MCP annotation).
	ReadOnly bool
	Run      func(ctx context.Context, input json.RawMessage) (any, error)
}

// Toolset is the product's read tools for one caller, and a Close that
// ends the connection to the product's MCP server.
type Toolset struct {
	Tools []Tool
	Close func()
}

// MCPTools connects to a product's MCP server built for the caller over an
// in-memory transport and offers the listed read tools, the ones widgets
// may read. Every call goes through the product's own handlers, so the same
// service and permission checks apply as in MCP and the UI.
func MCPTools(ctx context.Context, srv *mcp.Server, allow []string) (Toolset, error) {
	ct, st := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		return Toolset{}, err
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "assistant", Version: "1"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		_ = ss.Close()
		return Toolset{}, err
	}
	closeAll := func() {
		_ = cs.Close()
		_ = ss.Close()
	}
	list, err := cs.ListTools(ctx, nil)
	if err != nil {
		closeAll()
		return Toolset{}, err
	}
	var out []Tool
	for _, t := range list.Tools {
		if !slices.Contains(allow, t.Name) {
			continue
		}
		schema, err := json.Marshal(t.InputSchema)
		if err != nil {
			continue
		}
		name := t.Name
		out = append(out, Tool{
			Name: name, Description: t.Description, InputSchema: schema, ReadOnly: true,
			Run: func(ctx context.Context, input json.RawMessage) (any, error) {
				var args map[string]any
				if len(input) > 0 {
					if err := json.Unmarshal(input, &args); err != nil {
						return nil, fmt.Errorf("the input is not a JSON object: %w", err)
					}
				}
				res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
				if err != nil {
					return nil, err
				}
				return toolValue(res)
			},
		})
	}
	return Toolset{Tools: out, Close: closeAll}, nil
}

// toolValue is a tool result as a value: the structured content when there
// is one, else the text decoded as JSON or kept as text.
func toolValue(res *mcp.CallToolResult) (any, error) {
	var text []string
	for _, c := range res.Content {
		if t, ok := c.(*mcp.TextContent); ok {
			text = append(text, t.Text)
		}
	}
	if res.IsError {
		msg := strings.Join(text, "\n")
		if msg == "" {
			msg = "the tool failed"
		}
		return nil, errors.New(msg)
	}
	if res.StructuredContent != nil {
		raw, err := json.Marshal(res.StructuredContent)
		if err != nil {
			return nil, err
		}
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		return v, nil
	}
	joined := strings.Join(text, "\n")
	var v any
	if json.Unmarshal([]byte(joined), &v) == nil {
		return v, nil
	}
	return joined, nil
}

// schema is a JSON schema for the assistant's own tools.
func schema(s string) json.RawMessage { return json.RawMessage(s) }
