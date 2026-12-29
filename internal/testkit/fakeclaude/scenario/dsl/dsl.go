// Package dsl is a fluent Go builder for fakeclaude Scenarios.
//
// Tests drive multi-turn runs by chaining Turn().AssistantText(…).ToolUse(…)
// and ending with an Outcome. Script().Turns() hands back []scenario.Scenario
// — one per turn — that the caller can then feed to a per-turn fakeclaude
// invocation. For mid-stream crashes the Crash() event kind aborts the fake
// process at that point in the event list; for timeouts the SleepMs() kind
// parks the fake long enough for the caller to prove its own timeout fires.
package dsl

import "github.com/mikedewar/agent/internal/testkit/fakeclaude/scenario"

// Script is the top-level builder. Use New to get one, add Turns, then call
// Turns() for a []scenario.Scenario or JSON() for a slice of marshalled
// bytes.
type Script struct {
	sessionID string
	model     string
	cliVer    string
	turns     []*Turn
}

// New starts a new Script bound to a session id.
func New(sessionID string) *Script { return &Script{sessionID: sessionID} }

// CLIVersion stamps the CLI version into every turn's init event.
func (s *Script) CLIVersion(v string) *Script { s.cliVer = v; return s }

// Model sets the model echoed in every init event.
func (s *Script) Model(m string) *Script { s.model = m; return s }

// Turn appends a new turn to the script and returns its builder.
func (s *Script) Turn() *Turn {
	t := &Turn{parent: s}
	s.turns = append(s.turns, t)
	return t
}

// Turns realises each Turn into a scenario.Scenario.
func (s *Script) Turns() []scenario.Scenario {
	out := make([]scenario.Scenario, 0, len(s.turns))
	for _, t := range s.turns {
		events := append([]scenario.Event(nil), t.events...)
		out = append(out, scenario.Scenario{
			CLIVersion: s.cliVer,
			SessionID:  s.sessionID,
			Model:      s.model,
			Events:     events,
			Outcome:    t.outcome,
		})
	}
	return out
}

// Turn is one turn in a Script. Each method appends an event or sets the
// outcome. Methods return *Turn for chaining; End returns the parent Script
// so callers can start another turn without a local variable.
type Turn struct {
	parent  *Script
	events  []scenario.Event
	outcome scenario.Outcome
}

// AssistantText adds an assistant_text event.
func (t *Turn) AssistantText(text string) *Turn {
	t.events = append(t.events, scenario.Event{Kind: "assistant_text", Text: text})
	return t
}

// ToolUse adds a tool_use event; the test expects this call to be
// round-tripped through the shim.
func (t *Turn) ToolUse(name string, input map[string]any) *Turn {
	t.events = append(t.events, scenario.Event{Kind: "tool_use", ToolName: name, ToolInput: input})
	return t
}

// SleepMs adds a sleep event — used by the StallTriggersTimeout tests to
// force the fake to pause past the host's turn timeout.
func (t *Turn) SleepMs(ms int) *Turn {
	t.events = append(t.events, scenario.Event{Kind: "sleep_ms", SleepMs: ms})
	return t
}

// Crash adds a mid-stream crash event: the fake aborts after this event
// with the given exit code (zero defaults to 139).
func (t *Turn) Crash(exitCode int) *Turn {
	t.events = append(t.events, scenario.Event{Kind: "crash", CrashCode: exitCode})
	return t
}

// EndOK sets the outcome to a clean exit.
func (t *Turn) EndOK() *Script {
	t.outcome = scenario.Outcome{Kind: "ok"}
	return t.parent
}

// EndQuotaExhausted sets the outcome to a quota-exhausted error, optionally
// with a reset-at unix timestamp (0 = unknown).
func (t *Turn) EndQuotaExhausted(resetAt int64) *Script {
	t.outcome = scenario.Outcome{Kind: "quota_exhausted", ResetAt: resetAt}
	return t.parent
}

// EndCrash sets the outcome to a terminal crash (no result event emitted).
func (t *Turn) EndCrash(exitCode int) *Script {
	t.outcome = scenario.Outcome{Kind: "crash", CrashCode: exitCode}
	return t.parent
}
