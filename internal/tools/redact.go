package tools

import "encoding/json"

// Redact returns a deep copy of input with every path in secretFields
// replaced by the string "[REDACTED]". Dotted paths descend into nested
// objects; the "*" segment matches any single map key.
//
// The zero-fields case returns a fresh deep copy of input unchanged,
// which keeps callers immune from accidentally journaling a live
// reference to the argument map.
func Redact(input map[string]any, secretFields []string) map[string]any { panic("not implemented") }

// RedactRaw is a convenience that takes (and returns) JSON-encoded
// input. It parses, calls Redact, and re-marshals.
func RedactRaw(input json.RawMessage, secretFields []string) (json.RawMessage, error) {
	panic("not implemented")
}
