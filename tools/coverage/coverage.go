// Package coverage computes per-package statement coverage from a
// `go test -coverprofile` file, enforces global and per-package minima
// (plus a ratchet against a stored baseline), and counts the
// `//coverage:ignore` exemptions.
//
// The spec lives in plan/testing-strategy.md § Coverage.
package coverage

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// PackageCoverage is the covered/total-statement count for one Go package.
type PackageCoverage struct {
	Package    string  `json:"package"`
	Statements int     `json:"statements"`
	Covered    int     `json:"covered"`
	Percent    float64 `json:"percent"`
}

// Report is the parsed coverage profile grouped by package.
type Report struct {
	Packages []PackageCoverage `json:"packages"`
	Total    PackageCoverage   `json:"total"`
}

// Baseline is the ratchet record. Per-package and total coverage may
// not drop below the stored values.
type Baseline struct {
	Packages map[string]float64 `json:"packages"`
	Total    float64            `json:"total"`
}

// Thresholds pin the minimum percentage allowed for the whole module and
// each category of package.
type Thresholds struct {
	Total           float64            // module total
	SafetyCritical  float64            // for packages in SafetyCritical
	Testkit         float64            // internal/testkit/...
	Other           float64            // everything else
	SafetyPackages  []string           // safety-critical package suffixes (import-path suffix match)
	ExemptPackages  []string           // packages skipped entirely (e.g. cmd/*/main.go wiring)
	PackageOverride map[string]float64 // explicit per-package minima (exact match)
}

// Default returns the thresholds specified in plan/testing-strategy.md.
func Default() Thresholds {
	return Thresholds{
		Total:          90,
		SafetyCritical: 95,
		Testkit:        80,
		Other:          85,
		SafetyPackages: []string{
			"/internal/tools",
			"/internal/mcpshim",
			"/internal/session",
			"/internal/bus",
			"/internal/quota",
			"/internal/shacl",
			"/internal/worldmodel",
			"/internal/scheduler",
			"/internal/api",
			"/internal/admin",
		},
		ExemptPackages: []string{
			"/cmd/",
			"/tools/lint/clocklint/cmd/",
			"/tools/coverage/cmd/",
			"/tools/recordfixtures/cmd/",
			"/tools/canary/cmd/",
			"/tools/nightly/cmd/",
			"/tools/acceptance",
			"/internal/testkit/fakeclaude/cmd/",
		},
	}
}

// Parse reads a Go coverage profile (the "mode:" header form emitted by
// `go test -coverprofile`) from r and returns a Report. Empty packages
// (no statements) are dropped — zero-statement packages don't carry a
// meaningful percentage.
func Parse(r io.Reader) (*Report, error) {
	type agg struct{ covered, total int }
	byPkg := map[string]*agg{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 1<<20), 1<<24)
	first := true
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if first {
			first = false
			if !strings.HasPrefix(line, "mode:") {
				return nil, fmt.Errorf("coverage: missing mode header; got %q", line)
			}
			continue
		}
		// file.go:startLine.col,endLine.col numStatements count
		fields := strings.Fields(line)
		if len(fields) != 3 {
			return nil, fmt.Errorf("coverage: bad profile line %q", line)
		}
		colon := strings.IndexByte(fields[0], ':')
		if colon < 0 {
			return nil, fmt.Errorf("coverage: bad profile line %q", line)
		}
		pkg := importPathOf(fields[0][:colon])
		n, err := strconv.Atoi(fields[1])
		if err != nil {
			return nil, fmt.Errorf("coverage: bad statement count on %q: %w", line, err)
		}
		c, err := strconv.Atoi(fields[2])
		if err != nil {
			return nil, fmt.Errorf("coverage: bad count on %q: %w", line, err)
		}
		a, ok := byPkg[pkg]
		if !ok {
			a = &agg{}
			byPkg[pkg] = a
		}
		a.total += n
		if c > 0 {
			a.covered += n
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	rep := &Report{}
	pkgs := make([]string, 0, len(byPkg))
	for p := range byPkg {
		pkgs = append(pkgs, p)
	}
	sort.Strings(pkgs)
	var totalN, totalC int
	for _, p := range pkgs {
		a := byPkg[p]
		if a.total == 0 {
			continue
		}
		rep.Packages = append(rep.Packages, PackageCoverage{
			Package:    p,
			Statements: a.total,
			Covered:    a.covered,
			Percent:    pct(a.covered, a.total),
		})
		totalN += a.total
		totalC += a.covered
	}
	rep.Total = PackageCoverage{Package: "TOTAL", Statements: totalN, Covered: totalC, Percent: pct(totalC, totalN)}
	return rep, nil
}

func importPathOf(coverFile string) string {
	// Coverage profiles use import paths as the file prefix (e.g.
	// "github.com/mikedewar/agent/internal/foo/bar.go"). The package
	// is the directory.
	if i := strings.LastIndexByte(coverFile, '/'); i >= 0 {
		return coverFile[:i]
	}
	return coverFile
}

func pct(c, n int) float64 {
	if n == 0 {
		return 0
	}
	return 100 * float64(c) / float64(n)
}

// MinFor returns the minimum coverage percentage a package must meet
// given the thresholds. Safety-critical matches override testkit which
// overrides the default "other" rule.
func (t Thresholds) MinFor(pkg string) float64 {
	if v, ok := t.PackageOverride[pkg]; ok {
		return v
	}
	for _, suf := range t.SafetyPackages {
		if hasInternalSuffix(pkg, suf) {
			return t.SafetyCritical
		}
	}
	if strings.Contains(pkg, "/internal/testkit") {
		return t.Testkit
	}
	return t.Other
}

// IsExempt reports whether the package is excluded from the gate
// entirely (for example cmd/* wiring under the 30-line cap).
func (t Thresholds) IsExempt(pkg string) bool {
	for _, p := range t.ExemptPackages {
		if strings.Contains(pkg, p) {
			return true
		}
	}
	return false
}

func hasInternalSuffix(pkg, suf string) bool {
	// Allow either an exact match of the suffix or the suffix as a
	// directory prefix for sub-packages.
	return strings.HasSuffix(pkg, suf) || strings.Contains(pkg, suf+"/")
}

// Violation is one failed check against the thresholds or baseline.
type Violation struct {
	Package string  // "" for the total row
	Kind    string  // "below-threshold" | "baseline-regression"
	Percent float64 // observed
	Want    float64 // threshold or baseline value
}

// Check returns every violation of the gate (thresholds + ratchet).
// base is optional; pass nil to skip the ratchet. The total row is
// checked against both Thresholds.Total and base.Total.
func Check(r *Report, t Thresholds, base *Baseline) []Violation {
	var out []Violation
	for _, p := range r.Packages {
		if t.IsExempt(p.Package) {
			continue
		}
		min := t.MinFor(p.Package)
		if p.Percent < min {
			out = append(out, Violation{Package: p.Package, Kind: "below-threshold", Percent: p.Percent, Want: min})
		}
		if base != nil {
			if prev, ok := base.Packages[p.Package]; ok && p.Percent+epsilon < prev {
				out = append(out, Violation{Package: p.Package, Kind: "baseline-regression", Percent: p.Percent, Want: prev})
			}
		}
	}
	if r.Total.Statements > 0 && r.Total.Percent < t.Total {
		out = append(out, Violation{Package: "TOTAL", Kind: "below-threshold", Percent: r.Total.Percent, Want: t.Total})
	}
	if base != nil && r.Total.Percent+epsilon < base.Total {
		out = append(out, Violation{Package: "TOTAL", Kind: "baseline-regression", Percent: r.Total.Percent, Want: base.Total})
	}
	return out
}

// epsilon allows a small drift between two runs so the ratchet doesn't
// flap on noise-level fractions of a percent (shuffle ordering,
// goroutine scheduling in -race builds).
const epsilon = 0.5

// NewBaseline builds a Baseline from a Report. Exempt packages are
// excluded so re-running with a new exemption doesn't pollute the file.
func NewBaseline(r *Report, t Thresholds) *Baseline {
	b := &Baseline{Packages: map[string]float64{}}
	for _, p := range r.Packages {
		if t.IsExempt(p.Package) {
			continue
		}
		b.Packages[p.Package] = p.Percent
	}
	b.Total = r.Total.Percent
	return b
}

// LoadBaseline reads a baseline JSON file. A missing file returns a
// zero baseline (no ratchet effect) rather than an error, so a fresh
// repo can bootstrap.
func LoadBaseline(path string) (*Baseline, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return &Baseline{Packages: map[string]float64{}}, nil
		}
		return nil, err
	}
	var bl Baseline
	if err := json.Unmarshal(b, &bl); err != nil {
		return nil, err
	}
	if bl.Packages == nil {
		bl.Packages = map[string]float64{}
	}
	return &bl, nil
}

// WriteBaseline serialises a baseline to a JSON file (0644).
// encoding/json emits map keys sorted lexically so the on-disk form
// is deterministic without a manual round-trip.
func WriteBaseline(path string, b *Baseline) error {
	buf, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	buf = append(buf, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, buf, 0o644)
}

// IgnoreMarker is the leading comment token that exempts one or more
// statements from the coverage gate.
const IgnoreMarker = "//coverage:ignore"

// IgnoreRecord notes one //coverage:ignore occurrence.
type IgnoreRecord struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Reason string `json:"reason"`
}

// CountIgnores walks root and returns every //coverage:ignore marker
// found in .go files (test files included — they can mark intentional
// exemptions too). Any marker missing a reason is reported with Reason
// == "" so the caller can flag it.
func CountIgnores(root string) ([]IgnoreRecord, error) {
	var out []IgnoreRecord
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			// Skip VCS / build artifacts and vendored code.
			if name == ".git" || name == "vendor" || name == "node_modules" {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") {
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 1<<16), 1<<20)
		lineNo := 0
		for sc.Scan() {
			lineNo++
			line := sc.Text()
			idx := strings.Index(line, IgnoreMarker)
			if idx < 0 {
				continue
			}
			rest := strings.TrimSpace(line[idx+len(IgnoreMarker):])
			out = append(out, IgnoreRecord{File: p, Line: lineNo, Reason: rest})
		}
		if err := sc.Err(); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].File != out[j].File {
			return out[i].File < out[j].File
		}
		return out[i].Line < out[j].Line
	})
	return out, nil
}
