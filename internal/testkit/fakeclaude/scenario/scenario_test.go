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
