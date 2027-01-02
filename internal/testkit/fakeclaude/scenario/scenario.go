// Package scenario is the on-disk description of a fakeclaude run.
//
// A scenario is parsed by both the test (to assert behaviour) and the
// fakeclaude binary (to decide what to emit). It is the executable form of
// "what Claude would have done this turn."
package scenario

// Scenario is the top-level document.
type Scenario struct {
	// CLIVersion is stamped into the system/init event so tests can assert
	// which recorded CLI shape they're replaying.
	CLIVersion string `json:"cli_version"`

	// SessionID is the UUID surfaced in every event.
	SessionID string `json:"session_id"`

	// Model is stamped into the system/init event.
	Model string `json:"model"`

	// Events are emitted in order on stdout as newline-delimited JSON,
	// preceded by an auto-generated system/init event and followed by a
	// result event with the appropriate exit status.
	Events []Event `json:"events"`

	// InitTools, when non-empty, replaces the empty `tools` array in the
	// synthetic system/init event. Used by claudecode adapter self-test
	// tests to force the fake to claim native tools are reachable.
	InitTools []string `json:"init_tools,omitempty"`

	// NoInit, when true, suppresses the auto-generated system/init event.
	// Used by the claudecode adapter self-test to exercise the "no init
	// event at all" drift branch.
	NoInit bool `json:"no_init,omitempty"`

	// Outcome sets the final result event and the process exit code.
	Outcome Outcome `json:"outcome"`
}

// Event is a tagged union of the things fakeclaude can emit mid-turn.
type Event struct {
	Kind string `json:"kind"` // "assistant_text" | "tool_use" | "tool_result" | "sleep_ms" | "crash"

	// AssistantText: the text to stream back inside a single assistant event.
	Text string `json:"text,omitempty"`

	// ToolUse: invoke the MCP shim over the fakeclaude socket.
	ToolName  string         `json:"tool_name,omitempty"`
	ToolInput map[string]any `json:"tool_input,omitempty"`

	// SleepMs: wall-clock delay between events (used sparingly; most tests
	// skip this to stay deterministic).
	SleepMs int `json:"sleep_ms,omitempty"`

	// CrashCode: exit code for a mid-stream crash event (kind="crash").
	// Zero defaults to 139. The crash fires after any previous events have
	// been emitted so tests see a half-finished turn.
	CrashCode int `json:"crash_code,omitempty"`
}

// Outcome describes how the turn ends.
type Outcome struct {
	// Kind picks which terminal event + exit code fakeclaude produces:
	//   "ok"                 — result{is_error:false}, exit 0
	//   "quota_exhausted"    — result{is_error:true, subtype:"usage_limit"},
	//                          ResetAt echoed into the message; exit 1
	//   "auth_error"         — result{is_error:true, subtype:"auth_error"},
	//                          exit 2
	//   "transient_error"    — result{is_error:true, subtype:"transient"},
	//                          exit 1
	//   "crash"              — no result event; the process aborts
	//                          (exit code from CrashCode, default 139)
	Kind string `json:"kind"`

	// ResetAt (unix seconds) is echoed in the quota_exhausted message.
	// Zero means "no reset reported" (unknown reset time).
	ResetAt int64 `json:"reset_at,omitempty"`

	// CrashCode overrides the default exit code for Kind=="crash".
	CrashCode int `json:"crash_code,omitempty"`
}

// Validate returns an error describing what's wrong with s, or nil.
// Used both by the test asserting malformed scenarios are rejected and by
// fakeclaude itself before it emits anything.
func (s *Scenario) Validate() error {
	if s.SessionID == "" {
		return errMissing("session_id")
	}
	if s.Outcome.Kind == "" {
		return errMissing("outcome.kind")
	}
	switch s.Outcome.Kind {
	case "ok", "quota_exhausted", "auth_error", "transient_error", "crash":
	default:
		return errInvalidOutcome(s.Outcome.Kind)
	}
	for i, e := range s.Events {
		switch e.Kind {
		case "assistant_text":
			if e.Text == "" {
				return errEventField(i, "text")
			}
		case "tool_use":
			if e.ToolName == "" {
				return errEventField(i, "tool_name")
			}
		case "tool_result":
			// echoed back into the stream; no required fields in this
			// minimal shape beyond kind.
		case "sleep_ms":
			if e.SleepMs <= 0 {
				return errEventField(i, "sleep_ms")
			}
		case "crash":
			// CrashCode is optional; zero defaults to 139 in the fake.
		default:
			return errEventKind(i, e.Kind)
		}
	}
	return nil
}
