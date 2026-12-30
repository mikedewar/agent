// Package recordfixtures records real-CLI stream-json for the
// scenarios committed under internal/claudecode/testdata/<version>/.
// The redactor turns a live-run transcript into a deterministic,
// secret-free fixture; see internal/claudecode/VERSIONS.md
// ("Fixture redaction") for the contract this file implements.
//
// The redactor is deliberately field-level, not type-aware: it walks
// every JSON object in the stream and rewrites named fields. That
// keeps the redactor working when the CLI adds new event types
// (exactly the shape-drift the weekly canary is supposed to spot).
package recordfixtures

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

const (
	FixedSessionID = "ssn_FIXED"
	FixedUUID      = "uuid_FIXED"
	FixedRequestID = "req_FIXED"
	FixedMsgID     = "msg_FIXED"
	FixedToolUseID = "toolu_FIXED"
	FixedTimestamp = "2026-01-01T00:00:00.000Z"
	FixedResetsAt  = int64(1700000000)
	FixedCWD       = "/fixture/cwd"
)

// RedactStream reads newline-delimited JSON, redacts each line, and
// returns the result as newline-delimited JSON (trailing newline
// preserved). Empty lines are passed through.
func RedactStream(in []byte) ([]byte, error) {
	var out bytes.Buffer
	lines := bytes.Split(in, []byte("\n"))
	for i, line := range lines {
		// Preserve a trailing newline in the input, but drop the extra
		// empty element bytes.Split produces when the input ends with \n.
		trailing := i < len(lines)-1
		if len(bytes.TrimSpace(line)) == 0 {
			if trailing {
				out.WriteByte('\n')
			}
			continue
		}
		var v any
		if err := json.Unmarshal(line, &v); err != nil {
			return nil, fmt.Errorf("recordfixtures: line %d: %w", i, err)
		}
		redacted := redactValue(v)
		enc, err := json.Marshal(redacted)
		if err != nil {
			return nil, fmt.Errorf("recordfixtures: encode line %d: %w", i, err)
		}
		out.Write(enc)
		if trailing {
			out.WriteByte('\n')
		}
	}
	return out.Bytes(), nil
}

// redactValue walks a decoded JSON value and rewrites fields per
// the VERSIONS.md "Fixture redaction" contract.
func redactValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			out[k] = redactField(k, val)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, el := range t {
			out[i] = redactValue(el)
		}
		return out
	default:
		return v
	}
}

func redactField(key string, val any) any {
	switch key {
	case "session_id":
		if _, ok := val.(string); ok {
			return FixedSessionID
		}
	case "uuid":
		if _, ok := val.(string); ok {
			return FixedUUID
		}
	case "request_id":
		if _, ok := val.(string); ok {
			return FixedRequestID
		}
	case "timestamp":
		if _, ok := val.(string); ok {
			return FixedTimestamp
		}
	case "resetsAt":
		// Numeric field — unmarshalled as float64 by default.
		if _, ok := val.(float64); ok {
			return FixedResetsAt
		}
		if _, ok := val.(json.Number); ok {
			return FixedResetsAt
		}
	case "duration_api_ms", "total_cost_usd":
		if _, ok := val.(float64); ok {
			return 0
		}
	case "cwd":
		if _, ok := val.(string); ok {
			return FixedCWD
		}
	case "memory_paths":
		// The CLI's memory_paths is {"auto": "<host path>"}. Zero it to
		// the fixture shape {"auto": "/fixture/memory/"}.
		if _, ok := val.(map[string]any); ok {
			return map[string]any{"auto": "/fixture/memory/"}
		}
	case "slash_commands", "agents", "skills", "plugins":
		// Host-environmental lists — zero them.
		if _, ok := val.([]any); ok {
			return []any{}
		}
	case "modelUsage":
		if _, ok := val.(map[string]any); ok {
			return map[string]any{}
		}
	case "id":
		if s, ok := val.(string); ok {
			if strings.HasPrefix(s, "msg_") {
				return FixedMsgID
			}
			if strings.HasPrefix(s, "toolu_") {
				return FixedToolUseID
			}
		}
	}
	return redactValue(val)
}
