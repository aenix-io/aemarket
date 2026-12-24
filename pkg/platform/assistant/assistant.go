// Package assistant is the products' side of the personal assistant. The
// assistant is each employee's own Claude (claude.ai, Claude Desktop or
// Claude Code) signed in to the product's MCP endpoint as that employee;
// this package gives that Claude the employee's personal space as MCP tools
// and prompts, keeps the proposals it makes until the employee applies or
// discards them in the product, and serves the space, the proposals and the
// alerts to the product's UI. The products never call a model themselves.
// See docs/design/assistant.md.
package assistant

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"time"
)

// Caller is the signed-in user: in the UI the visitor of the request, over
// MCP the employee their Claude signed in as. The product's tools see the
// same user, so their Claude can read and do only what they can.
type Caller struct {
	Login string
	Name  string
	Read  bool
	Write bool
	Admin bool
	// Portal is the right to decide what guests of the portals see.
	Portal bool
}

// Product is what a product registers: who it is, what its data means and
// where its records live, its read tools, what a user may personalise, its
// own write actions and its own prompts.
type Product struct {
	// Name is the product (aemarket, aefin); Title how the prompts name it.
	Name, Title string
	// About tells Claude what the data is, which tool answers what and the
	// routes of records and reports, so every number gets its link. The
	// prompts include it.
	About string
	// Tools builds the read tools for one caller (MCPTools over the
	// product's MCP server made for that caller). Widgets read through them.
	Tools   func(ctx context.Context, c Caller) (Toolset, error)
	Catalog Catalog
	Actions []Action
	// Prompts are the product's own prompt templates, offered next to the
	// platform's (dashboard, weekly_audit, company_audit).
	Prompts []Prompt
}

// Action is a product write Claude may propose, such as creating a task. It
// runs only when the user applies the proposal in the product.
type Action struct {
	Name        string
	Description string
	InputSchema json.RawMessage
	// NeedsWrite: only a caller with edit rights may propose or apply it;
	// NeedsPortal: only one with the right to decide what guests see.
	NeedsWrite, NeedsPortal bool
	// Summarize validates the input and says what applying it will do.
	Summarize func(c Caller, input json.RawMessage) (string, error)
	// Apply makes the change as the caller and returns what undoes it.
	Apply func(ctx context.Context, c Caller, input json.RawMessage) (undo json.RawMessage, err error)
	Undo  func(ctx context.Context, c Caller, undo json.RawMessage) error
}

// Prompt is an MCP prompt template: a job the user starts from their
// Claude's prompt list, such as "build me a dashboard about …".
type Prompt struct {
	Name        string
	Title       string
	Description string
	Args        []PromptArg
	// AdminOnly prompts are listed and served only to administrators.
	AdminOnly bool
	// Text writes the prompt for the caller and the arguments given.
	Text func(c Caller, args map[string]string) (string, error)
}

// PromptArg is one argument of a prompt.
type PromptArg struct {
	Name        string
	Description string
	Required    bool
}

// Config builds an Assistant.
type Config struct {
	Product Product
	Spaces  Spaces
	Files   *Files
	// MCPURL is the product's MCP endpoint as users reach it, shown on the
	// "Connect your Claude" page; empty means the page's own origin + /mcp.
	MCPURL string
	Now    func() time.Time
	Log    *slog.Logger
}

// Assistant is the assistant side of one product.
type Assistant struct {
	cfg Config
}

// New makes the assistant.
func New(cfg Config) *Assistant {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	return &Assistant{cfg: cfg}
}

// Product is the registered product.
func (a *Assistant) Product() Product { return a.cfg.Product }

// allowed reports whether the caller may propose and apply the action.
func (act Action) allowed(c Caller) bool {
	return (!act.NeedsWrite || c.Write) && (!act.NeedsPortal || c.Portal)
}

func newID() string {
	b := make([]byte, 10)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
