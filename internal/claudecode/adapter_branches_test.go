package claudecode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/mikedewar/agent/internal/clock"
	fakeclock "github.com/mikedewar/agent/internal/testkit/clock"
	"github.com/mikedewar/agent/internal/testkit/fakeclaude"
	"github.com/mikedewar/agent/internal/testkit/fakeclaude/scenario/dsl"
)

func bytesReader(b []byte) io.Reader { return bytes.NewReader(b) }

// TestNewAdapter_DefaultsFromEmptyFields covers the small conveniences in
// NewAdapter: empty CLIVersion → first supported, empty BinaryPath → "claude".
func TestNewAdapter_DefaultsFromEmptyFields(t *testing.T) {
	t.Parallel()
	ad := NewAdapter(AdapterConfig{
		Clock:     clock.System(),
		ConfigDir: t.TempDir(),
	})
	if ad.cfg.CLIVersion != SupportedCLIVersions[0] {
		t.Errorf("default CLIVersion = %q, want %q", ad.cfg.CLIVersion, SupportedCLIVersions[0])
	}
	if ad.cfg.BinaryPath != "claude" {
		t.Errorf("default BinaryPath = %q, want %q", ad.cfg.BinaryPath, "claude")
	}
}

// TestTurn_BuildArgsError surfaces a bad CLI version as the error return.
func TestTurn_BuildArgsError(t *testing.T) {
	t.Parallel()
	ad := NewAdapter(AdapterConfig{
		CLIVersion: "99.0.0",
		Clock:      clock.System(),
		ConfigDir:  t.TempDir(),
		BinaryPath: "/bin/true",
	})
	_, err := ad.Turn(context.Background(), TurnRequest{Prompt: "x"})
	if !errors.Is(err, ErrUnsupportedCLIVersion) {
		t.Errorf("Turn with bad version err = %v, want ErrUnsupportedCLIVersion", err)
	}
}

// TestTurn_JournalWriteErrorIsReturned covers the adapter's response when
// the journal refuses an event: the error propagates, the events decoded
// so far are still returned for debugging.
func TestTurn_JournalWriteErrorIsReturned(t *testing.T) {
	binPath := fakeclaude.Build(t)

	script := dsl.New("sess-jerr").CLIVersion("2.1.220")
	script.Turn().AssistantText("one").EndOK()
	scen := script.Turns()[0]
	scenPath := writeScenario(t, scen)

	sink := &failJournal{err: errors.New("disk full")}
	ad := NewAdapter(AdapterConfig{
		CLIVersion: "2.1.220",
		Clock:      fakeclock.New(time.Unix(0, 0)),
		BinaryPath: binPath,
		ConfigDir:  t.TempDir(),
		Journal:    sink,
		ExtraEnv:   []string{"FAKECLAUDE_SCENARIO=" + scenPath},
	})

	res, err := ad.Turn(context.Background(), TurnRequest{Prompt: "go", Opts: TurnOptions{ToolsEmpty: true}})
	if err == nil {
		t.Fatal("Turn with failing journal did not error")
	}
	if len(res.Events) == 0 {
		t.Error("Turn with failing journal returned no events; partial state is lost")
	}
}

// TestSelfTest_NoInitEvent covers the branch where the scripted run returns
// events but no system/init event — this is drift and must be surfaced.
func TestSelfTest_NoInitEvent(t *testing.T) {
	binPath := fakeclaude.Build(t)

	// A scenario with no_init suppresses the system/init event entirely.
	scenPath := writeRawScenario(t, map[string]any{
		"cli_version": "2.1.220",
		"session_id":  "sess-noinit",
		"model":       "claude-test",
		"events":      []map[string]any{{"kind": "assistant_text", "text": "ok"}},
		"outcome":     map[string]any{"kind": "ok"},
		"no_init":     true,
	})

	ad := NewAdapter(AdapterConfig{
		CLIVersion: "2.1.220",
		Clock:      fakeclock.New(time.Unix(0, 0)),
		BinaryPath: binPath,
		ConfigDir:  t.TempDir(),
		ExtraEnv:   []string{"FAKECLAUDE_SCENARIO=" + scenPath},
	})

	_, err := ad.SelfTestReport(context.Background())
	if err == nil {
		t.Fatal("SelfTestReport with no init event did not error")
	}
}

// TestSelfTest_TurnError covers the path where Turn itself fails before any
// events are emitted (binary missing / BuildArgs error).
func TestSelfTest_TurnError(t *testing.T) {
	t.Parallel()
	ad := NewAdapter(AdapterConfig{
		CLIVersion: "99.0.0", // BuildArgs will reject this
		Clock:      clock.System(),
		ConfigDir:  t.TempDir(),
		BinaryPath: "/bin/true",
	})
	_, err := ad.SelfTestReport(context.Background())
	if err == nil {
		t.Fatal("SelfTestReport with unsupported CLI version did not error")
	}
}

// TestValidateStructuredOutput_ResolveError covers the resolve branch — a
// schema whose $ref cannot be resolved must fail.
func TestValidateStructuredOutput_ResolveError(t *testing.T) {
	t.Parallel()
	schema := json.RawMessage(`{"$ref":"#/definitions/missing"}`)
	if err := ValidateStructuredOutput(schema, map[string]any{}); err == nil {
		t.Error("unresolvable $ref accepted")
	}
}

// TestIsAllowListed_Coverage exercises the little helper's branches so the
// table grows consistently with allowListedEnvVars.
func TestIsAllowListed_Coverage(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		want bool
	}{
		{"HOME", true},
		{"PATH", true},
		{"CLAUDE_CONFIG_DIR", true},
		{"FAKECLAUDE_SCENARIO", true},
		{"ANTHROPIC_API_KEY", false},
		{"AWS_ACCESS_KEY_ID", false},
	}
	for _, tc := range cases {
		if got := isAllowListed(tc.name); got != tc.want {
			t.Errorf("isAllowListed(%q) = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// failJournal rejects every write — used to exercise the journal-error
// branch in Turn.
type failJournal struct{ err error }

func (f *failJournal) WriteEvent(Event) error { return f.err }

// TestClassify_QuotaTextWithPriorRateLimitEvent covers the branch where a
// non-exhausted RateLimit event is followed by a Result whose text contains
// a quota keyword — the classifier should pick the ResetAt from the earlier
// event rather than leaving it zero.
func TestClassify_QuotaTextWithPriorRateLimitEvent(t *testing.T) {
	t.Parallel()
	reset := time.Unix(1_800_000_000, 0).UTC()
	evs := []Event{
		&SystemInit{},
		&RateLimit{Status: "allowed", ResetsAt: reset},
		&Result{IsError: true, Result: "usage limit reached"},
	}
	c := ClassifyRun(evs)
	if c.Kind != ClassQuotaExhausted {
		t.Fatalf("Kind = %v, want quota_exhausted", c.Kind)
	}
	if !c.ResetAt.Equal(reset) {
		t.Errorf("ResetAt = %s, want %s from the prior rate_limit event", c.ResetAt, reset)
	}
}

// TestDecodeStreamTolerant_SkipsBlankLines exercises the empty-line branch.
func TestDecodeStreamTolerant_SkipsBlankLines(t *testing.T) {
	t.Parallel()
	in := []byte(`
{"type":"system","subtype":"init","session_id":"s1","claude_code_version":"2.1.220","cwd":"/tmp","model":"x"}

{"type":"result","subtype":"success","is_error":false,"session_id":"s1"}

`)
	evs, errs, err := DecodeStreamTolerant(bytesReader(in))
	if err != nil {
		t.Fatalf("DecodeStreamTolerant: %v", err)
	}
	if len(errs) != 0 {
		t.Errorf("unexpected per-line errs: %v", errs)
	}
	if len(evs) != 2 {
		t.Errorf("events = %d, want 2", len(evs))
	}
}
