package acceptance_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mikedewar/agent/tools/acceptance"
)

// TestMatrix_ParsesRows reads a minimal matrix file and checks that
// each row's columns land in the right field.
func TestMatrix_ParsesRows(t *testing.T) {
	t.Parallel()
	body := heredoc(`
		# Acceptance matrix

		Some preamble paragraph that must be ignored.

		| ID | Section | Criterion | Tests | Level | Issue | Status |
		|----|---------|-----------|-------|-------|-------|--------|
		| AE-1 | Agent execution | Multiple sessions execute concurrently. | TestSessionsConcurrent, TestSessionsIndependent | L1 | #31 | passing |
		| AE-2 | Agent execution | Each session has independent conversation state. | TestSessionState | L0 | #31 | pending |
		| WM-3 | World model | The journal records revisions. | TestJournalRevisions | L2 | #40 | pending |
	`)
	dir := t.TempDir()
	path := filepath.Join(dir, "acceptance-matrix.md")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	m, err := acceptance.ParseMatrix(path)
	if err != nil {
		t.Fatalf("ParseMatrix: %v", err)
	}
	if len(m.Rows) != 3 {
		t.Fatalf("Rows = %d, want 3: %+v", len(m.Rows), m.Rows)
	}
	first := m.Rows[0]
	if first.ID != "AE-1" {
		t.Errorf("Rows[0].ID = %q, want AE-1", first.ID)
	}
	if first.Section != "Agent execution" {
		t.Errorf("Rows[0].Section = %q, want Agent execution", first.Section)
	}
	if first.Criterion != "Multiple sessions execute concurrently." {
		t.Errorf("Rows[0].Criterion = %q", first.Criterion)
	}
	wantTests := []string{"TestSessionsConcurrent", "TestSessionsIndependent"}
	if !equalStrings(first.Tests, wantTests) {
		t.Errorf("Rows[0].Tests = %v, want %v", first.Tests, wantTests)
	}
	if first.Level != "L1" {
		t.Errorf("Rows[0].Level = %q, want L1", first.Level)
	}
	if first.Issue != "#31" {
		t.Errorf("Rows[0].Issue = %q, want #31", first.Issue)
	}
	if first.Status != acceptance.StatusPassing {
		t.Errorf("Rows[0].Status = %q, want passing", first.Status)
	}
}

// TestMatrix_RejectsMalformedRow rejects rows with the wrong column
// count, bad level values, or bad status values.
func TestMatrix_RejectsMalformedRow(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		body string
		want string // substring that must appear in the error
	}{
		{
			name: "wrong column count",
			body: table("| AE-1 | Agent execution | missing columns |"),
			want: "columns",
		},
		{
			name: "bad level",
			body: table("| AE-1 | Agent execution | some crit | TestX | L9 | #1 | passing |"),
			want: "level",
		},
		{
			name: "bad status",
			body: table("| AE-1 | Agent execution | some crit | TestX | L0 | #1 | ignored |"),
			want: "status",
		},
		{
			name: "empty criterion",
			body: table("| AE-1 | Agent execution |  | TestX | L0 | #1 | passing |"),
			want: "criterion",
		},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			path := writeFile(t, c.body)
			_, err := acceptance.ParseMatrix(path)
			if err == nil {
				t.Fatalf("ParseMatrix = nil error, want error containing %q", c.want)
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v, want substring %q", err, c.want)
			}
		})
	}
}

// TestMatrix_EveryDesignDocCriterionHasARow extracts criteria from the
// design-doc source and asserts the live matrix has a matching row for
// each one, keyed by the criterion text under its section header.
func TestMatrix_EveryDesignDocCriterionHasARow(t *testing.T) {
	t.Parallel()
	criteria, err := acceptance.ExtractDesignDocCriteria(filepath.Join("..", "..", "docs", "go-agent-harness-design-v1.11.typ"))
	if err != nil {
		t.Fatalf("ExtractDesignDocCriteria: %v", err)
	}
	if len(criteria) == 0 {
		t.Fatal("no criteria extracted from design doc")
	}
	m, err := acceptance.ParseMatrix(filepath.Join("..", "..", "docs", "acceptance-matrix.md"))
	if err != nil {
		t.Fatalf("ParseMatrix: %v", err)
	}
	have := map[string]bool{}
	for _, r := range m.Rows {
		have[r.Section+"\x00"+r.Criterion] = true
	}
	var missing []string
	for _, c := range criteria {
		key := c.Section + "\x00" + c.Text
		if !have[key] {
			missing = append(missing, c.Section+": "+c.Text)
		}
	}
	if len(missing) > 0 {
		t.Fatalf("design-doc criteria missing from matrix:\n  - %s", strings.Join(missing, "\n  - "))
	}
}

// --- helpers ---

func heredoc(s string) string {
	// Strip the common leading indentation from each line so test bodies
	// can use tabbed indentation without breaking table parsing.
	lines := strings.Split(s, "\n")
	// Trim the first empty line if present.
	if len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	// Find min leading-tab count.
	minTabs := -1
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		n := 0
		for n < len(l) && l[n] == '\t' {
			n++
		}
		if minTabs == -1 || n < minTabs {
			minTabs = n
		}
	}
	if minTabs <= 0 {
		return strings.Join(lines, "\n")
	}
	for i, l := range lines {
		if len(l) >= minTabs {
			lines[i] = l[minTabs:]
		}
	}
	return strings.Join(lines, "\n")
}

func table(row string) string {
	return "| ID | Section | Criterion | Tests | Level | Issue | Status |\n" +
		"|----|---------|-----------|-------|-------|-------|--------|\n" +
		row + "\n"
}

func writeFile(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "acceptance-matrix.md")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	return path
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
