package dsl_test

import (
	"testing"

	"github.com/mikedewar/agent/internal/testkit/fakeclaude/scenario/dsl"
)

// TestDSL_EndQuotaExhausted sets a quota-exhausted outcome and asserts the
// realised scenario carries the kind and reset_at through.
func TestDSL_EndQuotaExhausted(t *testing.T) {
	t.Parallel()
	turns := dsl.New("s").Turn().
		AssistantText("ran out").
		EndQuotaExhausted(1700000000).
		Turns()
	if len(turns) != 1 {
		t.Fatalf("Turns = %d, want 1", len(turns))
	}
	o := turns[0].Outcome
	if o.Kind != "quota_exhausted" {
		t.Errorf("Outcome.Kind = %q, want quota_exhausted", o.Kind)
	}
	if o.ResetAt != 1700000000 {
		t.Errorf("Outcome.ResetAt = %d, want 1700000000", o.ResetAt)
	}
}

// TestDSL_EndCrash sets a terminal crash outcome with a custom exit code.
func TestDSL_EndCrash(t *testing.T) {
	t.Parallel()
	turns := dsl.New("s").Turn().
		AssistantText("about to go").
		EndCrash(137).
		Turns()
	if len(turns) != 1 {
		t.Fatalf("Turns = %d, want 1", len(turns))
	}
	o := turns[0].Outcome
	if o.Kind != "crash" {
		t.Errorf("Outcome.Kind = %q, want crash", o.Kind)
	}
	if o.CrashCode != 137 {
		t.Errorf("Outcome.CrashCode = %d, want 137", o.CrashCode)
	}
}
