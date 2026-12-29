package quarantinecheck_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mikedewar/agent/tools/quarantinecheck"
)

// TestScan_FindsQuarantineCalls walks a tiny source tree and returns
// every quarantine.Quarantine(t, "#N", "YYYY-MM-DD") call site with
// its issue and deadline.
func TestScan_FindsQuarantineCalls(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		"pkg/a_test.go": `package pkg

import (
	"testing"

	"github.com/mikedewar/agent/internal/testkit/quarantine"
)

func TestFlaky(t *testing.T) {
	quarantine.Quarantine(t, "#42", "2027-01-15")
}
`,
		"pkg/b_test.go": `package pkg

import (
	"testing"

	q "github.com/mikedewar/agent/internal/testkit/quarantine"
)

func TestOther(t *testing.T) {
	q.Quarantine(t, "#99", "2027-02-01")
}
`,
	})
	calls, err := quarantinecheck.Scan(dir)
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if len(calls) != 2 {
		t.Fatalf("Scan returned %d calls, want 2: %+v", len(calls), calls)
	}
	byIssue := map[string]quarantinecheck.Call{}
	for _, c := range calls {
		byIssue[c.Issue] = c
	}
	if got := byIssue["#42"].Deadline; got != "2027-01-15" {
		t.Errorf("#42 deadline = %q, want 2027-01-15", got)
	}
	if got := byIssue["#99"].Deadline; got != "2027-02-01" {
		t.Errorf("#99 deadline = %q, want 2027-02-01", got)
	}
}

// TestCheck_FailsPastDeadline fails the check if any quarantined test
// has a deadline before (or equal to) the reference date.
func TestQuarantine_ExpiredFailsCI(t *testing.T) {
	t.Parallel()
	today, _ := time.Parse("2006-01-02", "2027-01-20")
	calls := []quarantinecheck.Call{
		{File: "pkg/a_test.go", Line: 10, Issue: "#42", Deadline: "2027-01-15"},
		{File: "pkg/b_test.go", Line: 10, Issue: "#99", Deadline: "2027-02-01"},
	}
	stale := quarantinecheck.StaleOn(calls, today)
	if len(stale) != 1 {
		t.Fatalf("StaleOn returned %d, want 1: %+v", len(stale), stale)
	}
	if stale[0].Issue != "#42" {
		t.Errorf("stale[0].Issue = %q, want #42", stale[0].Issue)
	}
}

// TestCheck_PassesAllFuture passes when every deadline is strictly in
// the future (later than the reference date).
func TestCheck_PassesAllFuture(t *testing.T) {
	t.Parallel()
	today, _ := time.Parse("2006-01-02", "2027-01-01")
	calls := []quarantinecheck.Call{
		{Issue: "#42", Deadline: "2027-01-15"},
		{Issue: "#99", Deadline: "2027-02-01"},
	}
	if stale := quarantinecheck.StaleOn(calls, today); len(stale) != 0 {
		t.Fatalf("StaleOn = %+v, want empty", stale)
	}
}

// TestCheck_DeadlineOnTodayIsStale guards the boundary: a deadline of
// today is treated as expired because the budget is "at most N days"
// — the date itself is the last allowed check-in day.
func TestCheck_DeadlineOnTodayIsStale(t *testing.T) {
	t.Parallel()
	today, _ := time.Parse("2006-01-02", "2027-01-15")
	calls := []quarantinecheck.Call{{Issue: "#42", Deadline: "2027-01-15"}}
	stale := quarantinecheck.StaleOn(calls, today)
	if len(stale) != 1 {
		t.Fatalf("StaleOn = %+v, want 1 stale on today", stale)
	}
}

// TestScan_BadDeadlineReturnsError makes a malformed deadline (not
// YYYY-MM-DD) a hard error rather than being silently dropped.
func TestScan_BadDeadlineReturnsError(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		"pkg/a_test.go": `package pkg

import (
	"testing"

	"github.com/mikedewar/agent/internal/testkit/quarantine"
)

func TestFlaky(t *testing.T) {
	quarantine.Quarantine(t, "#42", "nextweek")
}
`,
	})
	_, err := quarantinecheck.Scan(dir)
	if err == nil || !strings.Contains(err.Error(), "deadline") {
		t.Fatalf("Scan = %v, want error mentioning deadline", err)
	}
}

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for p, body := range files {
		full := filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", full, err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}
}
