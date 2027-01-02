package tools_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/mikedewar/agent/internal/tools"
)

// TestRedaction_SecretsNeverJournaled: when a tool's SecretFields names
// input paths, Redact replaces those values with [REDACTED] while
// leaving everything else intact. The journal-safe copy must contain
// none of the original secret bytes.
func TestRedaction_SecretsNeverJournaled(t *testing.T) {
	t.Parallel()
	in := map[string]any{
		"url":   "https://example.com",
		"token": "super-secret-value-0xDEADBEEF",
		"headers": map[string]any{
			"authorization": "Bearer secret-token-here",
			"x-trace-id":    "fine-to-log",
		},
	}
	out := tools.Redact(in, []string{"token", "headers.authorization"})

	// Secret paths are redacted.
	if got, _ := out["token"].(string); got != "[REDACTED]" {
		t.Errorf("token = %q, want [REDACTED]", got)
	}
	hdr, _ := out["headers"].(map[string]any)
	if hdr == nil {
		t.Fatalf("headers = nil after redact; want preserved")
	}
	if got, _ := hdr["authorization"].(string); got != "[REDACTED]" {
		t.Errorf("authorization = %q, want [REDACTED]", got)
	}
	// Non-secret paths are preserved byte-for-byte.
	if hdr["x-trace-id"] != "fine-to-log" {
		t.Errorf("x-trace-id changed: %+v", hdr["x-trace-id"])
	}
	if out["url"] != "https://example.com" {
		t.Errorf("url changed: %+v", out["url"])
	}
	// And the serialised output never contains the raw secret.
	b, _ := json.Marshal(out)
	if strings.Contains(string(b), "super-secret-value-0xDEADBEEF") {
		t.Errorf("secret bytes leaked into journal copy: %s", b)
	}
	if strings.Contains(string(b), "secret-token-here") {
		t.Errorf("header secret leaked into journal copy: %s", b)
	}

	// Input is untouched — Redact returns a deep copy.
	if in["token"] != "super-secret-value-0xDEADBEEF" {
		t.Errorf("Redact mutated input: token = %+v", in["token"])
	}
}

// TestRedaction_RawRoundTrip drives RedactRaw and asserts it returns
// well-formed JSON with the same redactions.
func TestRedaction_RawRoundTrip(t *testing.T) {
	t.Parallel()
	in := json.RawMessage(`{"token":"s3cret","name":"ok"}`)
	out, err := tools.RedactRaw(in, []string{"token"})
	if err != nil {
		t.Fatalf("RedactRaw: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("result not JSON: %v (%s)", err, out)
	}
	if got["token"] != "[REDACTED]" {
		t.Errorf("token = %v, want [REDACTED]", got["token"])
	}
	if got["name"] != "ok" {
		t.Errorf("name = %v, want ok", got["name"])
	}
}

// TestRedaction_NilInputYieldsEmptyMap: Redact called with a nil map
// still returns a non-nil map so callers can assign into it without
// panicking. Covers the clone-nil guard at the top of Redact.
func TestRedaction_NilInputYieldsEmptyMap(t *testing.T) {
	t.Parallel()
	out := tools.Redact(nil, nil)
	if out == nil {
		t.Fatal("Redact(nil, nil) = nil; want empty map")
	}
	if len(out) != 0 {
		t.Errorf("Redact(nil, nil) = %+v; want empty", out)
	}
}

// TestRedaction_RawEmptyInput returns the JSON literal `null` for empty
// input so the worker can pass through "no args" calls without a
// separate nil branch.
func TestRedaction_RawEmptyInput(t *testing.T) {
	t.Parallel()
	out, err := tools.RedactRaw(nil, []string{"token"})
	if err != nil {
		t.Fatalf("RedactRaw(nil): %v", err)
	}
	if string(out) != "null" {
		t.Errorf("RedactRaw(nil) = %s, want null", out)
	}
}

// TestRedaction_RawRejectsMalformedJSON surfaces decode errors to the
// caller instead of pretending the value was redacted.
func TestRedaction_RawRejectsMalformedJSON(t *testing.T) {
	t.Parallel()
	_, err := tools.RedactRaw(json.RawMessage(`{not json`), []string{"x"})
	if err == nil {
		t.Fatal("RedactRaw(bad JSON) = nil err; want JSON error")
	}
}

// TestRedaction_WildcardTerminalAndNested covers the "*" segment in
// both the terminal case (*.foo missing, * alone redacts every value)
// and the non-terminal case (* descending into a child map).
func TestRedaction_WildcardTerminalAndNested(t *testing.T) {
	t.Parallel()
	in := map[string]any{
		"users": map[string]any{
			"alice": map[string]any{"token": "a-secret", "name": "Alice"},
			"bob":   map[string]any{"token": "b-secret", "name": "Bob"},
		},
		"tags": map[string]any{
			"red":  "shhh",
			"blue": "shhh",
		},
	}
	out := tools.Redact(in, []string{"users.*.token", "tags.*"})
	users, _ := out["users"].(map[string]any)
	for name, v := range users {
		u, _ := v.(map[string]any)
		if u["token"] != "[REDACTED]" {
			t.Errorf("users.%s.token = %v, want [REDACTED]", name, u["token"])
		}
		if u["name"] == "[REDACTED]" {
			t.Errorf("users.%s.name redacted; only token should be", name)
		}
	}
	tags, _ := out["tags"].(map[string]any)
	for k, v := range tags {
		if v != "[REDACTED]" {
			t.Errorf("tags.%s = %v, want [REDACTED]", k, v)
		}
	}
}

// TestRedaction_MissingPathIsNoop covers the "head not in node" branch
// of applyRedaction so deleting a secret field doesn't crash on stale
// secret-path config.
func TestRedaction_MissingPathIsNoop(t *testing.T) {
	t.Parallel()
	in := map[string]any{"name": "ok"}
	out := tools.Redact(in, []string{"token", "deeply.nested.absent"})
	if out["name"] != "ok" {
		t.Errorf("name = %v, want ok", out["name"])
	}
}

// TestRedaction_DeepCopyPreservesSlices makes sure a []any value under
// a non-secret key is copied, not aliased. Exercises the slice branch
// of deepCopy.
func TestRedaction_DeepCopyPreservesSlices(t *testing.T) {
	t.Parallel()
	original := []any{"a", "b", map[string]any{"token": "s3cret"}}
	in := map[string]any{"list": original}
	out := tools.Redact(in, []string{"list.token"}) // nothing to redact — list is a slice
	cp, _ := out["list"].([]any)
	if len(cp) != 3 {
		t.Fatalf("list length = %d, want 3", len(cp))
	}
	// Mutating the clone must not touch the original slice.
	cp[0] = "MUTATED"
	if original[0] != "a" {
		t.Errorf("deepCopy aliased the slice: original[0] = %v", original[0])
	}
}
