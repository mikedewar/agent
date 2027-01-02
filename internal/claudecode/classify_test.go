package claudecode

import (
	"testing"
	"time"
)

// TestClassify_Ok ensures a clean run classifies to ok.
func TestClassify_Ok(t *testing.T) {
	t.Parallel()
	evs := []Event{
		&SystemInit{},
		&RateLimit{Status: "allowed"},
		&AssistantMessage{},
		&Result{IsError: false, Subtype: "success"},
	}
	c := ClassifyRun(evs)
	if c.Kind != ClassOK {
		t.Errorf("Kind = %v, want ok", c.Kind)
	}
}

// TestClassify_QuotaWithResetAt: rate_limit_event with status=exhausted.
func TestClassify_QuotaWithResetAt(t *testing.T) {
	t.Parallel()
	reset := time.Unix(1_700_000_000, 0).UTC()
	evs := []Event{
		&SystemInit{},
		&RateLimit{Status: "exhausted", ResetsAt: reset},
	}
	c := ClassifyRun(evs)
	if c.Kind != ClassQuotaExhausted {
		t.Fatalf("Kind = %v, want quota_exhausted", c.Kind)
	}
	if !c.ResetAt.Equal(reset) {
		t.Errorf("ResetAt = %s, want %s", c.ResetAt, reset)
	}
}

// TestClassify_QuotaWithoutResetAt: usage-limit error in Result but no
// prior rate_limit_event. ResetAt stays zero (callers treat as unknown).
func TestClassify_QuotaWithoutResetAt(t *testing.T) {
	t.Parallel()
	evs := []Event{
		&SystemInit{},
		&Result{IsError: true, Subtype: "usage_limit", Result: "usage limit reached"},
	}
	c := ClassifyRun(evs)
	if c.Kind != ClassQuotaExhausted {
		t.Fatalf("Kind = %v, want quota_exhausted", c.Kind)
	}
	if !c.ResetAt.IsZero() {
		t.Errorf("ResetAt = %s, want zero", c.ResetAt)
	}
}

// TestClassify_AuthError: Result.IsError with "not logged in" text.
func TestClassify_AuthError(t *testing.T) {
	t.Parallel()
	evs := []Event{
		&SystemInit{},
		&Result{IsError: true, Result: "Credential error: not logged in"},
	}
	c := ClassifyRun(evs)
	if c.Kind != ClassAuthError {
		t.Errorf("Kind = %v, want auth_error", c.Kind)
	}
}

// TestClassify_Transient: stream ended without a Result event at all.
func TestClassify_Transient(t *testing.T) {
	t.Parallel()
	evs := []Event{
		&SystemInit{},
		&AssistantMessage{},
	}
	c := ClassifyRun(evs)
	if c.Kind != ClassTransient {
		t.Errorf("Kind = %v, want transient", c.Kind)
	}
}

// TestClassify_Fatal: Result.IsError with an otherwise-unrecognised message.
func TestClassify_Fatal(t *testing.T) {
	t.Parallel()
	evs := []Event{
		&SystemInit{},
		&Result{IsError: true, Result: "internal: unexpected panic in planner"},
	}
	c := ClassifyRun(evs)
	if c.Kind != ClassFatal {
		t.Errorf("Kind = %v, want fatal", c.Kind)
	}
	if c.Reason == "" {
		t.Error("Fatal classification should carry a Reason")
	}
}

// TestClassify_UnrecognisedErrorIsFatal is the same as Fatal above but
// named explicitly to match the issue's test list — an unrecognised error
// must never silently downgrade to ok or transient.
func TestClassify_UnrecognisedErrorIsFatal(t *testing.T) {
	t.Parallel()
	evs := []Event{
		&SystemInit{},
		&Result{IsError: true, Result: "blorp"},
	}
	if c := ClassifyRun(evs); c.Kind != ClassFatal {
		t.Errorf("Kind = %v, want fatal", c.Kind)
	}
}

// TestClass_String_Coverage ensures every Class.String() value renders.
// Pure branch coverage but cheap to own.
func TestClass_String_Coverage(t *testing.T) {
	t.Parallel()
	want := map[Class]string{
		ClassOK:             "ok",
		ClassQuotaExhausted: "quota_exhausted",
		ClassAuthError:      "auth_error",
		ClassTransient:      "transient",
		ClassFatal:          "fatal",
		Class(99):           "unknown",
	}
	for c, s := range want {
		if got := c.String(); got != s {
			t.Errorf("Class(%d).String() = %q, want %q", c, got, s)
		}
	}
}
