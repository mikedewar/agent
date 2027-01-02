package tools_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/mikedewar/agent/internal/tools"
)

// TestRegistry_Register_DuplicateRejected: a registry disallows the
// same tool name being registered twice.
func TestRegistry_Register_DuplicateRejected(t *testing.T) {
	t.Parallel()
	r := tools.NewRegistry()
	tool := tools.Tool{
		Name:        "stub",
		Description: "stub",
		Schema:      json.RawMessage(`{"type":"object"}`),
		Handler:     func(context.Context, string, json.RawMessage) (any, error) { return nil, nil },
	}
	if err := r.Register(tool); err != nil {
		t.Fatalf("first Register: %v", err)
	}
	err := r.Register(tool)
	if !errors.Is(err, tools.ErrDuplicateTool) {
		t.Errorf("second Register err = %v, want ErrDuplicateTool", err)
	}
}

// TestRegistry_List_StableOrder: the catalog is returned in stable-sorted
// order so goldens and schema-drift tests are deterministic.
func TestRegistry_List_StableOrder(t *testing.T) {
	t.Parallel()
	r := tools.NewRegistry()
	mustRegister(t, r, tools.Tool{Name: "zeta", Schema: json.RawMessage(`{"type":"object"}`)})
	mustRegister(t, r, tools.Tool{Name: "alpha", Schema: json.RawMessage(`{"type":"object"}`)})
	mustRegister(t, r, tools.Tool{Name: "mid", Schema: json.RawMessage(`{"type":"object"}`)})
	got := r.List()
	if len(got) != 3 {
		t.Fatalf("List length = %d, want 3", len(got))
	}
	want := []string{"alpha", "mid", "zeta"}
	for i := range want {
		if got[i].Name != want[i] {
			t.Errorf("List[%d].Name = %q, want %q", i, got[i].Name, want[i])
		}
	}
}

// TestRegistry_ValidatesMissingField: schema requires a field; input omits it.
func TestRegistry_ValidatesMissingField(t *testing.T) {
	t.Parallel()
	r := registryWithSchema(t, `{
		"type":"object",
		"properties":{"path":{"type":"string"}},
		"required":["path"]
	}`)
	err := r.Validate("read_file", json.RawMessage(`{}`))
	if err == nil {
		t.Fatal("Validate: want error, got nil")
	}
	if !strings.Contains(err.Error(), "path") {
		t.Errorf("error %q must name the missing field", err.Error())
	}
}

// TestRegistry_ValidatesWrongType: schema says integer, input is a string.
func TestRegistry_ValidatesWrongType(t *testing.T) {
	t.Parallel()
	r := registryWithSchema(t, `{
		"type":"object",
		"properties":{"count":{"type":"integer"}}
	}`)
	err := r.Validate("read_file", json.RawMessage(`{"count":"nope"}`))
	if err == nil {
		t.Fatal("Validate: want error, got nil")
	}
	if !strings.Contains(err.Error(), "count") && !strings.Contains(err.Error(), "integer") {
		t.Errorf("error %q must mention the failing property", err.Error())
	}
}

// TestRegistry_ValidatesOutOfBounds: schema has a maximum; input exceeds it.
func TestRegistry_ValidatesOutOfBounds(t *testing.T) {
	t.Parallel()
	r := registryWithSchema(t, `{
		"type":"object",
		"properties":{"count":{"type":"integer","maximum":10}}
	}`)
	err := r.Validate("read_file", json.RawMessage(`{"count":42}`))
	if err == nil {
		t.Fatal("Validate: want error, got nil")
	}
}

// TestRegistry_ValidatesUnknownTool: Validate rejects a name absent from
// the registry with ErrUnknownTool.
func TestRegistry_ValidatesUnknownTool(t *testing.T) {
	t.Parallel()
	r := tools.NewRegistry()
	err := r.Validate("does_not_exist", json.RawMessage(`{}`))
	if !errors.Is(err, tools.ErrUnknownTool) {
		t.Errorf("Validate unknown tool err = %v, want ErrUnknownTool", err)
	}
}

// TestRegistry_ToolListAndValidatorShareOneDefinition is the schema-drift
// guard: the bytes returned by List[i].InputSchema must be exactly what
// Validate uses. A test that edits either surface has to edit both,
// which prevents the "works on tools/list, silently rejects on call"
// bug class.
func TestRegistry_ToolListAndValidatorShareOneDefinition(t *testing.T) {
	t.Parallel()
	const schema = `{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]}`
	r := registryWithSchema(t, schema)
	list := r.List()
	if len(list) != 1 {
		t.Fatalf("List: got %d, want 1", len(list))
	}
	if string(list[0].InputSchema) != schema {
		t.Errorf("List inputSchema:\n  got  %s\n  want %s", list[0].InputSchema, schema)
	}
	// And the validator uses the same bytes: a required-field omission
	// still fails even though the test never re-declares the schema.
	if err := r.Validate("read_file", json.RawMessage(`{}`)); err == nil {
		t.Error("Validate: expected missing-field error; list/validator drift")
	}
}

func TestRegistry_Get(t *testing.T) {
	t.Parallel()
	r := tools.NewRegistry()
	want := tools.Tool{Name: "found", Schema: json.RawMessage(`{"type":"object"}`)}
	mustRegister(t, r, want)
	got, ok := r.Get("found")
	if !ok || got.Name != "found" {
		t.Errorf("Get(found) = %+v, %v; want found, true", got, ok)
	}
	if _, ok := r.Get("missing"); ok {
		t.Error("Get(missing) ok = true; want false")
	}
}

// TestRegistry_Register_MalformedSchema: a non-JSON schema surfaces the
// parse error on Register, not on the first Validate call that happens
// in production.
func TestRegistry_Register_MalformedSchema(t *testing.T) {
	t.Parallel()
	r := tools.NewRegistry()
	err := r.Register(tools.Tool{
		Name:   "bad",
		Schema: json.RawMessage(`{not json`),
	})
	if err == nil {
		t.Fatal("Register(bad schema) = nil err; want parse error")
	}
	if !strings.Contains(err.Error(), "parse schema") {
		t.Errorf("error = %q; want mention of parse schema", err.Error())
	}
}

// TestRegistry_Validate_NilInput: an empty/nil input raw-message is
// treated as the JSON literal `null` so schemas that accept null (or
// reject it) still run the validator.
func TestRegistry_Validate_NilInput(t *testing.T) {
	t.Parallel()
	r := registryWithSchema(t, `{"type":"object"}`)
	// null is not a JSON object — validator should reject.
	if err := r.Validate("read_file", nil); err == nil {
		t.Error("Validate(nil): want error for null vs. object, got nil")
	}
}

// TestRegistry_Validate_MalformedJSON wraps the decode failure in a
// typed ValidationError so callers don't have to sniff error text.
func TestRegistry_Validate_MalformedJSON(t *testing.T) {
	t.Parallel()
	r := registryWithSchema(t, `{"type":"object"}`)
	err := r.Validate("read_file", json.RawMessage(`{not json`))
	if err == nil {
		t.Fatal("Validate(bad JSON) = nil err; want error")
	}
	var ve *tools.ValidationError
	if !errors.As(err, &ve) {
		t.Errorf("err type = %T, want *tools.ValidationError", err)
	}
}

// --- helpers --------------------------------------------------------

func registryWithSchema(t *testing.T, schema string) *tools.Registry {
	t.Helper()
	r := tools.NewRegistry()
	mustRegister(t, r, tools.Tool{
		Name:   "read_file",
		Schema: json.RawMessage(schema),
	})
	return r
}

func mustRegister(t *testing.T, r *tools.Registry, tool tools.Tool) {
	t.Helper()
	if err := r.Register(tool); err != nil {
		t.Fatalf("Register(%q): %v", tool.Name, err)
	}
}
