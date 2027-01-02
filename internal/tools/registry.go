package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"sync"

	"github.com/google/jsonschema-go/jsonschema"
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
	Name         string
	Description  string
	Schema       json.RawMessage
	Handler      Handler
	SecretFields []string
}

// registryEntry stores the user-supplied Tool alongside the pre-resolved
// JSON schema; resolving once at registration keeps Validate cheap.
type registryEntry struct {
	tool     Tool
	resolved *jsonschema.Resolved
}

// Registry owns the tool catalog. Safe for concurrent use.
type Registry struct {
	mu      sync.RWMutex
	entries map[string]*registryEntry
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{entries: map[string]*registryEntry{}}
}

// Register adds a tool. Re-registering the same name returns
// ErrDuplicateTool. The schema is resolved once here so Validate can
// reuse the resolved form on every call.
func (r *Registry) Register(tool Tool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.entries[tool.Name]; ok {
		return fmt.Errorf("%w: %q", ErrDuplicateTool, tool.Name)
	}
	var schema jsonschema.Schema
	if len(tool.Schema) > 0 {
		if err := json.Unmarshal(tool.Schema, &schema); err != nil {
			return fmt.Errorf("tools: %q: parse schema: %w", tool.Name, err)
		}
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		return fmt.Errorf("tools: %q: resolve schema: %w", tool.Name, err)
	}
	r.entries[tool.Name] = &registryEntry{tool: tool, resolved: resolved}
	return nil
}

// List returns the catalog in the wire shape (stable-sorted by name).
// The returned schema bytes are exactly the bytes supplied on Register,
// so tools/list and Validate can never disagree.
func (r *Registry) List() []ToolDescriptor {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]ToolDescriptor, 0, len(r.entries))
	for _, e := range r.entries {
		out = append(out, ToolDescriptor{
			Name:        e.tool.Name,
			Description: e.tool.Description,
			InputSchema: e.tool.Schema,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Get looks up a tool by name.
func (r *Registry) Get(name string) (Tool, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.entries[name]
	if !ok {
		return Tool{}, false
	}
	return e.tool, true
}

// Validate parses the input against the named tool's schema and returns
// a typed error describing the first violation. A nonexistent tool
// yields ErrUnknownTool.
func (r *Registry) Validate(name string, input json.RawMessage) error {
	r.mu.RLock()
	e, ok := r.entries[name]
	r.mu.RUnlock()
	if !ok {
		return fmt.Errorf("%w: %q", ErrUnknownTool, name)
	}
	if len(input) == 0 {
		input = []byte("null")
	}
	var instance any
	if err := json.Unmarshal(input, &instance); err != nil {
		return &ValidationError{Tool: name, Msg: "input is not JSON: " + err.Error()}
	}
	if err := e.resolved.Validate(instance); err != nil {
		return &ValidationError{Tool: name, Msg: err.Error()}
	}
	return nil
}
