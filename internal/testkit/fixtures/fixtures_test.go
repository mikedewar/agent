package fixtures_test

import (
	"strings"
	"testing"

	"github.com/mikedewar/agent/internal/testkit/fixtures"
)

// TestFixtures_LoadByCLIVersion confirms the loader can read a fixture by
// (cliVersion, name), returns the raw JSONL and parsed events in order, and
// returns a useful error for an unknown fixture.
func TestFixtures_LoadByCLIVersion(t *testing.T) {
	t.Parallel()

	t.Run("loads known fixture", func(t *testing.T) {
		t.Parallel()
		f, err := fixtures.Load("2.1.220", "say-hi")
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if f.CLIVersion != "2.1.220" {
			t.Errorf("CLIVersion=%q, want 2.1.220", f.CLIVersion)
		}
		if len(f.Events) == 0 {
			t.Fatal("no events parsed")
		}
		if typ, _ := f.Events[0]["type"].(string); typ != "system" {
			t.Errorf("first event type=%q, want system", typ)
		}
	})

	t.Run("unknown fixture errors clearly", func(t *testing.T) {
		t.Parallel()
		_, err := fixtures.Load("2.1.220", "does-not-exist")
		if err == nil {
			t.Fatal("expected error for unknown fixture")
		}
		if !strings.Contains(err.Error(), "does-not-exist") {
			t.Errorf("error should name the missing fixture: %v", err)
		}
	})
}
