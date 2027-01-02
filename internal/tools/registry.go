// Package tools hosts the tool registry, JSON schemas, policies and the
// concrete tool implementations: read_file, write_file, edit_file,
// run_command, the scheduling tools, and get_world_model/update_world_model.
//
// This package is the single source of truth for what tools exist, what
// their argument shapes are, and what policy decisions apply. The MCP
// shim holds no policy (see plan/architecture.md §2) — every allow/deny
// decision lives here.
package tools

import (
	"context"
	"encoding/json"
)

// ToolDescriptor is the wire shape the worker returns to the shim on
// tools/list. The same definition is used by Registry.Validate so the
// list and the validator can never drift.
type ToolDescriptor struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

// Handler is a concrete tool implementation. It receives the validated
// input as a raw JSON object so tool code can decode into its own typed
// struct, keeping Registry free of generic wiring.
type Handler func(ctx context.Context, sessionID string, input json.RawMessage) (result any, err error)

// Tool is everything the registry needs to surface and execute one tool.
type Tool struct {
	// Name is the MCP tool name; must be unique within a Registry.
	Name string
	// Description is the short human-readable help shown to Claude.
	Description string
	// Schema is a JSON Schema (Draft 2020-12) describing the tool's
	// input. Registry.Validate uses the same bytes returned by List, so
	// there is only one definition on the wire.
	Schema json.RawMessage
	// Handler runs the tool after schema validation and policy pass.
	Handler Handler
	// SecretFields lists input paths whose values must be redacted
	// before journaling. Dotted paths; "*" matches one segment.
	SecretFields []string
}

// Registry owns the tool catalog. It is not the place for policy: policy
// is applied separately (see Policy). Zero value is usable.
type Registry struct {
	// unimplemented
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry { return nil }

// Register adds a tool. Re-registering the same name returns
// ErrDuplicateTool.
func (r *Registry) Register(Tool) error { panic("not implemented") }

// List returns the catalog in the wire shape (stable-sorted by name).
func (r *Registry) List() []ToolDescriptor { panic("not implemented") }

// Get looks up a tool by name.
func (r *Registry) Get(name string) (Tool, bool) { panic("not implemented") }

// Validate parses the input against the named tool's schema and returns
// a typed error describing the first violation. A nonexistent tool
// yields ErrUnknownTool.
func (r *Registry) Validate(name string, input json.RawMessage) error { panic("not implemented") }
