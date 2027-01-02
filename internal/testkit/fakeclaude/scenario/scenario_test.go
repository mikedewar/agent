package scenario_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/mikedewar/agent/internal/testkit/fakeclaude/scenario"
)

// TestFakeClaude_RejectsMalformedScenario walks a table of broken inputs and
// asserts each is rejected by Validate with a useful message.
func TestFakeClaude_RejectsMalformedScenario(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		raw  string
		want string // substring expected in the error
	}{
		{
			name: "missing session_id",
			raw:  `{"outcome":{"kind":"ok"}}`,
			want: "session_id",
		},
		{
			name: "missing outcome",
			raw:  `{"session_id":"s1"}`,
			want: "outcome.kind",
		},
		{
			name: "unknown outcome kind",
			raw:  `{"session_id":"s1","outcome":{"kind":"explode"}}`,
			want: "explode",
		},
		{
			name: "unknown event kind",
			raw:  `{"session_id":"s1","outcome":{"kind":"ok"},"events":[{"kind":"whistle"}]}`,
			want: "whistle",
		},
		{
			name: "assistant_text with empty text",
			raw:  `{"session_id":"s1","outcome":{"kind":"ok"},"events":[{"kind":"assistant_text"}]}`,
			want: `events[0] missing required field "text"`,
		},
		{
			name: "tool_use with no tool_name",
			raw:  `{"session_id":"s1","outcome":{"kind":"ok"},"events":[{"kind":"tool_use"}]}`,
			want: `events[0] missing required field "tool_name"`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var s scenario.Scenario
			if err := json.Unmarshal([]byte(tc.raw), &s); err != nil {
				t.Fatalf("test input should unmarshal: %v", err)
			}
			err := s.Validate()
			if err == nil {
				t.Fatalf("expected validation error, got nil")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q should mention %q", err.Error(), tc.want)
			}
		})
	}
}

// TestScenario_InitToolsAndNoInitRoundTrip checks the two optional fields
// used by the claudecode adapter self-test — both must survive a JSON
// round-trip and pass Validate when the rest of the scenario is valid.
func TestScenario_InitToolsAndNoInitRoundTrip(t *testing.T) {
	t.Parallel()

	raw := `{
		"session_id": "s1",
		"outcome": {"kind": "ok"},
		"events": [{"kind": "assistant_text", "text": "hi"}],
		"init_tools": ["Bash", "Read"],
		"no_init": true
	}`

	var s scenario.Scenario
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(s.InitTools) != 2 || s.InitTools[0] != "Bash" || s.InitTools[1] != "Read" {
		t.Errorf("InitTools = %v, want [Bash Read]", s.InitTools)
	}
	if !s.NoInit {
		t.Error("NoInit = false, want true")
	}
	if err := s.Validate(); err != nil {
		t.Errorf("Validate: %v", err)
	}

	// Marshal back and re-parse: both fields must still survive.
	buf, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var round scenario.Scenario
	if err := json.Unmarshal(buf, &round); err != nil {
		t.Fatalf("round-trip unmarshal: %v", err)
	}
	if !round.NoInit || len(round.InitTools) != 2 {
		t.Errorf("round-trip dropped fields: NoInit=%v InitTools=%v", round.NoInit, round.InitTools)
	}

	// Default: both absent means the zero values (backwards compatible).
	var bare scenario.Scenario
	if err := json.Unmarshal([]byte(`{"session_id":"s","outcome":{"kind":"ok"}}`), &bare); err != nil {
		t.Fatalf("bare unmarshal: %v", err)
	}
	if bare.NoInit || len(bare.InitTools) != 0 {
		t.Errorf("bare scenario: NoInit=%v InitTools=%v, want false/empty", bare.NoInit, bare.InitTools)
	}
}
