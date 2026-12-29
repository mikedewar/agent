package quarantinecheck

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Call is one quarantine.Quarantine(...) call site found by Scan.
type Call struct {
	File     string
	Line     int
	Issue    string
	Deadline string
}

// deadlineLayout is the ISO date form Quarantine accepts.
const deadlineLayout = "2006-01-02"

// quarantinePkgPath is the import path of the runtime helper. A call
// site counts only if the file imports this exact path, under any
// alias (including the default name "quarantine").
const quarantinePkgPath = "github.com/mikedewar/agent/internal/testkit/quarantine"

// Scan walks root for .go files, parses them, and returns every call
// to quarantine.Quarantine(tb, "#issue", "YYYY-MM-DD"). A malformed
// deadline string is a hard error.
func Scan(root string) ([]Call, error) {
	var out []Call
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			n := d.Name()
			if n == ".git" || n == "vendor" || n == "node_modules" {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") {
			return nil
		}
		file, err := parser.ParseFile(fset, p, nil, parser.SkipObjectResolution)
		if err != nil {
			// Non-Go-source or syntactically invalid files are
			// surfaced — a broken build would mask quarantines
			// otherwise.
			return fmt.Errorf("parse %s: %w", p, err)
		}
		alias := quarantineAlias(file)
		if alias == "" {
			return nil
		}
		var scanErr error
		ast.Inspect(file, func(n ast.Node) bool {
			if scanErr != nil {
				return false
			}
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			id, ok := sel.X.(*ast.Ident)
			if !ok || id.Name != alias || sel.Sel.Name != "Quarantine" {
				return true
			}
			if len(call.Args) != 3 {
				return true
			}
			issue, ok1 := stringLit(call.Args[1])
			deadline, ok2 := stringLit(call.Args[2])
			if !ok1 || !ok2 {
				return true
			}
			if _, err := time.Parse(deadlineLayout, deadline); err != nil {
				pos := fset.Position(call.Pos())
				scanErr = fmt.Errorf("%s:%d: bad deadline %q (want YYYY-MM-DD): %w", pos.Filename, pos.Line, deadline, err)
				return false
			}
			pos := fset.Position(call.Pos())
			out = append(out, Call{
				File:     pos.Filename,
				Line:     pos.Line,
				Issue:    issue,
				Deadline: deadline,
			})
			return true
		})
		return scanErr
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

// quarantineAlias returns the local name under which quarantinePkgPath
// is imported, or "" if the file doesn't import it.
func quarantineAlias(f *ast.File) string {
	for _, imp := range f.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil || path != quarantinePkgPath {
			continue
		}
		if imp.Name != nil {
			return imp.Name.Name
		}
		return "quarantine"
	}
	return ""
}

func stringLit(e ast.Expr) (string, bool) {
	bl, ok := e.(*ast.BasicLit)
	if !ok || bl.Kind != token.STRING {
		return "", false
	}
	v, err := strconv.Unquote(bl.Value)
	if err != nil {
		return "", false
	}
	return v, true
}

// StaleOn returns every call whose Deadline is on or before today. The
// deadline date itself counts as stale: a quarantine must have landed
// a fix before the deadline day begins.
func StaleOn(calls []Call, today time.Time) []Call {
	today = time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, today.Location())
	var out []Call
	for _, c := range calls {
		d, err := time.Parse(deadlineLayout, c.Deadline)
		if err != nil {
			continue
		}
		if !d.After(today) {
			out = append(out, c)
		}
	}
	return out
}
