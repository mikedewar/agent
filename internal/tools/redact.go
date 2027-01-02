package tools

import (
	"encoding/json"
	"strings"
)

// redactedMarker is the placeholder written in place of every secret.
const redactedMarker = "[REDACTED]"

// Redact returns a deep copy of input with every path in secretFields
// replaced by the string "[REDACTED]". Dotted paths descend into nested
// objects; the "*" segment matches any single map key.
//
// The zero-fields case returns a fresh deep copy of input unchanged,
// which keeps callers immune from accidentally journaling a live
// reference to the argument map.
func Redact(input map[string]any, secretFields []string) map[string]any {
	clone, _ := deepCopy(input).(map[string]any)
	if clone == nil {
		clone = map[string]any{}
	}
	for _, path := range secretFields {
		applyRedaction(clone, splitPath(path))
	}
	return clone
}

// RedactRaw is a convenience that takes (and returns) JSON-encoded
// input. It parses, calls Redact, and re-marshals.
func RedactRaw(input json.RawMessage, secretFields []string) (json.RawMessage, error) {
	if len(input) == 0 {
		return json.RawMessage("null"), nil
	}
	var raw map[string]any
	if err := json.Unmarshal(input, &raw); err != nil {
		return nil, err
	}
	out := Redact(raw, secretFields)
	return json.Marshal(out)
}

func splitPath(path string) []string {
	return strings.Split(path, ".")
}

func applyRedaction(node map[string]any, path []string) {
	if len(path) == 0 {
		return
	}
	head, rest := path[0], path[1:]
	if head == "*" {
		for k, v := range node {
			if len(rest) == 0 {
				node[k] = redactedMarker
				continue
			}
			if child, ok := v.(map[string]any); ok {
				applyRedaction(child, rest)
			}
		}
		return
	}
	v, ok := node[head]
	if !ok {
		return
	}
	if len(rest) == 0 {
		node[head] = redactedMarker
		return
	}
	if child, ok := v.(map[string]any); ok {
		applyRedaction(child, rest)
	}
}

func deepCopy(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = deepCopy(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = deepCopy(val)
		}
		return out
	default:
		return x
	}
}
