package canary

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
)

// ChangeKind classifies a schema-level difference between a fixture
// and a fresh recording.
type ChangeKind string

const (
	ChangeAdded       ChangeKind = "added"        // field present in fresh, not in fixture
	ChangeRemoved     ChangeKind = "removed"      // field present in fixture, not in fresh
	ChangeTypeChanged ChangeKind = "type-changed" // JSON type differs
)

// Change is one leaf-level divergence between two stream-json
// transcripts. Path uses `event[i]` for the i-th line and dotted
// JSON Pointer-ish syntax for nested objects / arrays.
type Change struct {
	Path string
	Kind ChangeKind
	// FromType and ToType are filled when Kind == ChangeTypeChanged.
	FromType string
	ToType   string
}

// Diff compares two newline-delimited JSON streams at the schema
// level. It reports:
//
//   - fields added/removed between the two
//   - fields whose JSON type (object | array | string | number |
//     bool | null) changed
//   - whole events added/removed when the line counts differ
//
// Pure value-only changes (same shape, different content) are not
// reported — the drift detector is the companion of the redactor, not
// a replacement for it.
func Diff(fixture, fresh []byte) ([]Change, error) {
	fixtureEvs, err := decodeStream(fixture)
	if err != nil {
		return nil, fmt.Errorf("fixture: %w", err)
	}
	freshEvs, err := decodeStream(fresh)
	if err != nil {
		return nil, fmt.Errorf("fresh: %w", err)
	}

	var out []Change
	maxLen := len(fixtureEvs)
	if len(freshEvs) > maxLen {
		maxLen = len(freshEvs)
	}
	for i := 0; i < maxLen; i++ {
		path := fmt.Sprintf("event[%d]", i)
		switch {
		case i >= len(freshEvs):
			out = append(out, Change{Path: path, Kind: ChangeRemoved})
		case i >= len(fixtureEvs):
			out = append(out, Change{Path: path, Kind: ChangeAdded})
		default:
			out = append(out, diffValue(path, fixtureEvs[i], freshEvs[i])...)
		}
	}
	return out, nil
}

func decodeStream(in []byte) ([]any, error) {
	var out []any
	for i, line := range bytes.Split(bytes.TrimRight(in, "\n"), []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var v any
		if err := json.Unmarshal(line, &v); err != nil {
			return nil, fmt.Errorf("line %d: %w", i, err)
		}
		out = append(out, v)
	}
	return out, nil
}

func diffValue(path string, fixture, fresh any) []Change {
	ft := jsonType(fixture)
	nt := jsonType(fresh)
	if ft != nt {
		return []Change{{Path: path, Kind: ChangeTypeChanged, FromType: ft, ToType: nt}}
	}
	switch ft {
	case "object":
		return diffObject(path, fixture.(map[string]any), fresh.(map[string]any))
	case "array":
		return diffArray(path, fixture.([]any), fresh.([]any))
	default:
		return nil
	}
}

func diffObject(path string, fixture, fresh map[string]any) []Change {
	var out []Change

	// Stable key order for deterministic output.
	keys := make(map[string]struct{}, len(fixture)+len(fresh))
	for k := range fixture {
		keys[k] = struct{}{}
	}
	for k := range fresh {
		keys[k] = struct{}{}
	}
	ordered := make([]string, 0, len(keys))
	for k := range keys {
		ordered = append(ordered, k)
	}
	sort.Strings(ordered)

	for _, k := range ordered {
		childPath := path + "." + k
		fv, inFixture := fixture[k]
		nv, inFresh := fresh[k]
		switch {
		case inFixture && !inFresh:
			out = append(out, Change{Path: childPath, Kind: ChangeRemoved})
		case !inFixture && inFresh:
			out = append(out, Change{Path: childPath, Kind: ChangeAdded})
		default:
			out = append(out, diffValue(childPath, fv, nv)...)
		}
	}
	return out
}

func diffArray(path string, fixture, fresh []any) []Change {
	var out []Change
	// We compare element-by-element up to min(len), then report
	// remaining elements as added/removed. Array length changes are
	// shape drift (the CLI's `content` array growing a new kind of
	// element, say); ignoring them would miss exactly the drift we
	// care about.
	maxLen := len(fixture)
	if len(fresh) > maxLen {
		maxLen = len(fresh)
	}
	for i := 0; i < maxLen; i++ {
		childPath := fmt.Sprintf("%s[%d]", path, i)
		switch {
		case i >= len(fresh):
			out = append(out, Change{Path: childPath, Kind: ChangeRemoved})
		case i >= len(fixture):
			out = append(out, Change{Path: childPath, Kind: ChangeAdded})
		default:
			out = append(out, diffValue(childPath, fixture[i], fresh[i])...)
		}
	}
	return out
}

func jsonType(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case bool:
		return "bool"
	case float64, json.Number:
		return "number"
	case string:
		return "string"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	default:
		return fmt.Sprintf("unknown(%T)", v)
	}
}
