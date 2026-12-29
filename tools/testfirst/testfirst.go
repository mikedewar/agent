package testfirst

import (
	"bufio"
	"io"
	"path"
	"sort"
	"strings"
)

// ChangedFile is one entry from `git diff --name-status base...head`.
// Status is a single letter: A/M/D. Renames (R100 etc.) are split by
// ParseGitDiff into a D of the old path and an A of the new path.
type ChangedFile struct {
	Path   string
	Status string // "A" | "M" | "D"
}

// Options modifies Classify's behaviour.
type Options struct {
	// Labels are the PR labels. The gate is bypassed when
	// "no-test-needed" is present.
	Labels []string
}

// Verdict is the result of a gate check.
type Verdict struct {
	OK bool
	// Bypassed is true when the gate skipped because of a PR label.
	Bypassed bool
	// MissingTests is the set of packages that changed production
	// code without a paired _test.go change. Sorted for stable output.
	MissingTests []string
}

// Classify walks the diff and returns a Verdict. See the package doc
// for the invariant it enforces.
func Classify(files []ChangedFile, opts Options) Verdict {
	for _, l := range opts.Labels {
		if l == "no-test-needed" {
			return Verdict{OK: true, Bypassed: true}
		}
	}

	prodPkgs := map[string]bool{}
	testPkgs := map[string]bool{}
	for _, f := range files {
		if !strings.HasSuffix(f.Path, ".go") {
			continue
		}
		if isExempt(f.Path) {
			continue
		}
		pkg := path.Dir(f.Path)
		if strings.HasSuffix(f.Path, "_test.go") {
			testPkgs[pkg] = true
			continue
		}
		prodPkgs[pkg] = true
	}

	var missing []string
	for pkg := range prodPkgs {
		if !testPkgs[pkg] {
			missing = append(missing, pkg)
		}
	}
	sort.Strings(missing)
	return Verdict{OK: len(missing) == 0, MissingTests: missing}
}

// isExempt reports whether a .go file sits in a path that shouldn't
// be held to the test-first invariant: generated code, cmd/* wiring
// (capped at 30 lines of non-test logic by the broader spec), or
// vendored code.
func isExempt(p string) bool {
	// Generated code.
	if strings.HasSuffix(p, ".pb.go") || strings.HasSuffix(p, "_gen.go") || strings.HasSuffix(p, ".generated.go") {
		return true
	}
	if strings.Contains(p, "/mock_") || strings.HasPrefix(path.Base(p), "mock_") {
		return true
	}
	// Wiring and vendored trees.
	if strings.HasPrefix(p, "cmd/") || strings.Contains(p, "/cmd/") {
		return true
	}
	if strings.HasPrefix(p, "vendor/") {
		return true
	}
	return false
}

// ParseGitDiff reads `git diff --name-status` output and returns the
// changed files. Rename lines of the form `R<score>\t<old>\t<new>` are
// decomposed into a delete of the old path and an add of the new one
// so the pairing check treats them as independent movements.
func ParseGitDiff(r io.Reader) ([]ChangedFile, error) {
	var out []ChangedFile
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 1<<16), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) < 2 {
			continue
		}
		status := fields[0]
		switch {
		case strings.HasPrefix(status, "R") && len(fields) >= 3:
			out = append(out,
				ChangedFile{Path: fields[1], Status: "D"},
				ChangedFile{Path: fields[2], Status: "A"})
		case strings.HasPrefix(status, "C") && len(fields) >= 3:
			// Copy: the new path is effectively an add.
			out = append(out, ChangedFile{Path: fields[2], Status: "A"})
		default:
			out = append(out, ChangedFile{Path: fields[1], Status: status})
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
