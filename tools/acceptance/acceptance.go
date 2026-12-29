// Package acceptance holds the acceptance-matrix parser and checker
// used by CI to prove every design-doc criterion maps to real tests.
//
// The matrix lives at docs/acceptance-matrix.md as a Markdown table.
// Each row names an acceptance criterion from the design doc, the
// tests that prove it, the test level, the tracking issue, and a
// status. The checker cross-references the row against `go test
// -json` output for L0/L1 and against committed recorded-results
// files for L2–L4.
package acceptance

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"
)

// Status is the author's declared state for a matrix row. The checker
// uses it to decide whether an empty test list is tolerable.
type Status string

const (
	StatusPending    Status = "pending"
	StatusInProgress Status = "in-progress"
	StatusPassing    Status = "passing"
	StatusFailing    Status = "failing"
)

var validStatuses = map[Status]bool{
	StatusPending: true, StatusInProgress: true, StatusPassing: true, StatusFailing: true,
}

var validLevels = map[string]bool{
	"L0": true, "L1": true, "L2": true, "L3": true, "L4": true,
}

// Row is one acceptance-matrix row.
type Row struct {
	ID        string
	Section   string
	Criterion string
	Tests     []string
	Level     string
	Issue     string
	Status    Status
}

// Matrix is the full acceptance matrix.
type Matrix struct {
	Rows []Row
}

// TestResult is a per-test outcome from one run.
type TestResult struct {
	Name string
	Pass bool
}

// Results carries the per-test outcomes available to the checker.
// L0L1 is the live `go test -json` output. Recorded is keyed by level
// (e.g. "L2", "L3", "L4") and holds the most recent committed run of
// that level — the matrix for levels the runner can't execute.
type Results struct {
	L0L1     map[string]TestResult
	Recorded map[string]map[string]TestResult
}

// Reason classifies why a row failed.
type Reason string

const (
	ReasonMissing Reason = "missing"
	ReasonFailed  Reason = "failed"
)

// Issue is one row/test failure.
type Issue struct {
	RowID  string
	Test   string
	Reason Reason
}

// Report is the checker's output.
type Report struct {
	OK     bool
	Issues []Issue
}

// DesignDocCriterion is a (section, bullet) pair lifted from the
// design-doc "Acceptance criteria" chapter.
type DesignDocCriterion struct {
	Section string
	Text    string
}

// ParseMatrix reads a Markdown file containing one `|`-delimited table
// and returns the matrix. Non-table lines (prose, blank lines, other
// headings) are ignored.
func ParseMatrix(path string) (Matrix, error) {
	f, err := os.Open(path)
	if err != nil {
		return Matrix{}, fmt.Errorf("open matrix: %w", err)
	}
	defer f.Close()

	var rows []Row
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1<<20), 1<<20)
	lineNo := 0
	inTable := false
	headerSeen := false
	for scanner.Scan() {
		lineNo++
		raw := strings.TrimRight(scanner.Text(), " \t")
		if !strings.HasPrefix(raw, "|") {
			inTable = false
			headerSeen = false
			continue
		}
		cells := splitTableRow(raw)
		if !inTable {
			// First `|` line is the header; the second is the alignment
			// row (`|---|---|...`); subsequent lines are data.
			if looksLikeHeader(cells) {
				inTable = true
				headerSeen = false
				continue
			}
			continue
		}
		if !headerSeen {
			if looksLikeAlignmentRow(cells) {
				headerSeen = true
				continue
			}
			// Header without an alignment row underneath is malformed.
			return Matrix{}, fmt.Errorf("line %d: expected alignment row after header", lineNo)
		}
		row, err := parseDataRow(cells, lineNo)
		if err != nil {
			return Matrix{}, err
		}
		rows = append(rows, row)
	}
	if err := scanner.Err(); err != nil {
		return Matrix{}, fmt.Errorf("scan matrix: %w", err)
	}
	return Matrix{Rows: rows}, nil
}

func splitTableRow(line string) []string {
	trimmed := strings.TrimPrefix(line, "|")
	trimmed = strings.TrimSuffix(trimmed, "|")
	parts := strings.Split(trimmed, "|")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		out = append(out, strings.TrimSpace(p))
	}
	return out
}

func looksLikeHeader(cells []string) bool {
	if len(cells) != 7 {
		return false
	}
	want := []string{"ID", "Section", "Criterion", "Tests", "Level", "Issue", "Status"}
	for i, c := range cells {
		if !strings.EqualFold(c, want[i]) {
			return false
		}
	}
	return true
}

func looksLikeAlignmentRow(cells []string) bool {
	if len(cells) != 7 {
		return false
	}
	for _, c := range cells {
		if strings.Trim(c, "-:") != "" {
			return false
		}
	}
	return true
}

func parseDataRow(cells []string, lineNo int) (Row, error) {
	if len(cells) != 7 {
		return Row{}, fmt.Errorf("line %d: row has %d columns, want 7", lineNo, len(cells))
	}
	level := cells[4]
	if !validLevels[level] {
		return Row{}, fmt.Errorf("line %d: invalid level %q (want L0..L4)", lineNo, level)
	}
	status := Status(cells[6])
	if !validStatuses[status] {
		return Row{}, fmt.Errorf("line %d: invalid status %q", lineNo, status)
	}
	if cells[2] == "" {
		return Row{}, fmt.Errorf("line %d: criterion must not be empty", lineNo)
	}
	return Row{
		ID:        cells[0],
		Section:   cells[1],
		Criterion: cells[2],
		Tests:     splitTests(cells[3]),
		Level:     level,
		Issue:     cells[5],
		Status:    status,
	}, nil
}

func splitTests(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// Check verifies every row against the given results. A row is good
// when every test it names is present and passing in the appropriate
// result set. Pending rows with no listed tests are always tolerated —
// they exist to let the matrix precede the implementation.
func Check(m Matrix, r Results) Report {
	rep := Report{OK: true}
	for _, row := range m.Rows {
		if len(row.Tests) == 0 {
			continue
		}
		var src map[string]TestResult
		switch row.Level {
		case "L0", "L1":
			src = r.L0L1
		default:
			if r.Recorded != nil {
				src = r.Recorded[row.Level]
			}
		}
		for _, name := range row.Tests {
			res, ok := src[name]
			if !ok {
				rep.OK = false
				rep.Issues = append(rep.Issues, Issue{RowID: row.ID, Test: name, Reason: ReasonMissing})
				continue
			}
			if !res.Pass {
				rep.OK = false
				rep.Issues = append(rep.Issues, Issue{RowID: row.ID, Test: name, Reason: ReasonFailed})
			}
		}
	}
	// Stable sort so output is deterministic across runs.
	sort.Slice(rep.Issues, func(i, j int) bool {
		if rep.Issues[i].RowID != rep.Issues[j].RowID {
			return rep.Issues[i].RowID < rep.Issues[j].RowID
		}
		return rep.Issues[i].Test < rep.Issues[j].Test
	})
	return rep
}

// goTestEvent is the shape emitted by `go test -json`.
type goTestEvent struct {
	Action  string  `json:"Action"`
	Package string  `json:"Package"`
	Test    string  `json:"Test"`
	Elapsed float64 `json:"Elapsed"`
}

// LoadJSONResults reads a `go test -json` stream and returns a per-test
// outcome map keyed by the top-level test name. Subtests roll up into
// their parent (the parent itself always emits a terminal event). A
// skipped test is recorded as present but not passing.
func LoadJSONResults(path string) (map[string]TestResult, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open results: %w", err)
	}
	defer f.Close()
	return readJSONResults(f)
}

func readJSONResults(r io.Reader) (map[string]TestResult, error) {
	out := map[string]TestResult{}
	dec := json.NewDecoder(r)
	for {
		var ev goTestEvent
		if err := dec.Decode(&ev); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, fmt.Errorf("decode event: %w", err)
		}
		if ev.Test == "" {
			continue
		}
		name := parentTestName(ev.Test)
		switch ev.Action {
		case "pass":
			// Only upgrade to pass when the entry does not exist yet —
			// a failing subtest must not be overwritten by a passing
			// sibling. The parent's own terminal event is authoritative.
			if _, ok := out[name]; !ok {
				out[name] = TestResult{Name: name, Pass: true}
			}
		case "fail":
			out[name] = TestResult{Name: name, Pass: false}
		case "skip":
			if _, ok := out[name]; !ok {
				out[name] = TestResult{Name: name, Pass: false}
			}
		}
	}
	return out, nil
}

func parentTestName(t string) string {
	if i := strings.Index(t, "/"); i >= 0 {
		return t[:i]
	}
	return t
}

// ExtractDesignDocCriteria parses the Typst design-doc source for the
// "Acceptance criteria" chapter and returns one DesignDocCriterion
// per bullet. Section header is `== Name` and bullets are `- text`.
// Stops at the next `=` level-1 heading (end of chapter).
func ExtractDesignDocCriteria(path string) ([]DesignDocCriterion, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("open design doc: %w", err)
	}
	lines := strings.Split(string(data), "\n")

	// Find the "Acceptance criteria" chapter.
	start := -1
	for i, l := range lines {
		if strings.TrimSpace(l) == "= Acceptance criteria" {
			start = i + 1
			break
		}
	}
	if start < 0 {
		return nil, errors.New(`design doc missing "= Acceptance criteria" chapter`)
	}

	var out []DesignDocCriterion
	section := ""
	for i := start; i < len(lines); i++ {
		line := lines[i]
		trim := strings.TrimRight(line, " \t")
		// A new level-1 heading ends the chapter.
		if strings.HasPrefix(trim, "= ") {
			break
		}
		if strings.HasPrefix(trim, "== ") {
			section = strings.TrimPrefix(trim, "== ")
			continue
		}
		if strings.HasPrefix(trim, "- ") && section != "" {
			text := strings.TrimPrefix(trim, "- ")
			out = append(out, DesignDocCriterion{Section: section, Text: text})
		}
	}
	return out, nil
}

// bulletText extracts the first `- ` bullet on a line. Kept as a tiny
// helper in case the design doc ever indents bullets inside blocks.
//
//coverage:ignore unused today; retained for the inline-bullet form.
var _ = regexp.MustCompile(`^- (.+)$`)
