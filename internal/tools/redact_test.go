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
