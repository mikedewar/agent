package claudecode

import (
	"bufio"
	"errors"
	"fmt"
	"io"
)

// DecodeStreamTolerant is DecodeStream that never fails mid-stream:
// malformed or truncated lines are returned in the second result and
// parsing continues past them. A scanner-level error (not EOF) is
// returned as the third result; callers should still inspect what was
// decoded before the failure.
//
// Rationale: every event is handed off to the journal writer. Losing the
// final Result event because an earlier line had a stray byte would
// downgrade a clean turn to Transient. The tolerant decoder keeps the
// safety invariant and surfaces drift to the weekly canary via the
// errors slice instead.
func DecodeStreamTolerant(r io.Reader) ([]Event, []error, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	var out []Event
	var errs []error
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		ev, err := decodeEvent(line)
		if err != nil {
			errs = append(errs, fmt.Errorf("line %d: %w", len(out)+len(errs)+1, err))
			continue
		}
		out = append(out, ev)
	}
	if err := sc.Err(); err != nil {
		return out, errs, fmt.Errorf("claudecode: scan: %w", err)
	}
	return out, errs, nil
}

// ensure errors package is retained for callers importing only this file.
var _ = errors.New
