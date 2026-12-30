// Tests for schema-level drift detection between two stream-json
// transcripts.
//
// Issue #57: the weekly canary records a fresh transcript against
// the installed CLI and compares it to the committed fixture. We
// diff at the *schema* level: added fields, removed fields, and
// fields whose JSON type changed. Pure value changes (a different
// uuid, a different timestamp) must NOT count as drift — that is
// the job of the redactor, not the detector.

package canary

import (
	"strings"
	"testing"
)

// shape-at-paths used across these tests.
const streamA = `{"type":"system","subtype":"init","session_id":"ssn_FIXED","model":"claude-sonnet-5","tools":[],"mcp_servers":[],"capabilities":["interrupt_receipt_v1"]}
{"type":"assistant","session_id":"ssn_FIXED","message":{"content":[{"type":"text","text":"hi"}]}}
{"type":"result","subtype":"success","is_error":false,"num_turns":1}
`

func TestDrift_IgnoresValueOnlyChanges(t *testing.T) {
	// Same shape; different values at every field (the redactor's
	// output against two different live runs). Expect no drift.
	streamB := `{"type":"system","subtype":"init","session_id":"ssn_FIXED","model":"claude-opus-5","tools":[],"mcp_servers":[],"capabilities":["something_v2"]}
{"type":"assistant","session_id":"ssn_FIXED","message":{"content":[{"type":"text","text":"hello"}]}}
{"type":"result","subtype":"success","is_error":false,"num_turns":4}
`

	changes, err := Diff([]byte(streamA), []byte(streamB))
	if err != nil {
		t.Fatalf("Diff: %v", err)
	}
	if len(changes) != 0 {
		t.Errorf("value-only changes must not produce drift; got %d changes:\n%s",
			len(changes), formatChanges(changes))
	}
}

func TestDrift_DetectsAddedRemovedChangedFields(t *testing.T) {
	// streamB drops `model`, adds `new_knob` at the top level of event 0,
	// and changes `num_turns` from int to string at event 2.
	streamB := `{"type":"system","subtype":"init","session_id":"ssn_FIXED","tools":[],"mcp_servers":[],"capabilities":["interrupt_receipt_v1"],"new_knob":42}
{"type":"assistant","session_id":"ssn_FIXED","message":{"content":[{"type":"text","text":"hello"}]}}
{"type":"result","subtype":"success","is_error":false,"num_turns":"many"}
`

	changes, err := Diff([]byte(streamA), []byte(streamB))
	if err != nil {
		t.Fatalf("Diff: %v", err)
	}

	want := map[string]ChangeKind{
		"event[0].model":      ChangeRemoved,
		"event[0].new_knob":   ChangeAdded,
		"event[2].num_turns":  ChangeTypeChanged,
	}
	got := map[string]ChangeKind{}
	for _, c := range changes {
		got[c.Path] = c.Kind
	}
	for path, kind := range want {
		if got[path] != kind {
			t.Errorf("want change %s:%s, got %s:%s (all: %+v)",
				path, kind, path, got[path], changes)
		}
	}
}

// If the fresh stream is MISSING an entire event that the fixture has,
// drift must flag the whole event, not drop silently.
func TestDrift_DetectsEventCountChange(t *testing.T) {
	// streamB truncates after assistant; missing the result event.
	streamB := `{"type":"system","subtype":"init","session_id":"ssn_FIXED","model":"claude-sonnet-5","tools":[],"mcp_servers":[],"capabilities":["interrupt_receipt_v1"]}
{"type":"assistant","session_id":"ssn_FIXED","message":{"content":[{"type":"text","text":"hi"}]}}
`
	changes, err := Diff([]byte(streamA), []byte(streamB))
	if err != nil {
		t.Fatalf("Diff: %v", err)
	}
	var found bool
	for _, c := range changes {
		if c.Path == "event[2]" && c.Kind == ChangeRemoved {
			found = true
		}
	}
	if !found {
		t.Errorf("expected event[2]:removed, got:\n%s", formatChanges(changes))
	}
}

// Nested shape change: a new field inside a message.content[] entry
// must be reported with a nested JSON path, not swallowed.
func TestDrift_DetectsNestedFieldChange(t *testing.T) {
	// streamB adds `annotations` inside the first content element of the
	// assistant message.
	streamB := `{"type":"system","subtype":"init","session_id":"ssn_FIXED","model":"claude-sonnet-5","tools":[],"mcp_servers":[],"capabilities":["interrupt_receipt_v1"]}
{"type":"assistant","session_id":"ssn_FIXED","message":{"content":[{"type":"text","text":"hi","annotations":[]}]}}
{"type":"result","subtype":"success","is_error":false,"num_turns":1}
`
	changes, err := Diff([]byte(streamA), []byte(streamB))
	if err != nil {
		t.Fatalf("Diff: %v", err)
	}
	var found bool
	for _, c := range changes {
		if c.Path == "event[1].message.content[0].annotations" && c.Kind == ChangeAdded {
			found = true
		}
	}
	if !found {
		t.Errorf("expected event[1].message.content[0].annotations:added, got:\n%s",
			formatChanges(changes))
	}
}

func formatChanges(cs []Change) string {
	parts := make([]string, 0, len(cs))
	for _, c := range cs {
		parts = append(parts, c.Path+":"+string(c.Kind))
	}
	return strings.Join(parts, "\n")
}
